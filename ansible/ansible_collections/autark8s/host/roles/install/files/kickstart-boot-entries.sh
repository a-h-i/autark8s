# shellcheck shell=bash disable=SC2154 # a kickstart fragment: its variables are set where the template includes it
# The kickstart's %post on UEFI: removes boot entries whose partition is gone, and gives the new system's entries the erased system's place in the boot order.
before=$(efibootmgr)
on_partitions=$(efibootmgr | sed -n 's/^Boot\([0-9A-F]\{4\}\)[* ] .*HD([0-9]*,GPT,\([0-9a-f-]*\),.*/\1 \2/p')
system_partitions=$(for id in "${system_drives[@]}"; do lsblk -nro PARTUUID "/dev/disk/by-id/$id"; done)
# The new system's entries are the ones on a system drive's partition: one on a single drive, one for each member of a mirror.
new=()
for number in $(efibootmgr | sed -n 's/^BootOrder: //p' | tr ',' ' '); do
  partition=$(awk -v n="$number" '$1 == n { print $2 }' <<<"$on_partitions")
  [[ -z $partition ]] || ! grep -qxiF "$partition" <<<"$system_partitions" || new+=("$number")
done
[[ ${#new[@]} -gt 0 ]] || {
  echo "install: the installer wrote no boot entry" >&2; exit 1
}
while read -r number partition; do
  [[ -z $number || -e $partitions/$partition ]] || efibootmgr -q -b "$number" -B
done <<<"$on_partitions"
present=$(efibootmgr | sed -n 's/^Boot\([0-9A-F]\{4\}\)[* ] .*/\1/p')
network=$(efibootmgr | sed -n 's/^Boot\([0-9A-F]\{4\}\)[* ] .*MAC(.*/\1/p')
# The new system takes the place of the first entry that was not a network entry, whether that entry is still there or not.
order=
placed=no
for number in ${earlier_order//,/ }; do
  if [[ $placed == no ]] && ! grep -qx "$number" <<<"$network"; then
    order+=$(printf ',%s' "${new[@]}")
    placed=yes
  fi
  [[ " ${new[*]} " == *" $number "* ]] || ! grep -qx "$number" <<<"$present" || order+=",$number"
done
[[ $placed == yes ]] || order+=$(printf ',%s' "${new[@]}")
# An entry the earlier order did not hold, or all of them when that order could not be read, follows in the installer's order.
for number in $(sed -n 's/^BootOrder: //p' <<<"$before" | tr ',' ' '); do
  [[ $order, == *",$number,"* ]] || ! grep -qx "$number" <<<"$present" || order+=",$number"
done
efibootmgr -q -o "${order#,}"
