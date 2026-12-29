#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/host-vm/install and wipe, after vm.sh and tree.sh: a drive of the running host's mirror is taken out.
#   vm_ssh_on_path       puts an ssh that reaches the VM first on PATH, for the commands that call ssh themselves
#   replace_old <tree>   scenarios 1 to 3 of `autark8s host replace-drive`: a look changes nothing, a good drive without its boot
#                        loader is refused until the procedure's step put it back, and the old drive is taken out, once while it
#                        is there and once after it was pulled from the running host. Leaves both drives whole, so that
#                        vm_boot_alone (vm.sh) then shows that the repaired boot loader starts the host.

vm_ssh_on_path() {
  local options
  mapfile -t options < <(vm_ssh_options)
  mkdir -p "$HOST_VM_STATE/bin"
  {
    echo '#!/bin/sh'
    printf 'exec %q' "$(command -v ssh)"
    printf ' %q' "${options[@]}" -o StrictHostKeyChecking=yes
    echo ' "$@"'
  } >"$HOST_VM_STATE/bin/ssh"
  chmod +x "$HOST_VM_STATE/bin/ssh"
  [[ $PATH == "$HOST_VM_STATE/bin:"* ]] || PATH=$HOST_VM_STATE/bin:$PATH
}

# replace_run <passes|refused> <text> [args]: the command, whose end and output must be these. Its log is replace-drive.log.
replace_run() {
  local want=$1 text=$2 log=$HOST_VM_STATE/replace-drive.log out status=passes
  shift 2
  out=$(tree_host "$replace_tree" replace-drive "$HOST_VM_NAME" "$@" 2>&1) || status=refused
  printf '=== replace-drive %s: %s\n%s\n' "$*" "$status" "$out" >>"$log"
  [[ $status == "$want" && $out == *"$text"* ]] || {
    tail -n 30 <<<"$out" >&2
    vm_die "host replace-drive $*: it should be '$want' and say: $text"
  }
}

# replace_layout: the partition table of each system drive, each array's members and their states, and the boot entries.
replace_layout() {
  vm_ssh "sfdisk --dump $replace_good; sfdisk --dump $replace_old_drive; grep -H . /sys/block/md*/md/dev-*/state; efibootmgr 2>/dev/null | grep -v BootCurrent || true"
}

# replace_fill_again: the old drive's partitions go back into the arrays, and the copy ends.
replace_fill_again() {
  vm_ssh "udevadm settle; while read -r md number; do mdadm /dev/\$md --add \"\$(readlink -f $replace_old_drive-part\$number)\"; done; for m in /dev/md[0-9]*; do mdadm --wait \$m || true; done" <<<"$replace_members" >&2
  [[ $(vm_arrays) == "$replace_arrays" ]] || vm_die "the arrays are not whole again: $(vm_ssh cat /proc/mdstat)"
}

replace_old() {
  local before good old
  good=$(vm_drive_id "${HOST_VM_SYSTEM_SERIALS[0]}") old=$(vm_drive_id "${HOST_VM_SYSTEM_SERIALS[1]}")
  replace_tree=$1 replace_good=/dev/disk/by-id/$good replace_old_drive=/dev/disk/by-id/$old
  vm_ssh_on_path
  # Ansible names the connection it keeps open by host and port, and every VM has the same address.
  mkdir -p "$replace_tree/ansible/inventory/host_vars/$HOST_VM_NAME"
  echo "ansible_port: $VM_PORT" >"$replace_tree/ansible/inventory/host_vars/$HOST_VM_NAME/port.yml"
  vm_ssh 'for m in /dev/md[0-9]*; do mdadm --wait "$m" || true; done'
  replace_arrays=$(vm_arrays)
  replace_members=$(vm_ssh "for p in \$(lsblk -nro NAME $replace_old_drive | sort -u); do for s in /sys/block/md*/slaves/\$p; do [ ! -e \$s ] || { s=\${s%/slaves/*}; echo \${s##*/} \$(cat /sys/class/block/\$p/partition); }; done; done")
  before=$(replace_layout)

  vm_say "replace-drive, scenario 1: a look changes nothing"
  replace_run passes "Nothing is missing"
  replace_run passes "dry run: nothing changed" --old "$old"
  [[ $(replace_layout) == "$before" ]] || vm_die "a look with host replace-drive changed the host"

  vm_say "replace-drive, scenario 3: $good without its boot loader"
  if [[ $HOST_VM_FIRMWARE == bios ]]; then
    vm_ssh "dd if=/dev/zero of=\$(readlink -f $replace_good-part1) bs=1M count=1 conv=fsync status=none"
  else
    vm_ssh "id=\$(lsblk -dnro PARTUUID $replace_good-part1); efibootmgr -q -B -b \$(efibootmgr | grep \"\$id\" | sed -n 's/^Boot\\(....\\).*/\\1/p')"
  fi
  before=$(replace_layout)
  replace_run refused "Put the boot loader on $good" --old "$old" --apply
  [[ $(replace_layout) == "$before" ]] || vm_die "a refused host replace-drive changed the host"
  # The step of docs/procedures/replace-a-mirrored-drive.md, "The boot loader on the drive that stays".
  if [[ $HOST_VM_FIRMWARE == bios ]]; then
    vm_ssh "grub2-install --target=i386-pc \"\$(readlink -f $replace_good)\"" >&2
  else
    vm_ssh "efibootmgr -q --create --disk $replace_good --part 1 --label AlmaLinux --loader '\\EFI\\almalinux\\shimx64.efi'" >&2
  fi

  vm_say "replace-drive, scenario 2: $old is still there"
  replace_run passes "Has to stay:   serial ${HOST_VM_SYSTEM_SERIALS[0]}" --old "$old" --apply
  [[ $(vm_arrays) == "${replace_arrays//0 system/1 system}" ]] || vm_die "not every array lost its member: $(vm_ssh cat /proc/mdstat)"
  replace_fill_again

  vm_say "replace-drive, scenario 2: $old is pulled from the running host"
  vm_ssh "d=\$(basename \$(readlink -f $replace_old_drive)); p=\$(readlink -f /sys/block/\$d); while [ ! -e \"\$p/vendor\" ] || [ ! -e \"\$p/remove\" ]; do p=\${p%/*}; [ -n \"\$p\" ] || exit 1; done; echo 1 >\$p/remove; ! [ -e /sys/block/\$d ]"
  replace_run passes "Have swapped:  $old, which is already gone from the server" --old "$old" --apply
  [[ $(vm_arrays) == "${replace_arrays//0 system/1 system}" ]] || vm_die "not every array forgot its member: $(vm_ssh cat /proc/mdstat)"
  vm_ssh 'echo 1 >/sys/bus/pci/rescan'
  replace_fill_again
}
