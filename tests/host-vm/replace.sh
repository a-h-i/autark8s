#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/host-vm/install and wipe, after vm.sh and tree.sh: a drive of the running host's mirror is taken out.
#   vm_with_ssh <command...>  runs one command with an ssh first on PATH that reaches the VM, for those that call ssh themselves
#   replace_old <tree>   scenarios 1 to 3 of `autark8s host replace-drive`: a look changes nothing, a good drive without its boot
#                        loader is refused until the procedure's step put it back, and the old drive is taken out, once while it
#                        is there and once after it was pulled from the running host. Leaves the old drive out of every array.
#   replace_foreign      after replace_old: the old drive becomes one that was in another server, with half of that server's mirror
#                        on it, and is plugged in again. The kernel makes an array of the half that never starts.
#   replace_new <tree>   scenarios 5, 6 and 9, after replace_old: that drive, with what was on it, is erased and filled with --new.
#                        The power is cut while the root is copied, and the same command ends it, also with a write error noted.
#                        Leaves both drives whole, so that vm_boot_alone (vm.sh) then shows that the repaired and the new boot
#                        loader start the host.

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

# replace_run <passes|refused> <text> [args]: the command, whose end and output must be these. Its log is replace-drive.log.
replace_run() {
  local want=$1 text=$2 log=$HOST_VM_STATE/replace-drive.log out status=passes
  shift 2
  out=$(vm_with_ssh tree_host "$replace_tree" replace-drive "$HOST_VM_NAME" "$@" 2>&1) || status=refused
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

# replace_pull: the old drive goes from the running host.
replace_pull() {
  vm_ssh "d=\$(basename \$(readlink -f $replace_old_drive)); p=\$(readlink -f /sys/block/\$d); while [ ! -e \"\$p/vendor\" ] || [ ! -e \"\$p/remove\" ]; do p=\${p%/*}; [ -n \"\$p\" ] || exit 1; done; echo 1 >\$p/remove; ! [ -e /sys/block/\$d ]"
}

# replace_plug: it is back, and udev has handled what is on it.
replace_plug() {
  vm_ssh "echo 1 >/sys/bus/pci/rescan; for i in \$(seq 30); do udevadm settle; [ ! -e $replace_old_drive ] || exit 0; sleep 1; done; exit 1"
}

replace_old() {
  local before good old
  good=$(vm_drive_id "${HOST_VM_SYSTEM_SERIALS[0]}") old=$(vm_drive_id "${HOST_VM_SYSTEM_SERIALS[1]}")
  replace_tree=$1 replace_good=/dev/disk/by-id/$good replace_old_drive=/dev/disk/by-id/$old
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
    vm_ssh "dd if=/dev/zero of=\$(readlink -f $replace_good-part4) count=2014 conv=fsync status=none"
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
  replace_pull
  replace_run passes "Have swapped:  $old, which is already gone from the server" --old "$old" --apply
  [[ $(vm_arrays) == "${replace_arrays//0 system/1 system}" ]] || vm_die "not every array forgot its member: $(vm_ssh cat /proc/mdstat)"
  replace_plug || vm_die "$old did not come back"
}

replace_foreign() {
  local drive=$replace_old_drive
  vm_say "making ${drive##*/} a drive of another server, with half of its mirror"
  vm_ssh "set -e
    printf 'label: gpt\nsize=1GiB, type=raid\nsize=1GiB, type=raid\n' | sfdisk --quiet --wipe always --wipe-partitions always $drive
    udevadm settle
    mdadm --create /dev/md/foreign --run --homehost=another-server --level=1 --raid-devices=2 --metadata=1.2 --assume-clean $drive-part1 $drive-part2
    udevadm settle
    mdadm --stop /dev/md/foreign
    mdadm --zero-superblock $drive-part2
    sync $drive" >&2
  replace_pull
  replace_plug || vm_die "${drive##*/} did not come back"
  [[ $(vm_ssh "cat /sys/block/md*/md/dev-\$(basename \$(readlink -f $drive-part1))/../array_state") == inactive ]] \
    || vm_die "the half of another server's mirror is not in an array that never started: $(vm_ssh cat /proc/mdstat)"
}

# replace_outside: the good drive outside its arrays: its partition table, and its first MiB, which holds the BIOS boot partition.
replace_outside() {
  vm_ssh "sfdisk --dump $replace_good; dd if=$replace_good bs=1M count=1 status=none | sha256sum"
}

# replace_root <command...>: runs it in the VM, with m the array under the root and p the new drive's partition in it.
replace_root() {
  vm_ssh "m=\$(lsblk -nsro NAME,TYPE \"\$(findmnt -no SOURCE /)\" | awk '\$2 == \"raid1\" { print \$1; exit }')
    for p in \$(lsblk -nro NAME $replace_old_drive); do [ ! -e /sys/block/\$m/md/dev-\$p ] || break; done; $*"
}

# replace_ended: right after the command said that the server may be rebooted, the root is whole on the new drive.
replace_ended() {
  [[ $(replace_root "cat /sys/block/\$m/md/dev-\$p/state") == *in_sync* ]] || vm_die "--new ended before the root was copied: $(vm_ssh cat /proc/mdstat)"
}

replace_new() {
  local tree=$1 before run new=${replace_old_drive##*/}
  before=$(replace_outside)
  vm_say "replace-drive, scenario 1: what --new would erase"
  replace_run passes "dry run: nothing changed" --new "$new"
  [[ $(replace_outside) == "$before" ]] || vm_die "a look with host replace-drive --new changed the good drive"

  vm_say "replace-drive, scenario 9: $new is filled, and the power is cut while the root is copied"
  # Killing QEMU loses what a drive was never told to flush, also what was written long before.
  vm_ssh 'for d in $(lsblk -dnro NAME); do sync "/dev/$d"; done'
  replace_run refused "The run was cut off" --new "$new" --apply &
  run=$!
  until replace_root "grep -q recover /sys/block/\$m/md/sync_action" 2>/dev/null; do
    kill -0 "$run" 2>/dev/null || vm_die "host replace-drive --new ended before the root was copied"
    sleep 1
  done
  kill -KILL "$(<"$HOST_VM_STATE/qemu.pid")"
  wait "$run"
  vm_launch
  vm_unlock "$tree"
  vm_booted

  vm_say "replace-drive, scenarios 5 and 6: the same command goes on to the end"
  replace_run passes "$HOST_VM_NAME can start from either drive, and may be rebooted." --new "$new" --apply
  replace_ended
  vm_ssh 'for m in /dev/md[0-9]*; do mdadm --wait "$m" || true; done'
  [[ $(vm_arrays) == "$replace_arrays" ]] || vm_die "the arrays are not whole after --new: $(vm_ssh cat /proc/mdstat)"
  replace_run passes "nothing is left to do" --new "$new" --apply

  vm_say "replace-drive, scenario 9: with only the root still being copied, to a drive with a write error noted, it waits before it says that the server may be rebooted"
  replace_root "echo 2000 >/proc/sys/dev/raid/speed_limit_max; mdadm /dev/\$m --fail /dev/\$p --remove /dev/\$p; mdadm --zero-superblock /dev/\$p; mdadm /dev/\$m --add /dev/\$p; udevadm settle; echo write_error >/sys/block/\$m/md/dev-\$p/state" >&2
  replace_run passes "is whole on both drives" --new "$new"
  vm_ssh 'echo 200000 >/proc/sys/dev/raid/speed_limit_max'
  # The copy ends within one round of the playbook's wait, which then has to see that it did.
  echo "replace_drive_patience: 900" >"$tree/ansible/inventory/host_vars/$HOST_VM_NAME/patience.yml"
  replace_run passes "$HOST_VM_NAME can start from either drive, and may be rebooted." --new "$new" --apply
  rm "$tree/ansible/inventory/host_vars/$HOST_VM_NAME/patience.yml"
  replace_ended
  [[ $(replace_root "cat /sys/block/\$m/md/dev-\$p/state") == *write_error* ]] || vm_die "the write error was not noted while --new waited"
  [[ $(replace_outside) == "$before" ]] || vm_die "host replace-drive --new changed the good drive outside its arrays"
  vm_with_ssh tree_host "$tree" prove mirror "$HOST_VM_NAME" >&2 || vm_die "the mirror is not whole after host replace-drive --new"
}
