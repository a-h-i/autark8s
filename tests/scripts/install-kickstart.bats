#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the scripts the install's kickstart runs, with stub tools: the drives' erase and partitioning, the UEFI boot entries, and the host's packages.

# sed_i <script> <file>: edits the file in place, as GNU `sed -i` does; BSD sed's -i takes a suffix.
sed_i() {
  sed "$1" "$2" >"$2.sed-tmp" && mv "$2.sed-tmp" "$2"
}

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  files=$repo/ansible/ansible_collections/autark8s/host/roles/install/files
  stubs=$BATS_TEST_TMPDIR/stubs
  mkdir -p "$stubs"
  export CALLS=$BATS_TEST_TMPDIR/calls STATE=$BATS_TEST_TMPDIR/state
  mkdir -p "$STATE/partitions"
  : >"$CALLS"

  # The drives: by-id name, device, type. A test edits this file.
  printf '%s\n' 'nvme-SYS /dev/nvme1n1 disk' 'nvme-A /dev/nvme0n1 disk' 'ata-B /dev/sda disk' >"$STATE/drives"
  cat >"$stubs/readlink" <<'STUB'
#!/usr/bin/env bash
dev=$(awk -v id="${@: -1}" '"/dev/disk/by-id/" $1 == id { print $2 }' "$STATE/drives")
[[ -n $dev ]] || exit 1
echo "$dev"
STUB
  # lsblk: a drive's type; its names (itself and one partition, or the count in $STATE/parts once sfdisk ran, or the numbers in LSBLK_LISTS in their order).
  cat >"$stubs/lsblk" <<'STUB'
#!/usr/bin/env bash
dev=${@: -1} part=${@: -1}
[[ $dev != *[0-9] ]] || part+=p
case "$*" in
  "-dno TYPE "*) awk -v d="$dev" '$2 == d { print $3; exit }' "$STATE/drives" ;;
  "-nlpo NAME,TYPE "*)
    echo "$dev disk"
    for n in ${LSBLK_LISTS:-$(seq 1 "$(cat "$STATE/parts" 2>/dev/null || echo 1)")}; do echo "$part$n part"; done ;;
  "-nlpo NAME "*) echo "$dev"; echo "${part}1" ;;
  "-nro PARTUUID "*) cat "$STATE/partuuids.${dev##*/}" 2>/dev/null || true ;;
esac
STUB
  for t in mdadm vgchange udevadm wipefs dnf; do
    # FAIL_ON is a pattern: a call of one of these tools that matches it fails.
    printf '#!/usr/bin/env bash\necho "%s $*" >> "$CALLS"\n[[ -z ${FAIL_ON:-} || "%s $*" != $FAIL_ON ]]\n' "$t" "$t" >"$stubs/$t"
  done
  cat >"$stubs/sfdisk" <<'STUB'
#!/usr/bin/env bash
echo "sfdisk $*" >> "$CALLS"
dev=${@: -1}
cat > "$STATE/table.${dev##*/}"
echo "${SFDISK_PARTS:-3}" > "$STATE/parts"
STUB

  # efibootmgr: prints $STATE/boot; -b <n> -B deletes an entry, -o <order> sets the order.
  cat >"$stubs/efibootmgr" <<'STUB'
#!/usr/bin/env bash
if [[ $* == "-q -b "*" -B" ]]; then
  echo "delete $3" >> "$CALLS"
  sed "/^Boot$3[* ]/d" "$STATE/boot" > "$STATE/boot.new" && mv "$STATE/boot.new" "$STATE/boot"
elif [[ $* == "-q -o "* ]]; then
  echo "order $3" >> "$CALLS"
  sed "s/^BootOrder: .*/BootOrder: $3/" "$STATE/boot" > "$STATE/boot.new" && mv "$STATE/boot.new" "$STATE/boot"
else
  cat "$STATE/boot"
fi
STUB
  chmod +x "$stubs"/*
}

# pre [assignments...]: runs the %pre script as the kickstart does, with the variables the kickstart sets above it.
pre() {
  run env PATH="$stubs:$PATH" bash -c 'set -euo pipefail
system_drives=(nvme-SYS)
other_drives=(nvme-A ata-B)
firmware=uefi
host_name=host-1
boot_mib=1024
root_mib=40960
luks_options="--encrypted --luks-version=luks2 --passphrase=secret-of-the-test"
storage_ks=$STATE/storage.ks
'"$*"'
source "$0"' "$files/kickstart-pre.sh"
}

# changed_nothing: no drive was erased or partitioned, no array was made, and no storage command was written.
changed_nothing() {
  if grep -qE '^(wipefs|sfdisk|mdadm --create)' "$CALLS"; then
    echo "a drive was changed:"
    cat "$CALLS"; return 1
  fi
  [ ! -e "$STATE/storage.ks" ]
}

esp=C12A7328-F81F-11D2-BA4B-00A0C93EC93B
bios_boot=21686148-6449-6E6F-744E-656564454649
linux=0FC63DAF-8483-4772-8E79-3D69D8477DE4
raid=A19D880F-05FC-4D3B-A006-743F0F84911E
luks="--encrypted --luks-version=luks2 --passphrase=secret-of-the-test"

@test "pre: volume groups and arrays are stopped, then the other drives and the system drive are erased, each partition before its drive" {
  pre
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$(cat "$CALLS")" = "vgchange -an
mdadm --stop --scan
udevadm settle
wipefs -a /dev/nvme0n1p1
wipefs -a /dev/nvme0n1
wipefs -a /dev/sda1
wipefs -a /dev/sda
wipefs -a /dev/nvme1n1p1
wipefs -a /dev/nvme1n1
sfdisk --wipe always --wipe-partitions always /dev/nvme1n1
udevadm settle" ]
}

@test "pre: one drive on UEFI gets an EFI partition, /boot and the root's partition, in the host file's sizes" {
  pre
  [ "$(cat "$STATE/table.nvme1n1")" = "label: gpt
first-lba: 2048
size=256MiB, type=$esp
size=1024MiB, type=$linux
size=40960MiB, type=$linux" ]
  [ "$(cat "$STATE/storage.ks")" = "ignoredisk --only-use=nvme1n1
part /boot/efi --fstype=efi --onpart=nvme1n1p1
part /boot --fstype=ext4 --onpart=nvme1n1p2
part pv.system --onpart=nvme1n1p3 $luks" ]
}

@test "pre: one drive on BIOS gets a BIOS boot partition in the EFI partition's place" {
  pre 'firmware=bios'
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$(sed -n 3p "$STATE/table.nvme1n1")" = "size=1MiB, type=$bios_boot" ]
  if grep -q "$esp" "$STATE/table.nvme1n1"; then
    echo "unexpected match in $STATE/table.nvme1n1"; return 1
  fi
  [ "$(cat "$STATE/storage.ks")" = "ignoredisk --only-use=nvme1n1
part biosboot --fstype=biosboot --onpart=nvme1n1p1
part /boot --fstype=ext4 --onpart=nvme1n1p2
part pv.system --onpart=nvme1n1p3 $luks" ]
  if grep -q '^mdadm --create' "$CALLS"; then
    echo "unexpected match in $CALLS"; return 1
  fi
}

@test "pre: a mirror on UEFI partitions every system drive alike and makes one array for the EFI partitions, /boot and the root" {
  pre 'system_drives=(nvme-SYS nvme-A); other_drives=(ata-B)'
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$(cat "$STATE/table.nvme1n1")" = "label: gpt
first-lba: 2048
size=256MiB, type=$esp
size=1024MiB, type=$raid
size=40960MiB, type=$raid" ]
  cmp "$STATE/table.nvme1n1" "$STATE/table.nvme0n1"
  [ "$(sed -n '/^wipefs -a \/dev\/sda$/,$p' "$CALLS" | tail -n +2)" = "wipefs -a /dev/nvme1n1p1
wipefs -a /dev/nvme1n1
wipefs -a /dev/nvme0n1p1
wipefs -a /dev/nvme0n1
sfdisk --wipe always --wipe-partitions always /dev/nvme1n1
udevadm settle
sfdisk --wipe always --wipe-partitions always /dev/nvme0n1
udevadm settle
mdadm --create /dev/md/esp --run --homehost=host-1 --level=1 --raid-devices=2 --metadata=1.0 /dev/nvme1n1p1 /dev/nvme0n1p1
wipefs -a /dev/md/esp
mdadm --create /dev/md/boot --run --homehost=host-1 --level=1 --raid-devices=2 --metadata=1.2 /dev/nvme1n1p2 /dev/nvme0n1p2
wipefs -a /dev/md/boot
mdadm --create /dev/md/root --run --homehost=host-1 --level=1 --raid-devices=2 --metadata=1.2 /dev/nvme1n1p3 /dev/nvme0n1p3
wipefs -a /dev/md/root
udevadm settle" ]
  [ "$(cat "$STATE/storage.ks")" = "ignoredisk --only-use=nvme1n1,nvme0n1
raid /boot/efi --device=esp --useexisting --fstype=efi
raid /boot --device=boot --useexisting --fstype=ext4
raid pv.system --device=root --useexisting $luks" ]
}

@test "pre: a mirror on BIOS has a BIOS boot partition on every system drive, and no array for them" {
  pre 'system_drives=(nvme-SYS nvme-A); other_drives=(ata-B); firmware=bios'
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$(sed -n 3p "$STATE/table.nvme0n1")" = "size=1MiB, type=$bios_boot" ]
  [ "$(grep -c '^mdadm --create' "$CALLS")" -eq 2 ]
  if grep -q 'md/esp' "$CALLS"; then
    echo "unexpected match in $CALLS"; return 1
  fi
  [ "$(cat "$STATE/storage.ks")" = "ignoredisk --only-use=nvme1n1,nvme0n1
part biosboot --fstype=biosboot --onpart=nvme1n1p1
part biosboot --fstype=biosboot --onpart=nvme0n1p1
raid /boot --device=boot --useexisting --fstype=ext4
raid pv.system --device=root --useexisting $luks" ]
}

@test "pre: a mirror of three drives has three members in every array" {
  pre 'system_drives=(nvme-SYS nvme-A ata-B); other_drives=()'
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  grep -qx 'mdadm --create /dev/md/root --run --homehost=host-1 --level=1 --raid-devices=3 --metadata=1.2 /dev/nvme1n1p3 /dev/nvme0n1p3 /dev/sda3' "$CALLS"
  [ "$(sed -n 1p "$STATE/storage.ks")" = "ignoredisk --only-use=nvme1n1,nvme0n1,sda" ]
}

@test "pre: an unencrypted root has no LUKS options, on one drive and on a mirror, and no other drive means none is erased" {
  pre 'luks_options=; other_drives=()'
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$(sed -n 4p "$STATE/storage.ks")" = "part pv.system --onpart=nvme1n1p3 " ]
  [ "$(grep -c '^wipefs' "$CALLS")" -eq 2 ]
  pre 'luks_options=; system_drives=(nvme-SYS nvme-A); other_drives=()'
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$(sed -n 4p "$STATE/storage.ks")" = "raid pv.system --device=root --useexisting " ]
}

@test "pre: a drive that is gone, in any place, stops the install before any drive is changed" {
  sed_i '/^ata-B /d' "$STATE/drives"
  pre
  [ "$status" -ne 0 ]
  [[ "$output" == *"install: the drive ata-B isn't on the server"* ]]
  changed_nothing
  pre 'system_drives=(nvme-SYS ata-B); other_drives=(nvme-A)'
  [ "$status" -ne 0 ]
  [[ "$output" == *"install: the drive ata-B isn't on the server"* ]]
  changed_nothing
  printf '%s\n' 'nvme-A /dev/nvme0n1 disk' >"$STATE/drives"
  pre
  [ "$status" -ne 0 ]
  [[ "$output" == *"install: the drive nvme-SYS isn't on the server"* ]]
  changed_nothing
}

@test "pre: a name that is a partition now, or two names for one device, stops the install before any drive is changed" {
  sed_i 's|^nvme-A .*|nvme-A /dev/nvme0n1p2 part|' "$STATE/drives"
  pre
  [ "$status" -ne 0 ]
  [[ "$output" == *"install: the drive nvme-A is /dev/nvme0n1p2, not a whole disk"* ]]
  changed_nothing
  sed_i 's|^nvme-A .*|nvme-A /dev/nvme1n1 disk|' "$STATE/drives"
  pre
  [ "$status" -ne 0 ]
  [[ "$output" == *"install: the drives nvme-SYS and nvme-A are both /dev/nvme1n1"* ]]
  changed_nothing
  pre 'system_drives=(nvme-SYS nvme-A); other_drives=(ata-B)'
  [ "$status" -ne 0 ]
  [[ "$output" == *"install: the drives nvme-SYS and nvme-A are both /dev/nvme1n1"* ]]
  changed_nothing
}

@test "pre: an array that can't be stopped stops the install before any drive is changed" {
  FAIL_ON='mdadm --stop*' pre
  [ "$status" -ne 0 ]
  changed_nothing
}

@test "pre: a drive that can't be erased stops the install before any drive is partitioned" {
  FAIL_ON='wipefs -a /dev/nvme0n1p1' pre
  [ "$status" -ne 0 ]
  [ "$(grep -c '^wipefs' "$CALLS")" = 1 ]
  if grep -qE '^(sfdisk|mdadm --create)' "$CALLS"; then
    echo "unexpected match in $CALLS"; return 1
  fi
  [ ! -e "$STATE/storage.ks" ]
  FAIL_ON='wipefs -a /dev/nvme1n1' pre
  [ "$status" -ne 0 ]
  if grep -qE '^(sfdisk|mdadm --create)' "$CALLS"; then
    echo "unexpected match in $CALLS"; return 1
  fi
}

@test "pre: a firmware that is neither UEFI nor BIOS stops the install before any drive is changed" {
  pre 'firmware=coreboot'
  [ "$status" -ne 0 ]
  [[ "$output" == *"install: the firmware is coreboot, neither uefi nor bios"* ]]
  changed_nothing
}

@test "pre: each file system gets the partition made for it, in whatever order lsblk lists them, on one drive and on a mirror" {
  local order firmware first
  for order in '3 1 2' '2 1 3' '2 3 1'; do
    for firmware in uefi bios; do
      first="part /boot/efi --fstype=efi"
      [[ $firmware == uefi ]] || first="part biosboot --fstype=biosboot"
      LSBLK_LISTS=$order pre "firmware=$firmware; system_drives=(ata-B); other_drives=(nvme-A)"
      [ "$status" -eq 0 ] || {
        echo "$output"; return 1
      }
      [ "$(cat "$STATE/storage.ks")" = "ignoredisk --only-use=sda
$first --onpart=sda1
part /boot --fstype=ext4 --onpart=sda2
part pv.system --onpart=sda3 $luks" ]
    done
    : >"$CALLS"
    LSBLK_LISTS=$order pre 'system_drives=(nvme-SYS ata-B); other_drives=(nvme-A)'
    [ "$status" -eq 0 ] || {
      echo "$output"; return 1
    }
    [ "$(sed -n 's/^mdadm --create \([^ ]*\) .* --metadata=[^ ]* /\1 /p' "$CALLS")" = "/dev/md/esp /dev/nvme1n1p1 /dev/sda1
/dev/md/boot /dev/nvme1n1p2 /dev/sda2
/dev/md/root /dev/nvme1n1p3 /dev/sda3" ]
  done
}

@test "pre: three partitions that are not numbers 1, 2 and 3 make no array and write no storage command" {
  LSBLK_LISTS='1 2 4' pre 'system_drives=(nvme-SYS nvme-A); other_drives=(ata-B)'
  [ "$status" -ne 0 ]
  [[ "$output" == *"install: /dev/nvme1n1 has the partitions /dev/nvme1n1p1 /dev/nvme1n1p2 /dev/nvme1n1p4 after partitioning, not /dev/nvme1n1p1 /dev/nvme1n1p2 /dev/nvme1n1p3"* ]]
  if grep -q '^mdadm --create' "$CALLS"; then
    echo "unexpected match in $CALLS"; return 1
  fi
  [ ! -e "$STATE/storage.ks" ]
}

@test "pre: a system drive without its three partitions after partitioning makes no array and writes no storage command" {
  SFDISK_PARTS=2 pre 'system_drives=(nvme-SYS nvme-A); other_drives=(ata-B)'
  [ "$status" -ne 0 ]
  [[ "$output" == *"install: /dev/nvme1n1 has the partitions /dev/nvme1n1p1 /dev/nvme1n1p2 after partitioning, not /dev/nvme1n1p1 /dev/nvme1n1p2 /dev/nvme1n1p3"* ]]
  if grep -q '^mdadm --create' "$CALLS"; then
    echo "unexpected match in $CALLS"; return 1
  fi
  [ ! -e "$STATE/storage.ks" ]
}

# entries <order> <line>...: the firmware's entries as efibootmgr prints them. A partition id that exists has a file in $STATE/partitions.
entries() {
  {
    echo "BootCurrent: 0004"
    echo "Timeout: 0 seconds"
    echo "BootOrder: $1"; shift
    printf '%s\n' "$@"
  } >"$STATE/boot"
}
net='UEFI PXEv4 (MAC:525400005301)	PciRoot(0x0)/Pci(0x2,0x0)/MAC(525400005301,1)/IPv4(0.0.0.0,0,DHCP,0.0.0.0,0.0.0.0,0.0.0.0)'
disk() { printf '%s\tHD(1,GPT,%s,0x800,0x80000)/\\EFI\\%s\\shimx64.efi' "$1" "$2" "$1"; }

# boot_entries <earlier order> [system drive...]: runs the boot-entry script as the kickstart does; prints nothing.
# A system drive's partitions are the ids in $STATE/partuuids.<drive>; nvme-SYS, the default, holds aaaa-1111.
boot_entries() {
  local earlier=$1
  shift
  echo aaaa-1111 >"$STATE/partuuids.nvme-SYS"
  run env PATH="$stubs:$PATH" bash -c 'set -euo pipefail
earlier_order=$1
shift
system_drives=("$@")
partitions=$STATE/partitions
source "$0"' "$files/kickstart-boot-entries.sh" "$earlier" "${@:-nvme-SYS}"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

order() { sed -n 's/^BootOrder: //p' "$STATE/boot"; }

@test "boot entries: the network stays first, an erased system's entry is removed, and the new system follows the network" {
  touch "$STATE/partitions/aaaa-1111"
  entries 0007,0004,0002 "Boot0002* $(disk debian bbbb-2222)" "Boot0004* $net" "Boot0007* $(disk AlmaLinux aaaa-1111)"
  boot_entries 0004,0002
  [ "$(order)" = 0004,0007 ]
  [ "$(grep -c '^delete' "$CALLS")" -eq 1 ]
  grep -qx 'delete 0002' "$CALLS"
  if grep -q '^Boot0002' "$STATE/boot"; then
    echo "unexpected match in $STATE/boot"; return 1
  fi
}

@test "boot entries: a system that was first stays first, and the new entry under the old number takes its place" {
  touch "$STATE/partitions/aaaa-1111"
  entries 0002,0004 "Boot0002* $(disk AlmaLinux aaaa-1111)" "Boot0004* $net"
  boot_entries 0002,0004
  [ "$(order)" = 0002,0004 ]
  if grep -q '^delete' "$CALLS"; then
    echo "unexpected match in $CALLS"; return 1
  fi
}

@test "boot entries: with only the network before, or nothing at all, the new system is added after it" {
  touch "$STATE/partitions/aaaa-1111"
  entries 0007,0004 "Boot0004* $net" "Boot0007* $(disk AlmaLinux aaaa-1111)"
  boot_entries 0004
  [ "$(order)" = 0004,0007 ]
  entries 0007 "Boot0007* $(disk AlmaLinux aaaa-1111)"
  boot_entries ''
  [ "$(order)" = 0007 ]
}

@test "boot entries: an entry whose partition is still there is kept, after the new system" {
  touch "$STATE/partitions/aaaa-1111" "$STATE/partitions/cccc-3333"
  entries 0007,0004,0003,0002 "Boot0002* $(disk debian bbbb-2222)" "Boot0003* $(disk usb cccc-3333)" "Boot0004* $net" "Boot0007* $(disk AlmaLinux aaaa-1111)"
  boot_entries 0004,0003,0002
  [ "$(order)" = 0004,0007,0003 ]
  grep -q '^Boot0003' "$STATE/boot"
}

@test "boot entries: a firmware entry without a partition, such as its own menu, is never removed" {
  touch "$STATE/partitions/aaaa-1111"
  entries 0007,0000,0004 "Boot0000* UiApp	FvVol(7cb8bdc9-f8eb-4f34-aaea-3ee4af6516a1)/FvFile(462caa21-7614-4503-836e-8ab6f4662331)" "Boot0004* $net" "Boot0007* $(disk AlmaLinux aaaa-1111)"
  boot_entries 0000,0004
  [ "$(order)" = 0007,0000,0004 ]
  if grep -q '^delete' "$CALLS"; then
    echo "unexpected match in $CALLS"; return 1
  fi
}

@test "boot entries: a mirror keeps the entry of every member, in the installer's order, in the erased system's place" {
  touch "$STATE/partitions/aaaa-1111" "$STATE/partitions/dddd-4444"
  echo dddd-4444 >"$STATE/partuuids.nvme-A"
  entries 0003,0002,0004,0005 "Boot0002* $(disk AlmaLinux aaaa-1111)" "Boot0003* $(disk AlmaLinux dddd-4444)" "Boot0004* $net" "Boot0005* $(disk debian bbbb-2222)"
  boot_entries 0004,0005 nvme-SYS nvme-A
  [ "$(order)" = 0004,0003,0002 ]
  grep -qx 'delete 0005' "$CALLS"
}

@test "boot entries: a mirror installed over a mirror keeps both entries once each" {
  touch "$STATE/partitions/aaaa-1111" "$STATE/partitions/dddd-4444"
  echo dddd-4444 >"$STATE/partuuids.nvme-A"
  entries 0003,0002,0004 "Boot0002* $(disk AlmaLinux aaaa-1111)" "Boot0003* $(disk AlmaLinux dddd-4444)" "Boot0004* $net"
  boot_entries 0002,0003,0004 nvme-SYS nvme-A
  [ "$(order)" = 0003,0002,0004 ]
  if grep -q '^delete' "$CALLS"; then
    echo "unexpected match in $CALLS"; return 1
  fi
}

@test "boot entries: an entry on another drive's partition is not the new system's, wherever the installer put it" {
  touch "$STATE/partitions/aaaa-1111" "$STATE/partitions/cccc-3333"
  entries 0003,0007,0004 "Boot0003* $(disk usb cccc-3333)" "Boot0004* $net" "Boot0007* $(disk AlmaLinux aaaa-1111)"
  boot_entries 0004,0003
  [ "$(order)" = 0004,0007,0003 ]
}

@test "boot entries: an entry the earlier order did not hold stays in the order, after the others" {
  touch "$STATE/partitions/aaaa-1111"
  entries 0007,0004 "Boot0004* $net" "Boot0007* $(disk AlmaLinux aaaa-1111)"
  boot_entries ''
  [ "$(order)" = 0007,0004 ]
  touch "$STATE/partitions/cccc-3333"
  entries 0007,0004,0009,0002 "Boot0002* $(disk debian bbbb-2222)" "Boot0004* $net" "Boot0007* $(disk AlmaLinux aaaa-1111)" "Boot0009* $(disk usb cccc-3333)"
  boot_entries 0004,0002
  [ "$(order)" = 0004,0007,0009 ]
}

@test "boot entries: no entry on a system drive is an error, and nothing is changed" {
  entries '' "Boot0004* $net"
  sed_i '/^BootOrder/d' "$STATE/boot"
  run env PATH="$stubs:$PATH" bash -c 'set -euo pipefail; earlier_order=0004; system_drives=(nvme-SYS); partitions=$STATE/partitions; source "$0"' "$files/kickstart-boot-entries.sh"
  [ "$status" -ne 0 ]
  [[ "$output" == *"install: the installer wrote no boot entry"* ]]
  [ ! -s "$CALLS" ]
  touch "$STATE/partitions/cccc-3333"
  entries 0003,0004 "Boot0003* $(disk usb cccc-3333)" "Boot0004* $net"
  run env PATH="$stubs:$PATH" bash -c 'set -euo pipefail; earlier_order=0004; system_drives=(nvme-SYS); partitions=$STATE/partitions; source "$0"' "$files/kickstart-boot-entries.sh"
  [ "$status" -ne 0 ]
  [[ "$output" == *"install: the installer wrote no boot entry"* ]]
  [ ! -s "$CALLS" ]
}

# packages: runs the package script as the kickstart does, writing the key and the repository file under $STATE.
packages() {
  run env PATH="$stubs:$PATH" bash -c 'set -euo pipefail
autark8s_key="a key
of two lines"
autark8s_repo="[autark8s]
baseurl=https://rpm.example.com/almalinux/\$releasever/\$basearch/"
key_file=$STATE/key
repo_file=$STATE/repo
source "$0"
echo "the script went on"' "$files/kickstart-packages.sh"
}

@test "packages: the key and the repository file are written as given, then EPEL is enabled, then autark8s-host is installed without weak dependencies" {
  packages
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$(cat "$STATE/key")" = "a key
of two lines" ]
  [ "$(cat "$STATE/repo")" = '[autark8s]
baseurl=https://rpm.example.com/almalinux/$releasever/$basearch/' ]
  [ "$(cat "$CALLS")" = "dnf install -y epel-release
dnf install -y --setopt=install_weak_deps=False autark8s-host" ]
}

@test "packages: a package that can't be installed stops the install" {
  FAIL_ON='dnf install*autark8s-host' packages
  [ "$status" -ne 0 ]
  [[ "$output" != *"the script went on"* ]]
  FAIL_ON='dnf install -y epel-release' packages
  [ "$status" -ne 0 ]
  if grep -q autark8s-host <(tail -n 1 "$CALLS"); then
    echo "autark8s-host was installed after EPEL could not be enabled"; return 1
  fi
}
