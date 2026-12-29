# shellcheck shell=bash disable=SC2154 # a kickstart fragment: its variables are set where the template includes it
# The kickstart's %post on a mirror: adds back each member an array lacks, and fails when an array stays without one.
# The installer starts arrays with `mdadm --assemble --run`, which goes on without a member it can't open.
fail() {
  echo "install: $*" >&2
  exit 1
}

# The number is the partition's on every system drive, as kickstart-pre.sh makes them.
names=([1]=/boot/efi [2]=/boot [3]="the root")

devs=()
for id in "${system_drives[@]}"; do
  dev=$(readlink -e "/dev/disk/by-id/$id") || fail "the drive $id isn't on the server any more"
  devs+=("${dev##*/}")
done

for number in "${array_numbers[@]}"; do
  name=${names[number]}
  parts=() array=
  for dev in "${devs[@]}"; do
    [[ $dev != *[0-9] ]] || dev+=p
    part=$dev$number
    parts+=("$part")
    for holder in "$blocks"/md*/slaves/"$part"; do
      [[ ! -e $holder ]] || array=${holder%/slaves/*}
    done
  done
  [[ -n $array ]] || fail "no array holds $name's partitions, ${parts[*]}"

  for n in "${!parts[@]}"; do
    part=${parts[n]}
    member="/dev/$part, on the drive ${system_drives[n]},"
    if [[ -e $array/md/dev-$part/state ]]; then
      [[ $(<"$array/md/dev-$part/state") != *faulty* ]] || fail "the array of $name dropped $member after an error. Check that drive, then install again"
      continue
    fi
    mdadm "/dev/${array##*/}" --add "/dev/$part" \
      || fail "the array of $name lacks $member and it can't be added back. The mirror would keep one copy. Check that drive, then install again"
    if [[ $number != 3 ]]; then
      # GRUB and UEFI firmware read a member that isn't copied yet as if it were, and md copies one array of a drive at a time.
      echo 1 >"$array/md/sync_force_parallel"
      mdadm --wait "/dev/${array##*/}" || true
      [[ $(<"$array/md/degraded") == 0 ]] || fail "the array of $name is not whole after $member was added back: the copy to it failed. Check both system drives, then install again"
    fi
    echo "install: the array of $name had lost ${member%,}: added back"
  done
done
