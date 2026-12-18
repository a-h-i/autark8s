# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The image the servers of a live proof boot, and the drives this workstation's QEMU can give them, which it says when
# that is not NVMe. Sourced by a run script that defines `say` and sets `module`, the dev platform's folder, and
# `cache`, the folder the image is kept in.
#   qemu                the QEMU the engine runs
#   fast_drive          nvme, or ssd where that QEMU has no NVMe drive
#   server_description  the description of a small server on such a drive
# shellcheck shell=bash
# shellcheck disable=SC2034,SC2154 # read, and set, by the scripts that source this file

qemu=$(command -v qemu-system-x86_64) || qemu=/usr/libexec/qemu-kvm
fast_drive=nvme server_description=$module/tests/lib/server.json
if [[ $("$qemu" -device help 2>/dev/null) != *'name "nvme",'* ]]; then
  fast_drive=ssd server_description=$module/tests/lib/server-ssd.json
  say "$qemu has no NVMe drives: this run's servers have an SSD in their place"
fi

debian=https://cloud.debian.org/images/cloud/trixie/latest

# fetch_debian: prints the path of Debian 13's generic cloud image in the cache, fetched when missing or changed,
# and checked against Debian's published SHA-512 sums.
fetch_debian() {
  local name=debian-13-genericcloud-amd64.qcow2 sum
  mkdir -p "$cache" || return 1
  curl --silent --show-error --fail --location --proto '=https' --proto-redir '=https' \
    -o "$cache/SHA512SUMS" "$debian/SHA512SUMS" >&2 || return 1
  sum=$(awk -v name="$name" '$2 == name { print $1 }' "$cache/SHA512SUMS")
  [[ -n $sum ]] || {
    say "$debian/SHA512SUMS has no $name" >&2
    return 1
  }
  if ! echo "$sum  $cache/$name" | sha512sum --check --status 2>/dev/null; then
    say "fetching $debian/$name" >&2
    curl --silent --show-error --fail --location --proto '=https' --proto-redir '=https' \
      -o "$cache/$name.part" "$debian/$name" >&2 || return 1
    echo "$sum  $cache/$name.part" | sha512sum --check --quiet >&2 || return 1
    mv "$cache/$name.part" "$cache/$name" || return 1
  fi
  echo "$cache/$name"
}
