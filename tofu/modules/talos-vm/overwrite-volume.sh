#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Usage: overwrite-volume.sh keep-host|overwrite, with every value in the environment.
#
# keep-host   keeps how to reach the VM's host in a file per volume, since a volume's own destroy step can't be told it:
#   VM          the VM that has the volumes
#   HOSTS_DIR   the folder of these files
#   VOLUMES     their names, with spaces between; none when the state is of a release that did not record them, or the libvirt_uri has a form that iso.tf does not take
#   SSH_*       how to reach the host, as on-host.sh says
#
# overwrite   overwrites a volume that is about to be deleted, on the host and with the functions of host-overwrite-volume.sh:
#   HOST_FILE      the volume's file
#   KEY            libvirt's key of the volume
#   POOL, VOLUME   its pool and name
#   FORMAT         its format; only a raw one is overwritten, as the blocks of a qcow2 file go back to the host's file system
set -euo pipefail
here=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
# shellcheck source=tofu/modules/talos-vm/on-host.sh
. "$here/on-host.sh"

keep_host() {
  local name names
  read -ra names <<<"$VOLUMES"
  umask 077
  mkdir -p -- "$HOSTS_DIR"
  for name in "${names[@]}"; do
    printf '%s\n' "$VM" "$SSH_HOST" "$SSH_USER" "$SSH_PORT" "$SSH_KEY_FILE" "$SSH_KNOWN_HOSTS" >"$HOSTS_DIR/$name"
  done
}

overwrite() {
  [[ $FORMAT == raw ]] || return 0
  local host=() status=0
  [[ ! -f $HOST_FILE ]] || mapfile -t host <"$HOST_FILE"
  if [[ ${#host[@]} -ne 6 ]]; then
    echo "The volume $VOLUME was not deleted: how to reach its host is not known here, so it can't be overwritten first." \
      "First, on its host, its VM must be gone, or \`virsh domstate <vm>\` must say \`shut off\`: \`virsh shutdown <vm>\` shuts it down." \
      "Then, as root: \`virsh vol-wipe --pool $POOL $VOLUME && virsh vol-delete --pool $POOL $VOLUME\`. If either fails, run both again." \
      "Then run the apply again." >&2
    return 1
  fi
  SSH_HOST=${host[1]} SSH_USER=${host[2]} SSH_PORT=${host[3]} SSH_KEY_FILE=${host[4]} SSH_KNOWN_HOSTS=${host[5]}
  on_host "$(<"$here/host-overwrite-volume.sh")"$'\noverwrite_volume "$@"' overwrite-volume \
    "${host[0]}" "$KEY" "$VOLUME" </dev/null || status=$?
  # 255 is ssh's own; for any other the host has said what failed.
  [[ -z $SSH_HOST || $status -ne 255 ]] || echo "ssh to $SSH_HOST failed, so the volume $VOLUME was not deleted: run the apply again." >&2
  return "$status"
}

case ${1:-} in
  keep-host) keep_host ;;
  overwrite) overwrite ;;
  *)
    echo "usage: overwrite-volume.sh keep-host|overwrite" >&2
    exit 2
    ;;
esac
