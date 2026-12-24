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
#   SSH_HOST       the host libvirt runs on; empty for this machine
#   SSH_USER, SSH_PORT, SSH_KEY_FILE, SSH_KNOWN_HOSTS   how to connect to it; an empty one is left to ssh, which reads no ssh_config
#
# Builds the VM's config ISO and writes it into its volume, on the host and with the functions of host-write-iso.sh.
# An exported SHELLOPTS can turn tracing on, which would print the config.
set +x
if [ "${BASH_VERSINFO[0]}" -lt 5 ]; then
  echo "write-iso.sh needs bash 5 or later, and this is bash $BASH_VERSION: install bash 5: brew install bash, and put it first on PATH" >&2
  exit 1
fi
set -euo pipefail
here=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)

# hash_stdin: prints the sha256 of standard input.
hash_stdin() {
  if command -v sha256sum >/dev/null; then sha256sum; else shasum -a 256; fi | cut -d' ' -f1
}

# quote <word>: the word quoted for any POSIX shell.
quote() {
  printf "'%s'" "${1//\'/\'\\\'\'}"
}

# in_home <path>: the path with a leading ~/ made $HOME/, as the libvirt provider has it. ssh takes ~ from the password file.
in_home() {
  # shellcheck disable=SC2088 # a ~ from the URI, as text
  if [[ $1 == '~/'* ]]; then printf '%s\n' "$HOME/${1:2}"; else printf '%s\n' "$1"; fi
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
# --norc: bash reads its rc files when sshd starts it.
on_host=(bash --norc -euo pipefail -c "$(<"$here/host-write-iso.sh")"$'\nwrite_iso "$@"' write-iso "$VM" "$POOL" "$VOLUME" "$size" "$sha256")

if [[ -z $SSH_HOST ]]; then
  "${on_host[@]}" <"$iso"
  exit
fi

# -F: the libvirt provider reads no ssh_config, and one could send ssh to another host or into the background.
options=(-o ControlMaster=no -o ControlPath=none -F /dev/null -T -o BatchMode=yes -o StrictHostKeyChecking=yes -o ConnectTimeout=30 -o ServerAliveInterval=15)
[[ -z $SSH_USER ]] || options+=(-l "$SSH_USER")
[[ -z $SSH_PORT ]] || options+=(-p "$SSH_PORT")
[[ -z $SSH_KEY_FILE ]] || options+=(-o IdentitiesOnly=yes -o "IdentityFile=$(in_home "$SSH_KEY_FILE")")
[[ -z $SSH_KNOWN_HOSTS ]] || options+=(-o "UserKnownHostsFile=$(in_home "$SSH_KNOWN_HOSTS")")
command=
for word in "${on_host[@]}"; do command+="$(quote "$word") "; done
status=0
ssh "${options[@]}" -- "$SSH_HOST" "$command" <"$iso" || status=$?
# 255 is ssh's own; for any other the host has said what failed.
[[ $status -ne 255 ]] || echo "ssh to $SSH_HOST failed, so $VM's config ISO may not be written: run the sync again." >&2
exit "$status"
