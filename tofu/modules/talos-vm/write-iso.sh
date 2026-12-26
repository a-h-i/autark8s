#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Usage: write-iso.sh, with every value in the environment:
#   TALOS_CONFIG   the machine config
#   BUILD_DIR      a folder on tmpfs; the ISO is built in a folder of this run's own below it, removed at the end
#   VM             the VM that has the ISO
#   POOL, VOLUME   the libvirt volume that is written
#   MAX_BYTES      the size of an empty volume; a larger ISO is refused
#   SSH_*          how to reach the host, as on-host.sh says
#
# Builds the VM's config ISO and writes it into its volume, on the host and with the functions of host-write-iso.sh.
# An exported SHELLOPTS can turn tracing on, which would print the config.
set +x
set -euo pipefail
here=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
# shellcheck source=tofu/modules/talos-vm/on-host.sh
. "$here/on-host.sh"

# hash_stdin: prints the sha256 of standard input.
hash_stdin() {
  if command -v sha256sum >/dev/null; then sha256sum; else shasum -a 256; fi | cut -d' ' -f1
}

umask 077
mkdir -p -- "$BUILD_DIR"
dir=$(mktemp -d "$BUILD_DIR/$VM.XXXXXX")
trap 'rm -rf -- "$dir"' EXIT
"$here/build-iso.sh" "$dir" "$MAX_BYTES"
unset TALOS_CONFIG

iso=$dir/config.iso
size=$(($(wc -c <"$iso")))
sha256=$(hash_stdin <"$iso")
status=0
on_host "$(<"$here/host-write-iso.sh")"$'\nwrite_iso "$@"' write-iso "$VM" "$POOL" "$VOLUME" "$size" "$sha256" <"$iso" || status=$?
# 255 is ssh's own; for any other the host has said what failed.
[[ -z $SSH_HOST || $status -ne 255 ]] || echo "ssh to $SSH_HOST failed, so $VM's config ISO may not be written: run the sync again." >&2
exit "$status"
