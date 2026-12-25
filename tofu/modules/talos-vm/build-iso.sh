#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Usage: build-iso.sh <dir> <max bytes>, with the machine config in $TALOS_CONFIG.
#
# Builds <dir>/config.iso: volume label `metal-iso`, holding config.yaml. Talos
# boots with talos.config=metal-iso and reads its config from it. <dir> is on
# tmpfs; the plain config.yaml is deleted once the ISO is built. An ISO larger
# than <max bytes> is deleted too, and the build fails.
# An exported SHELLOPTS can turn tracing on, which would print the config.
set +x
if [ "${BASH_VERSINFO[0]}" -lt 5 ]; then
  echo "build-iso.sh needs bash 5 or later, and this is bash $BASH_VERSION: install bash 5: brew install bash, and put it first on PATH" >&2
  exit 1
fi
set -euo pipefail

[[ $# -eq 2 ]] || {
  echo "usage: build-iso.sh <dir> <max bytes>" >&2; exit 1
}
[[ -n ${TALOS_CONFIG:-} ]] || {
  echo "build-iso.sh: TALOS_CONFIG is empty" >&2; exit 1
}
dir=$1 max=$2

umask 077
mkdir -p -- "$dir"
root=$(mktemp -d "$dir/iso-root.XXXXXX")
trap 'rm -rf -- "$root"' EXIT

printf '%s' "$TALOS_CONFIG" >"$root/config.yaml"
xorriso -as mkisofs -V metal-iso -J -R -quiet -o "$dir/config.iso.tmp" "$root"
size=$(($(wc -c <"$dir/config.iso.tmp")))
((size <= max)) || {
  rm -f -- "$dir/config.iso.tmp"
  echo "build-iso.sh: the config ISO is $size bytes, and its volume holds $max: make the machine config smaller" >&2
  exit 1
}
mv -- "$dir/config.iso.tmp" "$dir/config.iso"
