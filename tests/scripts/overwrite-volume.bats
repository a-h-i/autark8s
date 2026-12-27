#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for tofu/modules/talos-vm/overwrite-volume.sh and host-overwrite-volume.sh, inside one AlmaLinux container that is the
# workstation and the host: a real ssh, sshd and libvirt, with no QEMU, so no VM is there. It can't have a volume group. Its pool is a
# folder, and a second link to a volume's file stands for the drive: it still has what the volume's blocks hold once libvirt has deleted it.
#
# The tests named "OpenTofu ..." run it there with the libvirt provider on the cluster-host module, for all but the domain, which needs QEMU.

load linux-only

setup_file() {
  # The tests share the container and its pool.
  export BATS_NO_PARALLELIZE_WITHIN_FILE=true
  linux_only "podman runs a systemd container on Linux only"
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  command -v podman >/dev/null || {
    [ -z "${CI:-}" ] || {
      echo "podman is not installed, and CI must run this test"; return 1
    }
    skip "podman is not installed"
  }
  local folder=$BATS_TEST_DIRNAME/fixtures/overwrite-volume image
  image=localhost/autark8s-overwrite-volume:$(sha256sum <"$folder/Containerfile" | cut -c1-12)
  podman image exists "$image" || podman build -q -t "$image" -f "$folder/Containerfile" "$folder" >/dev/null

  cd "$BATS_FILE_TMPDIR" || return
  mkdir modules cluster
  cp -R "${MODULES:-$repo/tofu/modules}"/{talos-vm,cluster-host} modules/
  cp "$repo/tofu/modules/talos-vm/.terraform.lock.hcl" cluster/
  cluster_root >cluster/main.tf
  tofu -chdir=cluster init -input=false -lockfile=readonly -no-color >init.log 2>&1 || {
    cat init.log; return 1
  }

  # --timeout ends the container of a run that was killed before its teardown.
  host_id=$(podman run -d --systemd=always --cap-add SYS_CHROOT,AUDIT_WRITE --timeout 600 "$image")
  export host_id
  # -h: a shared plugin cache leaves links in .terraform.
  tar -h -c modules cluster | inside tar -x --no-same-owner -C /
  inside sh -c 'cat >/usr/local/bin/tofu && chmod +x /usr/local/bin/tofu' <"$(mise -C "$repo" which tofu)"
  inside bash -euo pipefail <<'SH'
until systemctl is-active -q sshd virtqemud.socket virtstoraged.socket; do sleep 0.1; done
mkdir -m 755 /pool
# The provider dials libvirt's one socket, which virtproxyd has on a host.
ln -s virtqemud-sock /run/libvirt/libvirt-sock
virsh -q -c qemu:///system pool-create-as vms dir --target /pool >/dev/null
mkdir -p -m 700 /root/.ssh
ssh-keygen -q -t ed25519 -N '' -f /root/.ssh/id_ed25519
cat /root/.ssh/id_ed25519.pub >>/root/.ssh/authorized_keys
read -r type key _ </etc/ssh/ssh_host_ed25519_key.pub
echo "localhost $type $key" >/root/.ssh/known_hosts
read -r type key _ </root/.ssh/id_ed25519.pub
echo "localhost $type $key" >/root/wrong-hosts
SH
}

# cluster_root: a root that calls cluster-host for a control plane, a worker and a worker with a data disk.
cluster_root() {
  cat <<'HCL'
terraform {
  required_providers {
    libvirt = {
      source = "dmacvicar/libvirt"
    }
  }
}

provider "libvirt" {
  uri = "qemu:///system"
}

variable "libvirt_uri" {
  type    = string
  default = "qemu+ssh://root@localhost/system?keyfile=~/.ssh/id_ed25519&knownhosts=/root/.ssh/known_hosts"
}

variable "disks" {
  type    = map(list(string))
  default = { c-cp-1 = [], c-w-1 = [], c-w-2 = ["bulk"] }
}

variable "gib" {
  type    = number
  default = 0.0078125
}

module "host" {
  source = "../modules/cluster-host"
  host   = { name = "h1", iso_pool = "vms", libvirt_uri = var.libvirt_uri }
  cluster = {
    name    = "c"
    network = { bridge = "br", mtu = 1400, out_name = "c-out", out_bridge = "br-out", out_gateway = "10.33.99.1" }
  }
  vms = {
    for name, disks in var.disks : name => {
      name       = name, host = "h1", role = name == "c-cp-1" ? "controlplane" : "worker", ip = "10.99.0.21"
      mac        = "52:54:00:99:00:21", out_mac = "52:54:00:98:00:21"
      vcpu       = 1, memory_mib = 1024, cpu_shares = 1024, preallocate_memory = false, vcpu_pins = ["0"], emulator_cpuset = "0"
      iso_pool   = "vms", storage_pool = "vms", disk_format = "raw", system_disk_gib = var.gib
      data_disks = { for d in disks : d => { gib = 0.0078125, storage_pool = "vms", format = "raw" } }
    }
  }
  machine_configs = { for name, _ in var.disks : name => "version: v1alpha1" }
  factory_iso_url = "http://localhost/talos.iso"
  build_dir       = "/tmp/build"
}
HCL
}

teardown_file() {
  [ -z "${host_id:-}" ] || podman rm -f -t 0 "$host_id" >/dev/null
}

setup() {
  export BATS_TEST_TIMEOUT=120
  inside bash -euo pipefail <<'SH'
rm -rf /pool/* /disk /disks /hosts /cluster/terraform.tfstate* /cluster/.terraform/volume-hosts /usr/local/bin/virsh
virsh -q -c qemu:///system pool-refresh vms >/dev/null
virsh -q -c qemu:///system vol-create-as vms t-w-1-system 8M --allocation 8M --format raw >/dev/null
for at in 0 2097152 5242880 8388602; do printf secret | dd of=/pool/t-w-1-system bs=1 seek=$at conv=notrunc status=none; done
ln /pool/t-w-1-system /disk
SH
}

# inside <command>: runs the command in the container, with standard input.
inside() {
  podman exec -i "$host_id" "$@"
}

# step <keep-host|overwrite> [NAME=value...]: one step of the script, as OpenTofu runs it for the volume.
step() {
  podman exec "$host_id" env VM=t-w-1 HOSTS_DIR=/hosts VOLUMES=an-id HOST_FILE=/hosts/an-id KEY=/pool/t-w-1-system POOL=vms VOLUME=t-w-1-system \
    FORMAT=raw SSH_HOST= SSH_USER= SSH_PORT= SSH_KEY_FILE= SSH_KNOWN_HOSTS= "${@:2}" /modules/talos-vm/overwrite-volume.sh "$1"
}

# delete [NAME=value...]: both steps, then libvirt's delete, which the provider asks for only when the steps ended well.
delete() {
  step keep-host "$@" && step overwrite "$@" && inside virsh -q -c qemu:///system vol-delete --pool vms t-w-1-system
}

# secrets: how many of the markers the drive still has.
secrets() {
  inside sh -c 'grep -ao secret /disk | wc -l'
}

# gone: the volume is deleted, and nothing that was written to it can be read.
gone() {
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ -z "$(inside ls -A /pool)" ]
  [ "$(inside stat -c %s /disk)" -eq 8388608 ]
  [ "$(secrets)" -eq 0 ] || {
    echo "$(secrets) markers can still be read"; return 1
  }
}

# kept <text>: the delete did not go on, for this reason, and the volume is as it was.
kept() {
  [ "$status" -ne 0 ]
  [[ "$output" == *"$1"* ]] || {
    echo "$output"; return 1
  }
  [ -n "$(inside ls /pool/t-w-1-system)" ]
  [ "$(secrets)" -eq 4 ]
}

@test "without ssh, what was written to a deleted volume can't be read" {
  run delete
  gone
}

@test "over ssh, what was written to a deleted volume can't be read" {
  run delete SSH_HOST=localhost SSH_USER=root SSH_PORT=22 SSH_KEY_FILE=/root/.ssh/id_ed25519 SSH_KNOWN_HOSTS=/root/.ssh/known_hosts
  gone
}

@test "a host with another key than the known one keeps the volume" {
  run delete SSH_HOST=localhost SSH_KNOWN_HOSTS=/root/wrong-hosts
  kept 'Host key verification failed.'
  kept 'ssh to localhost failed, so the volume t-w-1-system was not deleted'
}

@test "no ssh_config is read, so none can send the overwrite to another host" {
  inside sh -c 'printf "Host localhost\n  HostName 192.0.2.1\n  ConnectTimeout 1\n" >/root/.ssh/config'
  run delete SSH_HOST=localhost
  inside rm /root/.ssh/config
  gone
}

@test "a value is data for the host's shell, never a command" {
  # shellcheck disable=SC2016 # a command in the value, as text
  run delete SSH_HOST=localhost VOLUME='$(touch /ran)' KEY="/pool/none'; touch /ran; '"
  [ "$status" -ne 0 ]
  [[ "$output" == *'$(touch /ran)'* ]]
  run inside ls /ran
  [ "$status" -ne 0 ]
}

@test "a volume whose host is not known is kept, and the message says to have its VM off before the commands that delete it by hand" {
  run step overwrite
  kept 'its VM must be gone, or `virsh domstate <vm>` must say `shut off`'
  kept 'If either fails, run both again.'
  kept 'virsh vol-wipe --pool vms t-w-1-system && virsh vol-delete --pool vms t-w-1-system'
}

@test "a state of an earlier release names no volumes, so their host is not known" {
  run delete VOLUMES=
  kept 'virsh vol-wipe --pool vms t-w-1-system && virsh vol-delete --pool vms t-w-1-system'
}

@test "a host file that was cut short keeps the volume" {
  step keep-host
  inside sh -c 'echo t-w-1 >/hosts/an-id'
  run step overwrite
  kept 'virsh vol-wipe --pool vms t-w-1-system'
}

@test "a libvirt that is stopped keeps the volume" {
  inside systemctl stop virtqemud.socket virtqemud-ro.socket virtqemud-admin.socket virtqemud.service
  run delete
  inside systemctl start virtqemud.socket
  kept 't-w-1-system was not deleted'
}

@test "an overwrite that fails stops the delete" {
  inside rm /pool/t-w-1-system
  run delete
  [ "$status" -ne 0 ]
  [[ "$output" == *'was not overwritten whole, so it was not deleted: run the apply again.'* ]]
  [ "$(secrets)" -eq 4 ]
}

@test "a volume of a VM that runs is kept, as is one whose VM's state is not known" {
  local state
  for state in running paused ''; do
    # shellcheck disable=SC2016 # expanded in the container
    run inside env STATE="$state" bash --norc -euo pipefail -c '. /modules/talos-vm/host-overwrite-volume.sh
      vm_state() { echo "$STATE"; }
      overwrite_volume t-w-1 /pool/t-w-1-system t-w-1-system'
    kept 'virsh shutdown t-w-1'
  done
}

@test "a VM that is shut off lets its volume go" {
  # shellcheck disable=SC2016 # expanded in the container
  run inside bash --norc -euo pipefail -c '. /modules/talos-vm/host-overwrite-volume.sh
    vm_state() { echo "shut off"; }
    overwrite_volume t-w-1 /pool/t-w-1-system t-w-1-system'
  [ "$status" -eq 0 ]
  [ "$(secrets)" -eq 0 ]
}

@test "a qcow2 volume needs no known host: its blocks go back to the host's file system" {
  run step overwrite FORMAT=qcow2
  [ "$status" -eq 0 ]
  [ "$(secrets)" -eq 4 ]
}

# apply [-var=...]: applies the cluster's root, for all but the VMs.
apply() {
  local vm targets=()
  for vm in c-cp-1 c-w-1 c-w-2; do
    targets+=("-target=module.host.module.vm[\"$vm\"].libvirt_volume.system" "-target=module.host.module.vm[\"$vm\"].libvirt_volume.system_controlplane"
      "-target=module.host.module.vm[\"$vm\"].libvirt_volume.data" "-target=module.host.module.vm[\"$vm\"].terraform_data.config_iso")
  done
  inside tofu -chdir=/cluster apply -auto-approve -input=false -no-color "${targets[@]}" "$@"
}

# applied: the last apply ended well.
applied() {
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

# make_cluster [-var=...]: makes the volumes, writes a marker to each disk, and links them in /disks, which stands for the drive.
make_cluster() {
  run apply "$@"
  applied
  inside bash -euo pipefail <<'SH'
mkdir /disks
for disk in c-cp-1-system c-w-1-system c-w-2-bulk c-w-2-system; do
  printf secret | dd of=/pool/$disk bs=1 seek=5242880 conv=notrunc status=none
  ln /pool/$disk /disks/$disk
done
SH
}

all='c-cp-1-system c-w-1-system c-w-2-bulk c-w-2-system'
without_w1='-var=disks={"c-cp-1":[],"c-w-2":["bulk"]}'

# still <disks>: the drive still has the marker of these disks, and of no other.
still() {
  local readable
  readable=$(inside sh -c 'cd /disks && grep -al secret * || [ $? = 1 ]' | paste -sd' ')
  [ "$readable" = "$1" ] || {
    echo "can still be read: $readable"; return 1
  }
}

# pool_disks: the disks libvirt still has.
pool_disks() {
  inside virsh -q -c qemu:///system vol-list vms | awk '$1 ~ /^c-/ && $1 !~ /config.iso$/ { print $1 }' | sort | paste -sd' '
}

@test "OpenTofu overwrites the disk of a worker that is removed, and only that one" {
  make_cluster
  still "$all"
  run apply "$without_w1"
  applied
  [ "$(pool_disks)" = 'c-cp-1-system c-w-2-bulk c-w-2-system' ]
  still 'c-cp-1-system c-w-2-bulk c-w-2-system'
}

@test "OpenTofu overwrites the disk of a worker that is replaced" {
  make_cluster
  run inside tofu -chdir=/cluster apply -auto-approve -input=false -no-color \
    '-replace=module.host.module.vm["c-w-1"].libvirt_volume.system[0]' '-target=module.host.module.vm["c-w-1"].terraform_data.config_iso'
  applied
  [ "$(pool_disks)" = "$all" ]
  still 'c-cp-1-system c-w-2-bulk c-w-2-system'
}

@test "OpenTofu keeps a disk whose overwrite fails, and the next apply overwrites it" {
  make_cluster
  inside sh -c 'cat >/usr/local/bin/virsh && chmod +x /usr/local/bin/virsh' <<'SH'
#!/bin/sh
case " $* " in *" vol-wipe "*) echo "error: Failed to wipe vol" >&2; exit 1 ;; esac
exec /usr/bin/virsh "$@"
SH
  run apply "$without_w1"
  [ "$status" -ne 0 ]
  [[ "$output" == *'was not overwritten whole, so it was not deleted'* ]] || {
    echo "$output"; return 1
  }
  [ "$(pool_disks)" = "$all" ]
  still "$all"
  inside rm /usr/local/bin/virsh
  run apply "$without_w1"
  applied
  still 'c-cp-1-system c-w-2-bulk c-w-2-system'
}

@test "OpenTofu keeps the disk when the host's libvirt_uri has an option ssh can't be given" {
  local uri='-var=libvirt_uri=qemu+ssh://root@localhost/system?no_verify=1'
  make_cluster "$uri"
  run apply "$uri" "$without_w1"
  [ "$status" -ne 0 ]
  [[ "$output" == *'how to reach its host is not known here'* ]] || {
    echo "$output"; return 1
  }
  [ "$(pool_disks)" = "$all" ]
  still "$all"
}

@test "OpenTofu refuses to delete a data disk or a control plane's disk, so no step overwrites them" {
  local disks
  make_cluster
  for disks in '{"c-cp-1":[],"c-w-1":[],"c-w-2":[]}' '{"c-w-1":[],"c-w-2":["bulk"]}' '{"c-cp-1":[],"c-w-1":[]}'; do
    run apply "-var=disks=$disks"
    [ "$status" -ne 0 ]
    [[ "$output" == *'instance cannot be destroyed'* ]] || {
      echo "$output"; return 1
    }
    [ "$(pool_disks)" = "$all" ]
    still "$all"
  done
}
