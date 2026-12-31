# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# mirror.sh <host> <degraded drive id, or empty> <stays, fill or empty> <address> <system array>
#   <number of its drives> <drive id>... <volume group on it>...: run by `autark8s host prove mirror`,
# with what the host file states.
#
# Proves that a mirrored host (`storage.system.on` names an array) keeps its
# system on the mirror. Reads the host over one SSH connection and prints
# PASS when:
#
# - every array on the system drives is RAID1, running, with a member up on
#   every system drive and no rebuild under way;
# - the root, `/boot`, `/boot/efi` and each volume group on the system array sit
#   on those arrays;
# - on BIOS, the boot loader is on every system drive: GRUB's boot code in the first
#   440 bytes, pointing at the start of the drive's BIOS boot partition, which
#   holds a core image (each drive on its own), and the core image is the same
#   on every drive. A used drive's old core image differs from this system's,
#   so a skipped `grub2-install` on such a drive is caught;
# - on UEFI, the firmware's boot order has an active entry for every system drive's
#   member of the array under `/boot/efi`, and no entry that loads the installed
#   system names a partition that is gone. Entries are told apart by partition id
#   and file, never by label, so another system's or a USB stick's fails nothing. On a host with both boot
#   loaders the file that the entry names is there too;
# - on a host with both boot loaders, both are there: on UEFI the one for BIOS is proven too, as above,
#   and on BIOS, where the boot entries can't be read, `EFI/BOOT/BOOTX64.EFI` is on the EFI partition.
#   Such a host has a BIOS boot partition before the first megabyte, where only our install puts one;
# - `/etc/mdadm.conf` names every array and `mdmonitor` is active.
#
# Otherwise it prints one line, `FAIL:` and what is wrong, and exits 1.
#
# A `WARNING:` line comes before PASS for each drive with places that an array
# knows it can't read. Members are up and in sync with such places too. Another says
# that the BIOS boot loader of a host with both is older than the installed package.
#
# `--degraded <drive id>` proves the host after that drive of the system array
# was failed, removed or replaced by a blank one: every array lacks exactly its
# member on that drive, runs, and the boot loader is checked on the other
# drives only. The drive may be gone from the host, or on it and blank, and its
# boot entry may name a partition that is gone. On UEFI the entries of a drive that
# stays must also agree on one loader of the installed system, whose file is there.
#
# With `stays` it judges the other drive alone, for `autark8s host replace-drive`,
# while that drive may still have members: what any other drive holds, and a copy
# onto it, is passed over. `fill` is the same while the named drive is about to be
# erased: an array that has no member on the drive that stays is passed over too. A fault of the boot loader exits 2 here, and no answer in
# time 3.
#
# The drive that was named is never read: one that is failing may never answer.
# The host has MIRROR_LIMIT seconds for its whole answer.
#
# Nothing is found by an array's name or a kernel name (`md2`, `sda`): the drives
# are the host file's ids, and the rest is followed from the mounts. The host is
# read, never changed, and no secret is needed.
set -euo pipefail

# die <message>: the arguments or the host file are wrong.
die() {
  echo "$*" >&2
  exit 1
}

fail_code=1
fail() {
  echo "FAIL: $*"
  exit "${fail_code:-1}"
}

host=$1
degraded=$2
stays=$3
limit=${MIRROR_LIMIT:-180}
address=$4
on=$5
drives=("${@:7:$6}")
vgs=("${@:7+$6}")
((${#drives[@]} > 0)) || die "$host's system is not on an array: autark8s host prove mirror is for a mirrored host"
if [[ -n $degraded ]]; then
  [[ " ${drives[*]} " == *" $degraded "* ]] \
    || die "$degraded is not a drive of $host's system array $on: ${drives[*]}"
fi
for word in "${drives[@]}" "${vgs[@]}"; do
  [[ $word =~ ^[A-Za-z0-9._:-]+$ ]] || die "$host's host file has a name autark8s will not send to a host: $word"
done
[[ $address =~ ^([0-9]{1,3}\.){3}[0-9]{1,3}$ ]] || die "$host's address is not an IPv4 address: $address"

# What is read on the host: sysfs for the arrays and what sits on what, findmnt
# and pvs for the mounts and the volume groups, dd for the boot loader. Every
# command only reads. The lines are the host's whole answer, and the judgment
# below is made on this machine.
read -r -d '' remote_body <<'EOF' || true
r() { v=$(cat "$1" 2>/dev/null); echo "${v:-?}" | tr ' ' '_'; }
if [ -d /sys/firmware/efi ]; then
  echo "firmware uefi"
  entries=$(efibootmgr 2>/dev/null) && printf '%s\n' "$entries" | sed 's/^/efi /'
else
  echo "firmware bios"
fi
find /boot/efi -xdev -type f 2>/dev/null | sed 's|^/boot/efi|loader |'
# i386-pc is GRUB's name for BIOS.
for f in /boot/grub2/i386-pc/*; do
  of_package=/usr/lib/grub/i386-pc/${f##*/}
  [ ! -f "$of_package" ] || cmp -s "$f" "$of_package" || { echo "grub old"; break; }
done
# core_image <device> <sectors>: the checksum and the length of what one read gave; dd counts what it handed on, also when a read fails.
# dd and sha256sum end at the same time: the checksum is written once dd has ended.
core_image() {
  read_once=$(
    exec 3>&1
    sum=$(LC_ALL=C dd if="$1" bs=512 skip=1 count="$2" 2>&3 | sha256sum)
    echo "sum $sum"
  )
  echo "$(echo "$read_once" | sed -n 's/^sum \([0-9a-f]\{64\}\) .*/\1/p') $(echo "$read_once" | sed -n 's/^\([0-9]*\) bytes.*/\1/p')"
}
stack=
climb() { for h in "/sys/class/block/$1"/holders/*; do [ -e "$h" ] && { stack=$stack,/dev/${h##*/}; climb "${h##*/}"; }; done; }
for id in $ids; do
  p=/dev/disk/by-id/$id
  if [ -b "$p" ]; then
    d=$(readlink -f "$p")
    echo "drive $id ${d##*/}"
    [ "$id" != "$skip" ] || continue
    for h in "/sys/class/block/${d##*/}/${d##*/}"*; do climb "${h##*/}"; done
    echo "boot440 $id $(dd if="$d" bs=440 count=1 status=none 2>/dev/null | grep -ac GRUB) $(od -An -tu8 -j92 -N8 "$d" 2>/dev/null | tr -d ' ')"
    bp=$(lsblk -rno NAME,PARTTYPE "$d" 2>/dev/null | awk 'tolower($2) == "21686148-6449-6e6f-744e-656564454649" { print $1; exit }')
    if [ -n "$bp" ]; then
      echo "biosboot $id $bp $(r "/sys/class/block/$bp/start") $(dd if="/dev/$bp" bs=512 count=1 status=none 2>/dev/null | tr -d '\000' | wc -c | tr -d ' ')"
      n=$(od -An -tu2 -j508 -N2 "/dev/$bp" 2>/dev/null | tr -d ' ')
      echo "coreimage $id ${n:-?} $(core_image "/dev/$bp" "${n:-0}")"
    else
      echo "biosboot $id none"
    fi
  else
    echo "drive $id absent"
  fi
done
for t in / /boot /boot/efi; do
  s=$(findmnt -n -o SOURCE --mountpoint "$t" 2>/dev/null)
  if [ -n "$s" ]; then echo "mount $t $(readlink -f "$s" | sed 's|.*/||')"; else echo "mount $t none"; fi
done
# With a drive to leave alone, LVM looks only at what sits on the others.
only=
stack=${stack#,}
[ -z "$skip" ] || only="--devices ${stack:-none}"
pvs $only --noheadings -o vg_name,pv_name 2>/dev/null | while read -r vg pv; do
  echo "pv $vg $(readlink -f "$pv" | sed 's|.*/||')"
done
for b in /sys/class/block/*; do
  n=${b##*/}
  for s in "$b"/slaves/*; do [ -e "$s" ] && echo "slave $n ${s##*/}"; done
  if [ -f "$b/partition" ]; then echo "part $n $(basename "$(dirname "$(readlink -f "$b")")") $(sed -n 's/^PARTUUID=//p' "$b/uevent" 2>/dev/null)"; fi
done
for b in /sys/block/md*; do
  [ -d "$b/md" ] || continue
  n=${b##*/}
  u=$(udevadm info --query=property --name="/dev/$n" 2>/dev/null | sed -n 's/^MD_UUID=//p')
  echo "md $n level=$(r "$b/md/level") disks=$(r "$b/md/raid_disks") degraded=$(r "$b/md/degraded") state=$(r "$b/md/array_state") action=$(r "$b/md/sync_action") uuid=${u:-?}"
  for m in "$b"/md/dev-*; do [ -d "$m" ] && echo "member $n ${m##*/dev-} $(r "$m/state") $(grep -c . "$m/bad_blocks" 2>/dev/null)"; done
done
if [ -r /etc/mdadm.conf ]; then sed -n 's/^\(ARRAY .*\)/conf \1/p' /etc/mdadm.conf; fi
echo "monitor $(systemctl is-active mdmonitor 2>/dev/null | head -n 1)"
echo end
EOF
remote="ids='${drives[*]}' skip='$degraded'"$'\n'"$remote_body"

work=
cleanup() {
  # bash 5.2 can run this in a child signalled before the child has reset its traps.
  [[ $BASHPID == "$$" ]] || return 0
  # shellcheck disable=SC2046 # one word a process
  kill $(jobs -p) 2>/dev/null || true
  wait
  rm -rf -- "$work"
}
trap cleanup EXIT
# A trapped TERM is run only once the folder's name is assigned.
trap 'exit 143' TERM
work=$(mktemp -d)
trap - TERM
# The limit is held here: a read that a drive never answers can't be ended on the host.
# shellcheck disable=SC2086 # the options are words
ssh $SSH_OPTIONS -o BatchMode=yes -o ConnectTimeout=10 "root@$address" "$remote" >"$work/answer" 2>"$work/err" &
asked=$!
(
  trap 'kill $(jobs -p) 2>/dev/null; wait; exit' TERM
  sleep "$limit" &
  wait "$!" && touch "$work/late" && kill "$asked"
) >/dev/null 2>&1 &
watch=$!
code=0
wait "$asked" || code=$?
kill "$watch" 2>/dev/null || true
[[ ! -e $work/late ]] || fail_code=${stays:+3} fail "$host did not answer within $limit seconds: a drive may not answer any more"
((code == 0)) || fail "cannot read $host over SSH: $(head -n 1 "$work/err")"
answer=$(<"$work/answer")
grep -qx end <<<"$answer" || fail "the answer of $host was cut short"

firmware=
monitor=
declare -A drive_kernel disk_id part_disk slaves members
declare -A md_level=() md_disks md_degraded md_state md_action md_uuid member_state member_unreadable
declare -A mount_dev pv_devs boot_marker boot_sector bios_part bios_start bios_nz core_sectors core_sum core_bytes loader_file
declare -A part_id entry_active entry_part entry_loader
boot_order=
grub_old=
boot_entries=()
partition_ids=" "
conf=()

# read_boot_entry <line of efibootmgr>: the boot order, or an entry whose device
# path, which follows the label and a tab, names a GPT partition.
read_boot_entry() {
  local line=$1 number active path
  if [[ $line == "BootOrder: "* ]]; then
    boot_order=${line#BootOrder: }
    return
  fi
  [[ $line =~ ^Boot([0-9A-Fa-f]{4})(\*?) ]] || return 0
  number=${BASH_REMATCH[1]} active=${BASH_REMATCH[2]}
  path=${line##*$'\t'}
  [[ $line == *$'\t'* && $path =~ (^|/)HD\([0-9]+,GPT,([0-9A-Fa-f-]+),[^\)]*\)(.*) ]] || return 0
  boot_entries+=("$number")
  entry_active[$number]=$active
  entry_part[$number]=${BASH_REMATCH[2],,}
  entry_loader[$number]=${BASH_REMATCH[3],,}
}

while read -r kind rest; do
  if [[ $kind == efi ]]; then
    read_boot_entry "$rest"
    continue
  fi
  if [[ $kind == loader ]]; then
    rest=${rest//\//\\}
    loader_file[${rest,,}]=1
    continue
  fi
  set -f # a value such as ? is not a pattern
  # shellcheck disable=SC2086 # the fields of one line
  set -- $rest
  set +f
  case $kind in
    firmware) firmware=$1 ;;
    grub) grub_old=1 ;;
    drive)
      drive_kernel[$1]=$2
      [[ $2 == absent || -z ${disk_id[$2]:-} ]] || fail "the host file names one drive twice: ${disk_id[$2]} and $1 are both $2"
      [[ $2 == absent ]] || disk_id[$2]=$1
      ;;
    boot440)
      boot_marker[$1]=$2
      boot_sector[$1]=${3:-}
      ;;
    biosboot)
      bios_part[$1]=$2
      bios_start[$1]=${3:-}
      bios_nz[$1]=${4:-0}
      ;;
    coreimage)
      core_sectors[$1]=${2:-}
      core_sum[$1]=${3:-}
      core_bytes[$1]=${4:-}
      ;;
    mount) mount_dev[$1]=$2 ;;
    pv) pv_devs[$1]+=" $2" ;;
    slave) slaves[$1]+=" $2" ;;
    part)
      part_disk[$1]=$2
      part_id[$1]=${3:-}
      [[ -z ${3:-} ]] || partition_ids+="$3 "
      ;;
    md)
      dev=$1
      shift
      for field in "$@"; do
        value=${field#*=}
        case ${field%%=*} in
          level) md_level[$dev]=$value ;;
          disks) md_disks[$dev]=$value ;;
          degraded) md_degraded[$dev]=$value ;;
          state) md_state[$dev]=$value ;;
          action) md_action[$dev]=$value ;;
          uuid) md_uuid[$dev]=$value ;;
        esac
      done
      ;;
    member)
      members[$1]+=" $2"
      member_state[$1,$2]=$3
      member_unreadable[$1,$2]=${4:-0}
      ;;
    conf) conf+=("$rest") ;;
    monitor) monitor=${1:-} ;;
  esac
done <<<"$answer"

# The drives to prove: all of them, or all but the degraded one.
want=()
for id in "${drives[@]}"; do
  [[ $id == "$degraded" ]] || want+=("$id")
done
for id in "${want[@]}"; do
  [[ -n ${drive_kernel[$id]:-} && ${drive_kernel[$id]} != absent ]] || fail "the drive $id is not on the host"
done
[[ $firmware == bios || $firmware == uefi ]] || fail "cannot read whether $host boots with BIOS or UEFI"

((${#md_level[@]} > 0)) || fail "$host has no array, and its host file puts the system on $on"

# The arrays on the system drives: those with a member on one of them. Sorted, so
# the first fault named is the same on every run.
mapfile -t all_md < <(printf '%s\n' "${!md_level[@]}" | sort)
mirrors=()
declare -A is_mirror
for a in "${all_md[@]}"; do
  for m in ${members[$a]:-} ${slaves[$a]:-}; do
    id=${disk_id[${part_disk[$m]:-$m}]:-}
    [[ $stays != fill || $id == "${want[0]}" ]] || continue
    if [[ -n $id ]]; then
      mirrors+=("$a")
      is_mirror[$a]=1
      break
    fi
  done
done
((${#mirrors[@]} > 0)) || fail "no array holds a partition of a system drive"

missing=$((${#drives[@]} - ${#want[@]}))
warnings=()
for a in "${mirrors[@]}"; do
  [[ ${md_level[$a]} == raid1 ]] || fail "array $a is ${md_level[$a]}, not raid1"
  [[ ${md_disks[$a]} == "${#drives[@]}" ]] \
    || fail "array $a has ${md_disks[$a]} member slots, and the system array has ${#drives[@]} drives"
  case ${md_state[$a]} in
    clean | active | active-idle | write-pending | read-auto) ;;
    *) fail "array $a is ${md_state[$a]}, not running" ;;
  esac
  case ${md_action[$a]} in
    recover) [[ -n $stays ]] || fail "array $a is busy with recover: wait for it to end" ;;
    resync | reshape) fail "array $a is busy with ${md_action[$a]}: wait for it to end" ;;
    idle | check | repair | frozen) ;;
    *) fail "cannot read what array $a is doing: ${md_action[$a]}" ;;
  esac
  declare -A on_drive=()
  for m in ${members[$a]:-}; do
    d=${part_disk[$m]:-$m}
    id=${disk_id[$d]:-}
    [[ -z $stays || $id == "${want[0]}" ]] || continue
    [[ -n $id ]] || fail "the member $m of $a is not on a system drive"
    [[ $id != "$degraded" ]] || fail "array $a still has the member $m on $id"
    [[ -z ${on_drive[$id]:-} ]] || fail "array $a has two members on $id"
    on_drive[$id]=$m
    state=${member_state[$a,$m]}
    [[ ,$state, == *,in_sync,* && ,$state, != *,faulty,* ]] \
      || fail "member $m of $a on $id is $state, not in_sync"
    [[ ${member_unreadable[$a,$m]} == 0 ]] \
      || warnings+=("WARNING: the array $a lists places it can't read in $m on $id: ${member_unreadable[$a,$m]}")
  done
  for id in "${want[@]}"; do
    [[ -n ${on_drive[$id]:-} ]] || fail "array $a has no member on $id"
  done
  [[ -n $stays || ${md_degraded[$a]} == "$missing" ]] \
    || fail "array $a is missing ${md_degraded[$a]} members, expected $missing"
done

# sits_on <label> <device>: the device sits on a mirror of the system drives, all the way down.
reached=()
bare=
walk() {
  if [[ -n ${md_level[$1]:-} ]]; then
    reached+=("$1")
  elif [[ -n ${slaves[$1]:-} ]]; then
    local s
    for s in ${slaves[$1]}; do walk "$s"; done
  else
    bare=${bare:-$1}
  fi
}
sits_on() {
  reached=()
  bare=
  walk "$2"
  [[ -z $bare ]] || fail "$1 does not sit on a mirror: it sits on $bare"
  local a
  for a in "${reached[@]}"; do
    [[ -n ${is_mirror[$a]:-} ]] || fail "$1 sits on $a, which is not an array of the system drives"
  done
}
for target in / /boot; do
  [[ ${mount_dev[$target]:-none} != none ]] || fail "nothing is mounted at $target"
  sits_on "$target" "${mount_dev[$target]}"
done
[[ ${mount_dev["/boot/efi"]:-none} == none ]] || sits_on /boot/efi "${mount_dev["/boot/efi"]}"
for vg in "${vgs[@]}"; do
  [[ -n ${pv_devs[$vg]:-} ]] || fail "the volume group $vg has no physical volume"
  for pv in ${pv_devs[$vg]}; do sits_on "the volume group $vg" "$pv"; done
done

# prove_bios_boot: the boot loader, on each drive on its own: GRUB's boot code in
# the first 440 bytes, which names the sector of its core image; the BIOS boot partition,
# which must start at that sector and hold the core image's first sector. The
# drives' boot codes are not compared: sgdisk copies one with the partition
# table. Their core images are: only grub2-install writes one. A core image's
# first sector holds the count of the sectors after it, and those are what
# is compared, since the first also names where they are on its own drive.
prove_bios_boot() {
  local id first=
  for id in "${want[@]}"; do
    # Counts the host sent: checked as digits first, since bash evaluates a
    # value compared with -gt as arithmetic, and so would run what it names.
    [[ ${boot_marker[$id]:-0} =~ ^[0-9]+$ ]] || fail "cannot read the boot code of $id: ${boot_marker[$id]} is not a number"
    [[ ${bios_nz[$id]:-0} =~ ^[0-9]+$ ]] || fail "cannot read the BIOS boot partition of $id: ${bios_nz[$id]} is not a number"
    [[ ${boot_marker[$id]:-0} -gt 0 ]] || fail "no BIOS boot loader in the first 440 bytes of $id"
    [[ -n ${bios_part[$id]:-} && ${bios_part[$id]} != none ]] || fail "the drive $id has no BIOS boot partition"
    [[ ${boot_sector[$id]:-} == "${bios_start[$id]}" ]] \
      || fail "the boot code of $id looks for its core image at sector ${boot_sector[$id]:-?}, and its BIOS boot partition ${bios_part[$id]} starts at sector ${bios_start[$id]:-?}"
    [[ ${core_sectors[$id]:-} =~ ^[0-9]+$ && ${core_sum[$id]:-} =~ ^[0-9a-f]{64}$ ]] || fail "cannot read the core image of $id"
    [[ ${bios_nz[$id]} -gt 0 && ${core_sectors[$id]} =~ [1-9] ]] || fail "the BIOS boot partition of $id holds no GRUB core image"
    [[ ${core_bytes[$id]:-} == "$((10#${core_sectors[$id]} * 512))" ]] \
      || fail "the core image of $id can't be read whole: ${core_bytes[$id]:-no} bytes of $((10#${core_sectors[$id]} * 512))"
    first=${first:-$id}
    [[ ${core_sum[$id]} == "${core_sum[$first]}" ]] || fail "the core image of $id differs from the one on $first"
  done
}

# prove_loader <drive id> <partition id>: the drive's entries agree on one loader of the installed system, and it is there.
# With no drive taken out, entries that name none may start the file that UEFI falls back to.
prove_loader() {
  local entry path loader=
  for entry in ${boot_order//,/ }; do
    [[ ${entry_part[$entry]:-} == "$2" && -n ${entry_active[$entry]} ]] || continue
    [[ ${entry_loader[$entry]} =~ (\\efi\\[^\)]*\.efi) ]] || continue
    path=${BASH_REMATCH[1]}
    [[ $path != *\\efi\\boot\\* ]] || continue
    [[ -z $loader || $loader == "$path" ]] || fail "the boot entries of $1 name two loaders: $loader and $path"
    loader=$path
  done
  [[ -n $loader || -n $degraded ]] || loader='\efi\boot\bootx64.efi'
  [[ -n $loader ]] || fail "no boot entry of $1 names a loader of the installed system"
  [[ -n ${loader_file[$loader]:-} ]] || fail "the boot entry of $1 names $loader, which is not on the EFI partition"
}

# prove_uefi_boot: the firmware's entry for each drive's own EFI partition, its
# member of the array under /boot/efi, by the partition's id. No entry of the
# installed system, which loads from \EFI\almalinux, may name a partition that is
# gone, unless a drive was taken out, whose entry may be left. The generic
# \EFI\BOOT is no sign of this system: the firmware writes such entries itself.
prove_uefi_boot() {
  local id member efi_array efi_part efi_id entry in_order installed=$'\\efi\\almalinux\\'
  local -A drive_of=()
  [[ ${mount_dev["/boot/efi"]:-none} != none ]] || fail "nothing is mounted at /boot/efi"
  sits_on /boot/efi "${mount_dev["/boot/efi"]}"
  efi_array=${reached[0]}
  [[ $boot_order =~ ^[0-9A-Fa-f]{4}(,[0-9A-Fa-f]{4})*$ ]] || fail "cannot read the firmware's boot order on $host"
  for id in "${want[@]}"; do
    efi_part=
    for member in ${members[$efi_array]}; do
      [[ ${part_disk[$member]:-} != "${drive_kernel[$id]}" ]] || efi_part=$member
    done
    efi_id=${part_id[${efi_part:-none}]:-}
    [[ -n $efi_id ]] || fail "cannot read the id of the EFI partition of $id"
    [[ -z ${drive_of[$efi_id]:-} ]] || fail "the EFI partitions of ${drive_of[$efi_id]} and $id have the same id: $efi_id"
    drive_of[$efi_id]=$id
    in_order=
    for entry in ${boot_order//,/ }; do
      [[ ${entry_part[$entry]:-} != "$efi_id" || -z ${entry_active[$entry]} ]] || in_order=$entry
    done
    [[ -n $in_order ]] || fail "no active entry in the firmware's boot order names the EFI partition $efi_part of $id"
    [[ -z $degraded ]] && ! both_loaders || prove_loader "$id" "$efi_id"
  done
  [[ -z $degraded ]] || return 0
  for entry in "${boot_entries[@]}"; do
    [[ ${entry_loader[$entry]} != *"$installed"* || $partition_ids == *" ${entry_part[$entry]} "* ]] \
      || fail "the boot entry $entry names a partition that is gone: ${entry_part[$entry]}"
  done
}

# both_loaders: our install gave the host the boot loaders of BIOS and UEFI. A start that can't be read counts as its layout, whose proof then fails.
both_loaders() {
  local id
  for id in "${want[@]}"; do
    [[ ${bios_part[$id]:-none} != none ]] || continue
    [[ ${bios_start[$id]:-} =~ ^[0-9]+$ ]] && ((10#${bios_start[$id]} >= 2048)) || return 0
  done
  return 1
}

[[ -z $stays ]] || fail_code=2
"prove_${firmware}_boot"
if both_loaders; then
  if [[ $firmware == uefi ]]; then
    prove_bios_boot
  else
    [[ ${mount_dev["/boot/efi"]:-none} != none ]] || fail "nothing is mounted at /boot/efi"
    [[ -n ${loader_file['\efi\boot\bootx64.efi']:-} ]] || fail "the EFI partition of ${want[*]} has no EFI/BOOT/BOOTX64.EFI, which UEFI starts"
  fi
  [[ -z $grub_old ]] || warnings+=("WARNING: the BIOS boot loader of ${want[*]} is older than the installed package grub2-pc-modules")
fi
fail_code=1

((${#conf[@]} > 0)) || fail "/etc/mdadm.conf names no array"
named=" "
for line in "${conf[@]}"; do
  set -f
  for word in $line; do
    [[ $word != UUID=* ]] || named+="$(tr 'A-F' 'a-f' <<<"${word#UUID=}") "
  done
  set +f
done
for a in "${mirrors[@]}"; do
  uuid=${md_uuid[$a]}
  [[ $uuid != '?' ]] || fail "cannot read the UUID of the array $a"
  [[ $named == *" $(tr 'A-F' 'a-f' <<<"$uuid") "* ]] || fail "/etc/mdadm.conf does not name the array $a (UUID $uuid)"
done
[[ $monitor == active ]] || fail "mdmonitor is ${monitor:-unknown}, not active"

((${#warnings[@]} == 0)) || printf '%s\n' "${warnings[@]}"
echo PASS
