# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The part of write-iso.sh that runs on the VM's host: functions only, sent as text to a bash there.

# libvirt <virsh arguments>: virsh on this host's system daemon, its words in English.
libvirt() {
  LC_ALL=C virsh --quiet --connect qemu:///system "$@" </dev/null
}

fail() {
  echo "$*" >&2
  exit 1
}

# volume_label <pool> <volume>: prints metal-iso when the volume holds a config ISO: an ISO's label is 32808 bytes in.
volume_label() {
  libvirt vol-download --pool "$1" --vol "$2" --file /dev/stdout --offset 32808 --length 9 | tr -d '\0'
}

# volume_owner <pool> <volume>: prints the name of the user who owns the volume, or nothing when it can't be told.
volume_owner() {
  local uid entry
  uid=$(libvirt vol-dumpxml --pool "$1" --vol "$2" | sed -n 's|^ *<owner>\([0-9]*\)</owner>$|\1|p') || return 0
  entry=$(getent passwd "$uid") || return 0
  printf '%s\n' "${entry%%:*}"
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

# may_write_empty <VM's state> <volume's owner>: whether an empty volume may be written. A running VM that was started with this
# volume made it QEMU's; one that was not still reads a deleted volume.
may_write_empty() {
  case $1 in
    absent | 'shut off') true ;;
    running) [[ $2 == qemu || $2 == libvirt-qemu ]] ;;
    *) false ;;
  esac
}

# write_iso <vm> <pool> <volume> <size> <sha256>: writes the ISO on standard input into the volume, and checks what it holds.
write_iso() {
  local vm=$1 pool=$2 volume=$3 size=$4 sha256=$5 label state owner written
  umask 077
  iso=$(mktemp /dev/shm/config-iso.XXXXXX) || fail "$vm's config ISO was not written: no file can be made in /dev/shm on $HOSTNAME."
  trap 'rm -f -- "$iso"' EXIT
  cat >"$iso" || fail "$vm's config ISO was not written: /dev/shm on $HOSTNAME can't hold it. Its volume $volume is as it was."
  [[ $(sha256sum <"$iso") == "$sha256 "* ]] \
    || fail "$vm's config ISO did not reach $HOSTNAME whole. Its volume $volume is as it was: run the sync again."

  label=$(volume_label "$pool" "$volume") || fail "$vm's config ISO was not written: its volume $volume in the pool $pool on $HOSTNAME can't be read."
  if [[ $label != metal-iso ]]; then
    state=$(vm_state "$vm")
    owner=$(volume_owner "$pool" "$volume")
    may_write_empty "$state" "$owner" || fail "$vm must be restarted, and its config ISO was not written." \
      "The ISO's volume $volume was deleted while the VM ran, so QEMU still reads the deleted one, and the node would install an old config from it." \
      "On $HOSTNAME: run \`virsh shutdown $vm\`, wait until \`virsh domstate $vm\` says \`shut off\`, then run the sync again: it writes the ISO and starts the VM." \
      "A reboot of the node is not enough, since QEMU goes on running." \
      "(The VM's state: ${state:-not known}. The new volume's owner: ${owner:-not known}.)"
  fi

  libvirt vol-upload --pool "$pool" --vol "$volume" --file "$iso" >/dev/null \
    || fail "$vm's config ISO was not written whole into its volume $volume on $HOSTNAME: run the sync again."
  written=$(libvirt vol-download --pool "$pool" --vol "$volume" --file /dev/stdout --length "$size" | sha256sum) \
    || fail "$vm's config ISO was written, and its volume $volume on $HOSTNAME can't be read back: run the sync again."
  [[ $written == "$sha256 "* ]] || fail "The volume $volume on $HOSTNAME holds other bytes than $vm's config ISO: run the sync again."
}
