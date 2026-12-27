# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The part of overwrite-volume.sh that runs on the VM's host, after the functions of host-write-iso.sh: functions only.

# overwrite_volume <vm> <key> <volume>: writes zeros over the whole volume with that key, unless its VM may still use it.
overwrite_volume() {
  local vm=$1 key=$2 volume=$3 state
  state=$(vm_state "$vm")
  [[ $state == absent || $state == 'shut off' ]] || fail "The volume $volume was not deleted: $vm may still use it (its state: ${state:-not known})." \
    "On $HOSTNAME: run \`virsh shutdown $vm\`, wait until \`virsh domstate $vm\` says \`shut off\`, then run the sync again: it deletes the volume and starts the VM if it stays."
  libvirt vol-wipe --vol "$key" >/dev/null \
    || fail "The volume $volume on $HOSTNAME was not overwritten whole, so it was not deleted: run the sync again." \
      "If libvirt says above that it is still in use, an earlier overwrite is still running: wait until it has ended."
}
