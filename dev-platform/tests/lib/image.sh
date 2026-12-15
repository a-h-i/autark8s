# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The image the servers of a live proof boot. Sourced by a run script that defines `say` and sets `cache`, the folder
# the image is kept in.
# shellcheck shell=bash

debian=https://cloud.debian.org/images/cloud/trixie/latest

# fetch_debian: prints the path of Debian 13's generic cloud image in the cache, fetched when missing or changed,
# and checked against Debian's published SHA-512 sums.
fetch_debian() {
  local name=debian-13-genericcloud-amd64.qcow2 sum
  # shellcheck disable=SC2154 # set by the script that sources this file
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
