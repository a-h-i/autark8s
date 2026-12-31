# shellcheck shell=bash disable=SC2154 # a kickstart fragment: its variables are set where the template includes it
# The kickstart's %pre: every drive erased, the system drives partitioned, a mirror's arrays made, Anaconda's storage commands written.
fail() {
  echo "install: $*" >&2
  exit 1
}

# whole_disk <id>: prints the device a drive's by-id name is now, which must be a whole disk.
whole_disk() {
  local dev
  dev=$(readlink -e "/dev/disk/by-id/$1") || fail "the drive $1 isn't on the server"
  [[ $(lsblk -dno TYPE "$dev") == disk ]] || fail "the drive $1 is $dev, not a whole disk"
  echo "$dev"
}

# erase <device>: removes every signature on a drive's partitions and on the drive.
erase() {
  lsblk -nlpo NAME "$1" | tail -n +2 | xargs -r wipefs -a
  wipefs -a "$1"
}

# partition <device> <n>: the kernel's name for a drive's partition n, with a p before n when the drive's name ends in a digit.
partition() {
  local dev=$1
  [[ $dev != *[0-9] ]] || dev+=p
  echo "$dev$2"
}

# array <name> <metadata> <bitmap> <member...>: a RAID 1 array of those partitions, with nothing of an earlier install inside it.
array() {
  local name=$1 metadata=$2 bitmap=$3
  shift 3
  mdadm --create "/dev/md/$name" --run --homehost="$host_name" --level=1 --raid-devices=$# --metadata="$metadata" --bitmap="$bitmap" "$@"
  wipefs -a "/dev/md/$name"
  # Anaconda reads the array signature of each member from udev's record, which can be older than what mdadm wrote.
  udevadm trigger --settle --action=change "$@"
}

case $firmware in
  uefi) efi_fs="--fstype=efi" ;;
  # Anaconda takes an EFI partition by its own type only when it was started with UEFI.
  bios) efi_fs="--fstype=vfat --fsoptions=umask=0077,shortname=winnt" ;;
  *) fail "the firmware is $firmware, neither uefi nor bios" ;;
esac

ids=("${system_drives[@]}" "${other_drives[@]}")
devs=()
for id in "${ids[@]}"; do
  dev=$(whole_disk "$id")
  for n in "${!devs[@]}"; do
    [[ ${devs[n]} != "$dev" ]] || fail "the drives ${ids[n]} and $id are both $dev"
  done
  devs+=("$dev")
done
systems=("${devs[@]:0:${#system_drives[@]}}")
others=("${devs[@]:${#system_drives[@]}}")

# Volume groups and arrays the installer assembled from an earlier install hold their drives.
vgchange -an || true
mdadm --stop --scan
udevadm settle

for dev in "${others[@]}" "${systems[@]}"; do
  erase "$dev"
done

# A mirror's /boot and root partitions are members of an array.
member=0FC63DAF-8483-4772-8E79-3D69D8477DE4
[[ ${#systems[@]} -eq 1 ]] || member=A19D880F-05FC-4D3B-A006-743F0F84911E
esps=() boots=() roots=() bios_boots=()
for dev in "${systems[@]}"; do
  sfdisk --wipe always --wipe-partitions always "$dev" <<TABLE
label: gpt
first-lba: 34
1 : start=2048, size=256MiB, type=C12A7328-F81F-11D2-BA4B-00A0C93EC93B
2 : size=${boot_mib}MiB, type=$member
3 : size=${root_mib}MiB, type=$member
4 : start=34, size=2014, type=21686148-6449-6E6F-744E-656564454649
TABLE
  udevadm settle
  parts=("$(partition "$dev" 1)" "$(partition "$dev" 2)" "$(partition "$dev" 3)" "$(partition "$dev" 4)")
  # lsblk lists partitions by device number, which need not follow the partition number.
  listed=$(lsblk -nlpo NAME,TYPE "$dev" | awk '$2 == "part" { print $1 }' | sort | xargs)
  [[ $listed == "${parts[*]}" ]] || fail "$dev has the partitions ${listed:-(none)} after partitioning, not ${parts[*]}"
  esps+=("${parts[0]}") boots+=("${parts[1]}") roots+=("${parts[2]}") bios_boots+=("${parts[3]}")
done

names=("${systems[@]##*/}")
commands=("ignoredisk --only-use=$(IFS=, && echo "${names[*]}")")
if [[ $firmware == bios ]]; then
  for part in "${bios_boots[@]}"; do
    commands+=("part biosboot --fstype=biosboot --onpart=${part##*/}")
  done
fi
if [[ ${#systems[@]} -eq 1 ]]; then
  commands+=("part /boot/efi $efi_fs --onpart=${esps[0]##*/}")
  commands+=("part /boot --fstype=ext4 --onpart=${boots[0]##*/}" "part pv.system --onpart=${roots[0]##*/} $luks_options")
else
  # Metadata 1.0 sits at a member's end, so the firmware reads each member as a plain EFI partition.
  array esp 1.0 none "${esps[@]}"
  commands+=("raid /boot/efi --device=esp --useexisting $efi_fs")
  array boot 1.2 none "${boots[@]}"
  # After an unclean shutdown md copies what the bitmap marks, and without one the whole array.
  array root 1.2 internal "${roots[@]}"
  udevadm settle
  commands+=("raid /boot --device=boot --useexisting --fstype=ext4" "raid pv.system --device=root --useexisting $luks_options")
fi
printf '%s\n' "${commands[@]}" >"$storage_ks"
