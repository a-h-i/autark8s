#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Brings the BIOS boot loader of each system drive to the installed GRUB package, and writes only where something differs.
# The system drives are the ones under /boot. A host whose drives have no BIOS boot partition before the first megabyte,
# where autark8s's install puts it, is left alone. Exits 1 and names each drive that could not be written.
set -uo pipefail

# i386-pc is GRUB's name for BIOS.
package=/usr/lib/grub/i386-pc
installed=/boot/grub2/i386-pc
# The core image is made of these, and grub2-install leaves them out of /boot.
sources=(kernel.img diskboot.img lzma_decompress.img)

# system_drives: prints "<drive> <its BIOS boot partition> <the sector it starts at>" for each drive under /boot that has one.
system_drives() {
  local drive
  while read -r drive; do
    lsblk -nrpo NAME,PARTTYPE,START "$drive" | awk -v drive="$drive" \
      'tolower($2) == "21686148-6449-6e6f-744e-656564454649" && $3 < 2048 { print drive, $1, $3 }'
  done < <(lsblk -snrpo NAME,TYPE "$(findmnt -no SOURCE /boot)" | awk '$2 == "disk" { print $1 }' | sort -u)
}

# files_current: GRUB's files under /boot are the package's.
files_current() {
  local file name
  for file in "$package"/*.mod "$installed"/* "${sources[@]}"; do
    name=${file##*/}
    # core.img, and what else grub2-install makes, is not in the package.
    [[ ! -e $package/$name ]] || cmp -s "$package/$name" "$installed/$name" || return 1
  done
}

# drive_current <drive> <partition> <sector>: its boot code starts the partition, which holds the core image that is under /boot.
drive_current() {
  local core=$installed/core.img size
  size=$(stat -c %s "$core" 2>/dev/null) || return 1
  [[ $(head -c 440 "$1" | grep -ac GRUB) -gt 0 && $(od -An -tu8 -j92 -N8 "$1" | tr -d ' ') == "$3" ]] || return 1
  # Bytes 500 to 511 say where the image is on this drive, and 528 to 531 how long its redundancy is.
  cmp -s -n 500 "$core" "$2" && cmp -s -i 512 -n 16 "$core" "$2" && cmp -s -i 532 -n "$((size - 532))" "$core" "$2"
}

# drive_id <drive>: the name it has in a host file, or else the kernel's.
drive_id() {
  local link
  for link in /dev/disk/by-id/*; do
    [[ $(readlink -f "$link") == "$1" && ${link##*/} != @(wwn-|nvme-eui.|nvme-nvme.)* ]] || continue
    echo "${link##*/}"
    return
  done
  echo "$1"
}

old=no
files_current || old=yes
wrote=no failed=()
while read -r drive partition sector; do
  [[ $old == yes ]] || ! drive_current "$drive" "$partition" "$sector" || continue
  if grub2-install --target=i386-pc "$drive" </dev/null && sync "$drive" && drive_current "$drive" "$partition" "$sector"; then
    wrote=yes
    echo "wrote the BIOS boot loader on $(drive_id "$drive")"
  else
    failed+=("$(drive_id "$drive")")
  fi
done < <(system_drives)

if [[ $wrote == yes ]]; then
  (cd "$package" && cp "${sources[@]}" "$installed/" && sync -f "$installed") || failed+=("/boot")
fi
if [[ ${#failed[@]} -gt 0 ]]; then
  echo "could not write the BIOS boot loader on ${failed[*]}: with BIOS the server may not start from there" >&2
  exit 1
fi
