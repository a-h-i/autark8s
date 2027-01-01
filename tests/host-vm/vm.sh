#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by the host VM test: starts, reaches and stops one QEMU VM.
# The caller sets HOST_VM_STATE, a folder for this VM's disks, keys and logs.
#   vm_variant <name>          the VM's shape: uefi (the default) and uefi-mirror have UEFI firmware and NVMe
#                              drives, bios and bios-mirror have BIOS and virtio drives; a mirror has two system drives;
#                              wipe is uefi-mirror with a host file of its own (tests/host-vm/wipe)
#   vm_drive_id <serial>       the name a drive with that serial has under /dev/disk/by-id on the VM
#   vm_prepare <qcow2...>      the VM's drives: those system drives and two blank data drives
#   vm_launch [qemu args...]   starts QEMU in the background, its SSH on VM_PORT and its 6443 on VM_API_PORT
#   vm_boot_image <image dir> [qemu args...]  a copy-on-write copy of a built image, launched
#   vm_unlock <tree>           opens the encrypted root over SSH with that tree's `autark8s host unlock`, after which one SSH
#                              connection to the installed system must succeed
#   vm_wait_ssh <seconds>      waits for the installed system's SSH server
#   vm_with_ssh <command...>  runs one command with an ssh first on PATH that reaches the VM, for those that call ssh themselves
#   vm_reboot <tree>           reboots the installed system with that tree's `autark8s host reboot`, which opens its root again,
#                              and waits until its boot has ended well
#   vm_new_hardware <tree>     shuts the installed system down and starts it with one more drive and a second card, both
#                              before the uplink's, opens its root and waits until its boot has ended well
#   vm_boot_other <tree>       shuts the installed system down and starts it with the other firmware: BIOS after UEFI, UEFI after BIOS
#   vm_boot_alone <tree>       shuts the installed system down and starts it from each system drive with the other one gone, on
#                              throwaway copies and with both firmwares: each boot must end well, on arrays that lack one member.
#                              Then starts it whole again
#   vm_ssh <command...>        runs a command on the VM as root
#   vm_stop                    stops the VM, if one runs
#   vm_keep_logs <passed>      once the VM has stopped, removes all of $HOST_VM_STATE but its logs and the markers that end its
#                              background workers; with true, also the older passed runs of the same scenario, by the
#                              folder's name <scenario>.<six characters>, but for the newest five
#   vm_repo_files <root> [path...]  the files of a repo under those paths, NUL-separated: git's list in a
#                                   checkout, every file in a plain copy of one
# The repo's tools (mise) come from $HOST_VM_TOOLS, by default the repo this file is in.
# Every connection to an installed system checks its key against $HOST_VM_STATE/known_hosts.

HOST_VM_NAME=vm-1
# The passphrase a tree starts with, and the one of an image that names none (tree.sh).
# shellcheck disable=SC2034 # read by the scripts that source this file
HOST_VM_PASSPHRASE=host-vm-test-passphrase
HOST_VM_MAC=52:54:00:00:53:01
HOST_VM_DATA_SERIALS=(VMDATA0001 VMDATA0002)
# shellcheck disable=SC2034 # read by the scripts that source this file
HOST_VM_SYSTEM_GIB=14
HOST_VM_DATA_GIB=2
host_vm_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
export HOST_VM_TOOLS=${HOST_VM_TOOLS:-$(cd -- "$host_vm_dir/../.." && pwd -P)}

vm_say() {
  echo "host-vm: $*" >&2
}

vm_die() {
  echo "host-vm: $*" >&2
  exit 1
}

vm_variant() {
  HOST_VM_VARIANT=$1
  case $1 in
    uefi) HOST_VM_FIRMWARE=uefi HOST_VM_BUS=nvme HOST_VM_SYSTEM_SERIALS=(VMSYS0001) ;;
    uefi-mirror | wipe) HOST_VM_FIRMWARE=uefi HOST_VM_BUS=nvme HOST_VM_SYSTEM_SERIALS=(VMSYS0001 VMSYS0002) ;;
    bios) HOST_VM_FIRMWARE=bios HOST_VM_BUS=virtio HOST_VM_SYSTEM_SERIALS=(VMSYS0001) ;;
    bios-mirror) HOST_VM_FIRMWARE=bios HOST_VM_BUS=virtio HOST_VM_SYSTEM_SERIALS=(VMSYS0001 VMSYS0002) ;;
    *) vm_die "no variant $1: uefi, uefi-mirror, bios, bios-mirror or wipe" ;;
  esac
}
vm_variant uefi

vm_drive_id() {
  if [[ $HOST_VM_BUS == nvme ]]; then
    echo "nvme-QEMU_NVMe_Ctrl_$1"
  else
    echo "virtio-$1"
  fi
}

# vm_fail <message>: the message, the end of the console log, and where the rest is.
vm_fail() {
  echo "host-vm: $*" >&2
  if [[ -s $HOST_VM_STATE/console.log ]]; then
    echo "--- the last lines of the console ($HOST_VM_STATE/console.log):" >&2
    tail -n 25 "$HOST_VM_STATE/console.log" >&2
  fi
  exit 1
}

vm_require() {
  local tool pair
  [[ -r /dev/kvm && -w /dev/kvm ]] \
    || vm_die "/dev/kvm is missing or not usable by $(id -un): the test needs KVM and never falls back to emulation"
  for tool in qemu-system-x86_64 qemu-img ssh ssh-keygen python3; do
    command -v "$tool" >/dev/null || vm_die "$tool is not installed"
  done
  # OVMF's code and its variables, as Fedora and as Debian and Ubuntu package them.
  for pair in /usr/share/edk2/ovmf/OVMF_CODE.fd:/usr/share/edk2/ovmf/OVMF_VARS.fd \
    /usr/share/OVMF/OVMF_CODE_4M.fd:/usr/share/OVMF/OVMF_VARS_4M.fd; do
    if [[ -r ${pair%%:*} && -r ${pair##*:} ]]; then
      VM_OVMF_CODE=${pair%%:*} VM_OVMF_VARS=${pair##*:}
      return
    fi
  done
  vm_die "no UEFI firmware for QEMU: install OVMF (the package edk2-ovmf, or ovmf)"
}

vm_free_port() {
  python3 -I -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'
}

# vm_add_drive <name> <qcow2> <serial>: one more drive of the VM, on the variant's bus, which frees what the VM discards.
vm_add_drive() {
  local device="nvme,bus=port-$1"
  [[ $HOST_VM_BUS == nvme ]] || device=virtio-blk-pci
  vm_drives+=(-drive "file=$2,if=none,id=$1,format=qcow2,discard=unmap" -device "$device,drive=$1,serial=$3")
}

vm_prepare() {
  local n
  vm_require
  mkdir -p "$HOST_VM_STATE"
  [[ $# -eq ${#HOST_VM_SYSTEM_SERIALS[@]} ]] || vm_die "the variant $HOST_VM_VARIANT has ${#HOST_VM_SYSTEM_SERIALS[@]} system drives, not $#"
  [[ $HOST_VM_FIRMWARE == bios || -e $HOST_VM_STATE/vars.fd ]] || cp "$VM_OVMF_VARS" "$HOST_VM_STATE/vars.fd"
  vm_drives=()
  for ((n = 1; n <= $#; n++)); do
    vm_add_drive "system$n" "${!n}" "${HOST_VM_SYSTEM_SERIALS[n - 1]}"
  done
  for n in "${!HOST_VM_DATA_SERIALS[@]}"; do
    qemu-img create -q -f qcow2 "$HOST_VM_STATE/data$n.qcow2" "${HOST_VM_DATA_GIB}G"
    vm_add_drive "data$n" "$HOST_VM_STATE/data$n.qcow2" "${HOST_VM_DATA_SERIALS[n]}"
  done
  VM_PORT=$(vm_free_port)
  VM_API_PORT=$(vm_free_port)
}

# With UEFI no drive has a bootindex: the firmware keeps the boot order the install leaves in its variables.
# With BIOS the system drives come first: SeaBIOS gives up when the first drive in its order can't be booted.
# graphics=off has SeaBIOS print on the serial console, and GRUB through it.
# Each NVMe drive has a PCIe port of its own: Ubuntu's SeaBIOS starts none that sits on the root bus.
vm_launch() {
  local firmware=() ports=() drives=() word
  for word in "${vm_drives[@]}"; do
    [[ $HOST_VM_FIRMWARE != bios || ! $word =~ ,drive=system([0-9]+), ]] || word+=,bootindex=${BASH_REMATCH[1]}
    drives+=("$word")
    [[ ! $word =~ ,bus=(port-[a-z0-9]+), ]] || ports+=(-device "pcie-root-port,id=${BASH_REMATCH[1]},chassis=$((${#ports[@]} / 2 + 1))")
  done
  [[ $HOST_VM_FIRMWARE == bios ]] || firmware=(-drive "if=pflash,format=raw,unit=0,readonly=on,file=$VM_OVMF_CODE"
    -drive "if=pflash,format=raw,unit=1,file=$HOST_VM_STATE/vars.fd")
  qemu-system-x86_64 -name "host-vm-$HOST_VM_NAME" -machine q35,accel=kvm,graphics=off -cpu host -smp 2 -m 4096 \
    -display none -nodefaults -no-user-config "${firmware[@]}" \
    "${ports[@]}" "${drives[@]}" \
    -netdev "user,id=uplink,hostfwd=tcp:127.0.0.1:$VM_PORT-:22,hostfwd=tcp:127.0.0.1:$VM_API_PORT-:6443" \
    -device "virtio-net-pci,netdev=uplink,mac=$HOST_VM_MAC" \
    -chardev "file,id=console,path=$HOST_VM_STATE/console.log,append=on" -serial chardev:console \
    -daemonize -pidfile "$HOST_VM_STATE/qemu.pid" "$@" \
    || vm_die "QEMU did not start"
}

vm_boot_image() {
  local image=$1
  shift
  qemu-img create -q -f qcow2 -b "$image/base.qcow2" -F qcow2 "$HOST_VM_STATE/system.qcow2"
  cp "$image/vars.fd" "$image/known_hosts" "$image/id_ed25519" "$image/id_ed25519.pub" "$HOST_VM_STATE/"
  [[ ! -e $image/host.sops.yaml ]] || cp "$image/host.sops.yaml" "$image/age.key" "$HOST_VM_STATE/"
  vm_prepare "$HOST_VM_STATE/system.qcow2"
  vm_launch "$@"
}

# vm_ssh_options: the options every SSH connection to the installed system uses, one per line.
vm_ssh_options() {
  printf '%s\n' -F /dev/null -i "$HOST_VM_STATE/id_ed25519" -p "$VM_PORT" -o HostName=127.0.0.1 \
    -o IdentitiesOnly=yes -o IdentityAgent=none -o HostKeyAlias="$HOST_VM_NAME" \
    -o UserKnownHostsFile="$HOST_VM_STATE/known_hosts" -o GlobalKnownHostsFile=/dev/null -o LogLevel=ERROR
}

vm_ssh() {
  local options
  mapfile -t options < <(vm_ssh_options)
  ssh "${options[@]}" -o StrictHostKeyChecking=yes -o BatchMode=yes -o ConnectTimeout=5 root@127.0.0.1 "$@"
}

vm_with_ssh() {
  local options bin=$HOST_VM_STATE/bin
  mapfile -t options < <(vm_ssh_options)
  mkdir -p "$bin"
  {
    echo '#!/bin/sh'
    printf 'exec %q' "$(command -v ssh)"
    printf ' %q' "${options[@]}" -o StrictHostKeyChecking=yes
    echo ' "$@"'
  } >"$bin/ssh"
  chmod +x "$bin/ssh"
  PATH=$bin:$PATH "$@"
}

vm_unlock() {
  local tree=$1 options deadline=$((SECONDS + 180))
  mapfile -t options < <(vm_ssh_options)
  until vm_ssh test -e /etc/initrd-release 2>/dev/null; do
    ((SECONDS < deadline)) || vm_fail "the VM's initramfs did not answer SSH on port $VM_PORT within 180 seconds"
    sleep 2
  done
  SOPS_AGE_KEY_FILE=$HOST_VM_STATE/age.key tree_exec "$tree" unlock "$HOST_VM_NAME" -- "${options[@]}" >&2 \
    || vm_fail "autark8s host unlock did not open the VM's root"
  vm_ssh test ! -e /etc/initrd-release || vm_fail "autark8s host unlock ended before the VM's system answered SSH"
}

vm_repo_files() {
  local root=$1
  shift
  if [[ $(git -C "$root" rev-parse --show-toplevel 2>/dev/null) == "$root" ]]; then
    git -C "$root" ls-files -z --cached --others --exclude-standard -- "$@"
  elif (($#)); then
    (cd "$root" && find "$@" -type f -print0 2>/dev/null)
  else
    (cd "$root" && find . -path ./.cache -prune -o -type f -printf '%P\0')
  fi
}

vm_wait_ssh() {
  local deadline=$((SECONDS + $1))
  until vm_ssh test ! -e /etc/initrd-release 2>/dev/null; do
    ((SECONDS < deadline)) || vm_fail "the VM's system did not answer SSH on port $VM_PORT within $1 seconds"
    sleep 2
  done
}

# vm_booted: waits for the installed system, and fails when its boot did not end well.
vm_booted() {
  local state
  vm_wait_ssh 300
  # SSH answers before the boot has opened the other volumes.
  state=$(vm_ssh systemctl is-system-running --wait 2>/dev/null || true)
  if [[ $state != running ]]; then
    vm_ssh systemctl --failed --no-legend >&2 || true
    vm_die "after its boot the host's state is '$state', not 'running'"
  fi
}

vm_reboot() {
  local tree=$1 before after
  vm_say "rebooting the host with autark8s host reboot"
  tree_connection | tree_give_vars "$tree"
  before=$(vm_ssh cat /proc/sys/kernel/random/boot_id) || vm_die "can't read the host's boot ID"
  vm_with_ssh tree_exec "$tree" ansible reboot "$HOST_VM_NAME" --apply >"$HOST_VM_STATE/reboot.log" 2>&1 || {
    tail -n 40 "$HOST_VM_STATE/reboot.log" >&2
    vm_fail "autark8s host reboot failed ($HOST_VM_STATE/reboot.log)"
  }
  after=$(vm_ssh 'test ! -e /etc/initrd-release && cat /proc/sys/kernel/random/boot_id') || vm_die "autark8s host reboot ended before the host's system answered"
  [[ $after != "$before" ]] || vm_die "autark8s host reboot ended, and the host has not rebooted"
  vm_booted
}

# vm_power_off: shuts the installed system down, and waits until its VM has ended.
vm_power_off() {
  local pid n
  pid=$(<"$HOST_VM_STATE/qemu.pid")
  # The SSH connection may end before the command answers.
  vm_ssh systemctl poweroff >/dev/null 2>&1 || true
  for ((n = 0; n < 120; n++)); do
    kill -0 "$pid" 2>/dev/null || break
    sleep 1
  done
  ! kill -0 "$pid" 2>/dev/null || vm_fail "the VM did not power off within 120 seconds"
}

# vm_start <tree>: starts the installed system, which must then run on the firmware the VM has.
vm_start() {
  local runs
  vm_launch
  vm_unlock "$1"
  vm_booted
  runs=$(vm_ssh 'if [ -d /sys/firmware/efi ]; then echo uefi; else echo bios; fi')
  [[ $runs == "$HOST_VM_FIRMWARE" ]] || vm_die "the host started with $runs, not $HOST_VM_FIRMWARE"
}

# vm_other_firmware: the next start takes the other firmware. UEFI that has never run on this VM knows no boot entry.
vm_other_firmware() {
  if [[ $HOST_VM_FIRMWARE == uefi ]]; then
    HOST_VM_FIRMWARE=bios
  else
    HOST_VM_FIRMWARE=uefi
    [[ -e $HOST_VM_STATE/vars.fd ]] || cp "$VM_OVMF_VARS" "$HOST_VM_STATE/vars.fd"
  fi
}

vm_boot_other() {
  vm_power_off
  vm_other_firmware
  vm_say "starting the host with $HOST_VM_FIRMWARE"
  vm_start "$1"
}

vm_new_hardware() {
  local tree=$1
  vm_power_off
  qemu-img create -q -f qcow2 "$HOST_VM_STATE/added.qcow2" 1G
  vm_add_drive added "$HOST_VM_STATE/added.qcow2" VMADDED0001
  vm_drives+=(-netdev "user,id=second,net=10.0.3.0/24" -device "virtio-net-pci,netdev=second,mac=52:54:00:00:53:99")
  vm_launch
  vm_unlock "$tree"
  vm_booted
}

# vm_arrays: each array of the host, as "<members it lacks> <system or data>": system when it has a member on a system drive.
vm_arrays() {
  local serial ids=()
  for serial in "${HOST_VM_SYSTEM_SERIALS[@]}"; do
    ids+=("/dev/disk/by-id/$(vm_drive_id "$serial")")
  done
  vm_ssh "drives=\$(readlink -e ${ids[*]} | xargs -n 1 basename | paste -sd '|')
    for m in /sys/block/md*; do
      kind=data
      ! ls \$m/slaves | grep -qE \"^(\$drives)\" || kind=system
      echo \"\$(cat \$m/md/degraded) \$kind\"
    done | sort"
}

vm_boot_alone() {
  local tree=$1 state=$HOST_VM_STATE whole=("${vm_drives[@]}") native=$HOST_VM_FIRMWARE arrays n i drive file start
  vm_ssh 'for m in /dev/md[0-9]*; do mdadm --wait "$m" || true; done'
  arrays=$(vm_arrays)
  [[ $arrays == *"0 system"* && $arrays != *[1-9]* ]] || vm_die "an array lacks a member before a drive is taken away: $arrays"
  vm_power_off
  [[ ! -e $state/vars.fd ]] || cp "$state/vars.fd" "$state/vars.whole.fd"
  for n in "${!HOST_VM_SYSTEM_SERIALS[@]}"; do
    rm -f "$state/vars.fd"
    [[ ! -e $state/vars.whole.fd ]] || cp "$state/vars.whole.fd" "$state/vars.fd"
    # vm_drives holds four arguments for each drive: -drive file=<image>,<options> -device <options>.
    vm_drives=()
    for ((i = 0; i < ${#whole[@]}; i += 4)); do
      drive=${whole[i + 1]}
      file=${drive#file=} file=${file%%,*}
      [[ $file != "$state"/system* || $file == "$state/system$((n + 1)).qcow2" ]] || continue
      qemu-img create -q -f qcow2 -b "$file" -F qcow2 "$state/alone-${file##*/}"
      vm_drives+=(-drive "file=$state/alone-${file##*/},${drive#*,}" "${whole[@]:i+2:2}")
    done
    # The second start is on the same copy: only the first waits minutes for the member that is gone.
    for start in first second; do
      [[ $start == first ]] || {
        vm_power_off
        vm_other_firmware
      }
      vm_say "starting the host with ${HOST_VM_SYSTEM_SERIALS[n]} as its only system drive, with $HOST_VM_FIRMWARE"
      vm_start "$tree"
      [[ $(vm_arrays) == "${arrays//0 system/1 system}" ]] \
        || vm_die "not every array runs on ${HOST_VM_SYSTEM_SERIALS[n]} alone: $(vm_ssh cat /proc/mdstat)"
    done
    vm_stop
    HOST_VM_FIRMWARE=$native
    rm -f "$state/stopping" "$state"/alone-*.qcow2
  done
  vm_say "starting the host with all its drives again"
  rm -f "$state/vars.fd"
  [[ ! -e $state/vars.whole.fd ]] || mv "$state/vars.whole.fd" "$state/vars.fd"
  vm_drives=("${whole[@]}")
  vm_start "$tree"
}

vm_keep_logs() {
  local passed=$1 name=${HOST_VM_STATE##*/} old kept=0
  find "$HOST_VM_STATE" -mindepth 1 -maxdepth 1 ! -name '*.log' ! -name stopping ! -name install.ended -exec rm -rf {} +
  echo "host-vm: the logs are in $HOST_VM_STATE" >&2
  $passed || return 0
  touch "$HOST_VM_STATE/passed"
  while IFS=' ' read -r -d '' _ old; do
    [[ ${old##*/} == "${name%.*}".?????? ]] || continue
    ((++kept <= 5)) || rm -rf "$old"
  done < <(find "${HOST_VM_STATE%/*}" -mindepth 2 -maxdepth 2 -type f -name passed -printf '%T@ %h\0' | sort -zrn)
}

vm_stop() {
  local pid n
  [[ -n ${HOST_VM_STATE:-} ]] || return 0
  touch "$HOST_VM_STATE/stopping" 2>/dev/null || return 0
  [[ -s $HOST_VM_STATE/qemu.pid ]] || return 0
  pid=$(<"$HOST_VM_STATE/qemu.pid")
  rm -f "$HOST_VM_STATE/qemu.pid"
  [[ $(tr '\0' ' ' <"/proc/$pid/cmdline" 2>/dev/null) == *"host-vm-$HOST_VM_NAME"* ]] || return 0
  kill "$pid" 2>/dev/null || return 0
  for ((n = 0; n < 50; n++)); do
    kill -0 "$pid" 2>/dev/null || return 0
    sleep 0.2
  done
  kill -9 "$pid" 2>/dev/null || true
}
