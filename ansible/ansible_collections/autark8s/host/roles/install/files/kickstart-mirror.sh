# shellcheck shell=bash disable=SC2154 # a kickstart fragment: its variables are set where the template includes it
# The kickstart's %post on a mirror: adds back each member an array lacks, and fails when an array stays without one.
# The installer starts arrays with `mdadm --assemble --run`, which goes on without a member it can't open.
fail() {
  echo "install: $*" >&2
  exit 1
}

# The number is the partition's on every system drive, as kickstart-pre.sh makes them.
names=([1]=/boot/efi [2]=/boot [3]="the root")

# Seconds for the copy of /boot or of the EFI partition.
copy_limit=${copy_limit:-300}
no_copy="no copy to its missing member runs. Check both system drives, then install again"

# whole: every partition of parts is an up-to-date member of the array.
whole() {
  local part
  for part in "${parts[@]}"; do
    [[ $(cat "$array/md/dev-$part/state") == *in_sync* ]] || return 1
  done
  [[ $(<"$array/md/degraded") == 0 ]]
}

# recovering: whole, or every other partition of parts is a spare that the array copies to. md takes a moment to start or queue a copy.
recovering() {
  local part state try
  for try in {1..10}; do
    ! whole || return 0
    for part in "${parts[@]}"; do
      state=$(cat "$array/md/dev-$part/state")
      [[ $state == *in_sync* || $state == *spare* ]] || return 1
    done
    [[ $(<"$array/md/sync_action") != recover ]] || return 0
    sleep 1
  done
  return 1
}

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
      [[ -e $holder ]] || continue
      [[ -z $array || $array == "${holder%/slaves/*}" ]] || fail "two arrays hold $name's partitions, ${parts[*]}: /dev/${array##*/} and /dev/$(basename "${holder%/slaves/*}")"
      array=${holder%/slaves/*}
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
    echo "install: the array of $name had lost ${member%,}: added back"
  done

  recovering || fail "the array of $name is not whole, and $no_copy"
  if [[ $number != 3 ]] && ! whole; then
    # GRUB and UEFI firmware read a member that isn't copied yet as if it were, and md copies one array of a drive at a time.
    echo 1 >"$array/md/sync_force_parallel"
    deadline=$((SECONDS + copy_limit))
    until whole; do
      ((SECONDS < deadline)) || fail "the array of $name is not whole after $copy_limit seconds: $(<"$array/md/sync_completed") sectors are copied. Check both system drives, then install again"
      recovering || fail "the array of $name is not whole, and $no_copy"
      sleep 1
    done
  fi
done
