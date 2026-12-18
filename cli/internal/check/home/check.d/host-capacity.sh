# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# No host is overcommitted: on every host in topology/hosts/, the VMs' memory
# plus reserve_mib fits in hardware.memory_mib, and the VMs' disks fit in each storage
# pool whose capacity the host file's `storage` block gives. Counts the VMs of
# every cluster on the host; `autark8s host capacity` prints the figures. Also, a
# host's `storage` block describes a disk layout that can be built.
# shellcheck source=../../../capacity/capacity.sh
source "$CHECK_HOME/lib/capacity.sh"

check_host_capacity() {
  local kind host a b c d bad=0
  while IFS=$'\t' read -r kind host a b c d; do
    case $kind in
      memory) ((d >= 0)) || {
        echo "topology/hosts/$host.yaml: memory is over by $((-d)) MiB (VMs $b, reserve $c, of $a)"
        bad=1
      } ;;
      pool) [[ $d == - ]] || ((d >= 0)) || {
        echo "topology/hosts/$host.yaml: pool $a is over by $((-d)) GiB (VMs $c of $b)"
        bad=1
      } ;;
    esac
  done < <(host_capacity topology)
  local errors
  errors=$(set -o pipefail && host_layout_errors topology) || {
    echo "host-capacity: reading the disk layouts failed"
    bad=1
  }
  [[ -z $errors ]] || {
    echo "$errors"
    bad=1
  }
  return "$bad"
}
