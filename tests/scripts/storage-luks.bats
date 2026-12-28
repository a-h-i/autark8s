#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the storage role's steps on a LUKS volume that is already formatted: tasks/prepare.yml, wiring.yml and
# ops/open_luks.yml, with the real cryptsetup, in a container whose /etc/luks is its own. The host's one LUKS volume is the
# file /volume. A container has no drive and no device mapper, so the volume's device node is /dev/null, and opening the volume
# tests the key and records the name in /opened. /calls has cryptsetup's arguments, and /fail_call which call can't read the drive.

load linux-only

setup_file() {
  # The tests share the container and its volume.
  export BATS_NO_PARALLELIZE_WITHIN_FILE=true
  linux_only "podman runs a systemd container on Linux only"
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  command -v podman >/dev/null || {
    [ -z "${CI:-}" ] || {
      echo "podman is not installed, and CI must run this test"; return 1
    }
    skip "podman is not installed"
  }
  if command -v mise >/dev/null 2>&1; then eval "$(mise -C "$repo" env -s bash 2>/dev/null)" || true; fi
  local folder=$BATS_TEST_DIRNAME/fixtures/storage-luks image
  image=localhost/autark8s-storage-luks:$(sha256sum <"$folder/Containerfile" | cut -c1-12)
  podman image exists "$image" || podman build -q -t "$image" -f "$folder/Containerfile" "$folder" >/dev/null

  cd "$BATS_FILE_TMPDIR" || return
  export ANSIBLE_CONFIG=$BATS_FILE_TMPDIR/ansible.cfg ANSIBLE_LOCAL_TEMP=$BATS_FILE_TMPDIR/tmp ANSIBLE_NOCOLOR=1
  export ANSIBLE_COLLECTIONS_PATH=$repo/ansible:$repo/ansible/collections ANSIBLE_PIPELINING=True
  : >"$ANSIBLE_CONFIG"
  # --timeout ends the container of a run that was killed before its teardown.
  host_id=$(podman run -d --systemd=always --cap-add SYS_CHROOT,AUDIT_WRITE --timeout 600 -p 127.0.0.1::22 "$image")
  export host_id
  start_host
}

# start_host: gives the container its stub tools and an SSH key, writes the inventory with it as host-1, and the play.
start_host() {
  local port
  port=$(podman port "$host_id" 22)
  ssh-keygen -q -t ed25519 -N '' -f key
  inside sh -c 'mkdir -p -m 700 /root/.ssh && cat >/root/.ssh/authorized_keys' <key.pub
  cat >inventory.yml <<EOF
hosts:
  hosts:
    host-1:
      ansible_connection: ssh
      ansible_host: 127.0.0.1
      ansible_port: ${port##*:}
      ansible_user: root
      ansible_ssh_private_key_file: $BATS_FILE_TMPDIR/key
      ansible_ssh_common_args: -F /dev/null -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o IdentitiesOnly=yes
      ansible_python_interpreter: /usr/bin/python3
EOF
  inside bash -euo pipefail <<'SH'
until systemctl is-active -q sshd; do sleep 0.1; done
mkdir -p -m 700 /etc/luks
cat >/usr/local/bin/cryptsetup <<'EOF'
#!/usr/bin/env bash
echo "$*" >>/calls
if [[ $(wc -l </calls) == "$(cat /fail_call 2>/dev/null)" ]]; then
  echo "Device /dev/null does not exist or access denied." >&2
  exit 4
fi
args=("${@/#\/dev\/null/\/volume}")
[[ " $* " == *" open "* && " $* " != *" --test-passphrase "* ]] || exec /usr/sbin/cryptsetup "${args[@]}"
/usr/sbin/cryptsetup --test-passphrase "${args[@]}" && echo "${@: -1}" >/opened
EOF
cat >/usr/local/bin/lsblk <<'EOF'
#!/usr/bin/env bash
[[ "$*" == "/dev/null -nlo type,name" ]] || exit 1
echo "disk null"
[[ ! -e /opened ]] || echo "crypt $(</opened)"
EOF
printf '#!/bin/sh\n' >/usr/local/bin/vgchange
chmod +x /usr/local/bin/{cryptsetup,lsblk,vgchange}
printf '[Service]\nExecStart=/bin/true\n[Install]\nWantedBy=multi-user.target\n' >/etc/systemd/system/mdmonitor.service
systemctl daemon-reload
SH
  # Ansible's tasks on host-1 run in the container, and not on this machine.
  local there
  there=$(ansible -i inventory.yml host-1 -m ansible.builtin.command -a 'cat /run/.containerenv /etc/hostname')
  [ "$(tail -n 1 <<<"$there")" = "${host_id:0:12}" ] || {
    echo "Ansible is not in the container: $there"; return 1
  }
  cat >play.yml <<'EOF'
- name: Storage role
  hosts: host-1
  gather_facts: false
  tasks:
    - name: Run one of the storage role's task files
      ansible.builtin.include_role:
        name: autark8s.host.storage
        tasks_from: "{{ storage_test_from }}"
EOF
}

teardown_file() {
  [ -z "${host_id:-}" ] || podman rm -f -t 0 "$host_id" >/dev/null
}

setup() {
  export BATS_TEST_TIMEOUT=180
  inside sh -c 'rm -f /etc/luks/* /opened /volume /calls /fail_call'
}

# inside <command>: runs the command in the container, with standard input.
inside() {
  podman exec -i "$host_id" "$@"
}

# volume_with_key <key>: a closed LUKS volume that this key opens, and no other.
volume_with_key() {
  inside sh -c 'truncate -s 20M /volume && /usr/sbin/cryptsetup luksFormat --batch-mode --type luks2 --pbkdf pbkdf2 --pbkdf-force-iterations 1000 --key-file - /volume' <<<"$1"
}

# opens <key>: the key opens the volume.
opens() {
  inside /usr/sbin/cryptsetup open --test-passphrase --key-file - /volume <<<"$1"
}

# keyfile_holds <key>: the keyfile of the volume group vms holds that key.
keyfile_holds() {
  inside sh -c 'umask 077 && cat >/etc/luks/vms.key' <<<"$1"
}

# step <tasks file> <variables as JSON>: runs that tasks file of the role. The variables stand for what the role observed: an
# extra variable wins over set_fact. The host's passphrase is `sentinel` and a newline, and stays out of the output, the
# arguments and the host's journal.
step() {
  inside rm -f /calls
  run ansible-playbook -vvv -i "$BATS_FILE_TMPDIR/inventory.yml" "$BATS_FILE_TMPDIR/play.yml" -e "storage_test_from=$1" \
    -e '{"luks_passphrase": "sentinel\n", "hardware_drives": [], "storage_declared": {"hardware_drives": []}}' -e "$2"
  local seen
  seen=$(inside sh -c 'cat /calls; journalctl --no-pager')
  [[ "$seen" == *"Invoked with"* && "$output$seen" != *sentinel* ]] || {
    echo "the passphrase was shown, or the journal has no module run"; return 1
  }
}

# keep [<volume is open: true|false>]: gives the volume the role keeps its keyfile, and opens it.
keep() {
  step prepare "{\"storage_found_luks\": [{\"vg\": \"vms\", \"label\": \"vms\", \"device\": \"/dev/null\", \"uuid\": \"example\", \"open\": ${1:-false}}]}"
}

keep_without_keyfile() {
  inside rm -f /etc/luks/vms.key
  keep
}

add_passphrase() {
  step wiring '{"storage_observed": {"commands": {}}, "storage_wiring_result": {"errors": [], "luks": [{"vg": "vms", "device": "/dev/null"}], "crypttab": [], "mdadm": [],
    "arrays": [], "units": [], "omit_mdraid": false, "root_md_uuid": null, "root_luks_uuid": null, "root_luks_device": null}}'
}

open_new() {
  step ops/open_luks '{"storage_action": {"vg": "vms", "device": "/dev/null"}}'
}

# changed <count>: the step ended well and changed that many tasks.
changed() {
  [[ "$status" -eq 0 && "$output" == *" changed=$1 "* ]] || {
    echo "$output"; return 1
  }
}

# stopped_with <text>: the step stopped, for this reason.
stopped_with() {
  [[ "$status" -ne 0 && "$output" == *"$1"* ]] || {
    echo "$output"; return 1
  }
}

# opened_with_its_keyfile: the volume is open under its name, and the keyfile opens it.
opened_with_its_keyfile() {
  [ "$(inside cat /opened)" = luks-example ]
  inside /usr/sbin/cryptsetup open --test-passphrase --key-file /etc/luks/vms.key /volume
}

@test "a kept volume is opened with its keyfile" {
  volume_with_key "the keyfile"
  keyfile_holds "the keyfile"
  keep
  changed 1
  opened_with_its_keyfile
}

@test "a kept volume without a keyfile is opened with the passphrase, and gets one" {
  volume_with_key sentinel
  keep_without_keyfile
  changed 3
  opened_with_its_keyfile
  [ "$(inside stat -c '%s %a %U' /etc/luks/vms.key)" = "64 600 root" ]
}

@test "a kept volume that the passphrase doesn't open stops the run, with cryptsetup's message" {
  volume_with_key "an earlier passphrase"
  keep_without_keyfile
  stopped_with "No key available with this passphrase"
  run inside test -e /opened
  [ "$status" -eq 1 ]
}

@test "the passphrase becomes a key of a volume once" {
  volume_with_key "the keyfile"
  keyfile_holds "the keyfile"
  add_passphrase
  changed 1
  opens sentinel
  add_passphrase
  changed 0
}

@test "a passphrase that can't be added stops the run, with cryptsetup's message" {
  volume_with_key "an earlier keyfile"
  keyfile_holds "the keyfile"
  add_passphrase
  stopped_with "No key available with this passphrase"
}

@test "a new volume is opened with its keyfile, under its LUKS UUID" {
  volume_with_key "the keyfile"
  keyfile_holds "the keyfile"
  open_new
  changed 1
  [ "$(inside cat /opened)" = "luks-$(inside /usr/sbin/cryptsetup luksUUID /volume)" ]
}

@test "a volume that can't be read for a moment is not formatted: the run stops, and leaves it as it was" {
  volume_with_key sentinel
  local before call run_step formatted=()
  before=$(inside sha256sum /volume)
  inside cp /volume /volume.before
  # open_new reads the LUKS UUID in its first call.
  for run_step in "1 keep" "1 keep_without_keyfile" "1 keep true" "1 add_passphrase" "2 open_new"; do
    read -r call run_step <<<"$run_step"
    inside cp /volume.before /volume
    keyfile_holds sentinel
    inside sh -c "echo $call >/fail_call"
    $run_step
    if [ "$(inside sha256sum /volume)" = "$before" ]; then
      stopped_with "Device /dev/null does not exist or access denied"
    else
      formatted+=("$run_step, exit $status: $(inside grep luksFormat /calls)")
    fi
  done
  [ "${#formatted[@]}" -eq 0 ] || {
    printf 'changed the volume: %s\n' "${formatted[@]}"; return 1
  }
}
