# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The part of overwrite-volume.sh that runs on the VM's host: functions only, sent as text to a bash there.

# libvirt <virsh arguments>: virsh on this host's system daemon, its words in English.
libvirt() {
  LC_ALL=C virsh --quiet --connect qemu:///system "$@" </dev/null
}

fail() {
  echo "$*" >&2
  exit 1
}

# is_listed <vm> <names, one on each line>: whether the VM is one of them.
is_listed() {
  [[ $'\n'$2$'\n' == *$'\n'"$1"$'\n'* ]]
}

# vm_state <vm>: prints libvirt's word for the VM's state, `absent` when there is no such VM, or nothing when it can't be told.
vm_state() {
  local state names
  if state=$(libvirt domstate --domain "$1" 2>/dev/null); then
    printf '%s\n' "$state"
  elif names=$(libvirt list --all --name) && ! is_listed "$1" "$names"; then
    echo absent
  fi
}

# overwrite_volume <vm> <key> <volume>: writes zeros over the whole volume with that key, unless its VM may still use it.
overwrite_volume() {
  local vm=$1 key=$2 volume=$3 state
  state=$(vm_state "$vm")
  [[ $state == absent || $state == 'shut off' ]] || fail "The volume $volume was not deleted: $vm may still use it (its state: ${state:-not known})." \
    "On $HOSTNAME: run \`virsh shutdown $vm\`, wait until \`virsh domstate $vm\` says \`shut off\`, then run the apply again: it deletes the volume and starts the VM if it stays."
  libvirt vol-wipe --vol "$key" >/dev/null \
    || fail "The volume $volume on $HOSTNAME was not overwritten whole, so it was not deleted: run the apply again." \
      "If libvirt says above that it is still in use, an earlier overwrite is still running: wait until it has ended."
}
