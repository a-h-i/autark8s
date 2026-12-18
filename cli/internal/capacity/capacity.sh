# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# What every host in topology/ has, and what the clusters' VMs take of it.
# Source this file; don't run it. `autark8s host capacity` prints it, and the
# host-capacity check fails on a negative figure or a disk layout that can't be built.

# host_rows <topology dir>: the host files' drives and disk layout, one tab-separated line each.
# The storage line has what storage.system.on names: a drive's id, or an array's name.
host_rows() {
  local hosts=()
  shopt -s nullglob
  hosts=("$1"/hosts/*.yaml)
  shopt -u nullglob
  ((${#hosts[@]})) || return 0
  yq -N '["host", .name, .hardware.memory_mib, .reserve_mib] | @tsv' "${hosts[@]}"
  yq -N 'select(.cpus) | ["cpus", .name, (.cpus.exclusive // [] | length), (.cpus.shared // [] | length)] | @tsv' "${hosts[@]}"
  yq -N '.name as $h | (.hardware.drives // [])[] | ["drive", $h, .id, .capacity_gib] | @tsv' "${hosts[@]}"
  yq -N 'select(.storage) | ["storage", .name, .storage.system.on, .storage.system.boot_gib, .storage.system.root_gib] | @tsv' "${hosts[@]}"
  yq -N '.name as $h | (.storage.arrays // {}) | to_entries | .[] | ["array", $h, .key, (.value.drives | join(","))] | @tsv' "${hosts[@]}"
  yq -N '.name as $h | (.storage.volume_groups // {}) | to_entries | .[] |
    ["vg", $h, .key, .value.on, .value.size_gib // ""] | @tsv' "${hosts[@]}"
}

# A volume group's capacity in GiB comes from the host file's `storage` block,
# less 1 GiB for partitioning, encryption and LVM: its size_gib; else its array's
# smallest drive; else its whole drive, less /boot, the root and the slices on the system drive.
# A system array (the array storage.system.on names) is a system drive whose size is
# its smallest member: its volume groups take slices of it, and one may take the rest.
# A host's pools are `images`, a dir pool with the root's capacity less 1 GiB, and
# one logical pool per volume group, with its capacity. Unknown is -.
_capacity_awk='
  $1 == "drive" { size[$2 FS $3] = $4 }
  $1 == "storage" { sysdrive[$2] = $3; boot[$2] = $4; rootgib[$2] = $5 }
  $1 == "array" { members[$2 FS $3] = $4 }
  $1 == "vg" { vgs[$2 FS $3] = 1; on[$2 FS $3] = $4; slice[$2 FS $3] = $5; if ($5 != "") sliced_gib[$2 FS $4] += $5 }
  $1 == "host" { pools[$2 FS "images"] = "dir" }
  $1 == "vg" { pools[$2 FS $3] = "logical" }
  # disk_gib(<host>, <drive or array>): the size of a drive, or of the smallest member of an array, in GiB; empty when unknown.
  function disk_gib(h, name,    n, d, i, min) {
    if (!((h FS name) in members)) return (h FS name) in size ? size[h FS name] : ""
    n = split(members[h FS name], d, ",")
    for (i = 1; i <= n; i++) {
      if (!((h FS d[i]) in size)) return ""
      if (min == "" || size[h FS d[i]] < min) min = size[h FS d[i]]
    }
    return min
  }
  # vg_capacity(<host>, <volume group>): its capacity in GiB, or -.
  function vg_capacity(h, v,    k, s) {
    k = h FS v
    if (!(k in vgs)) return "-"
    s = disk_gib(h, on[k])
    if (on[k] != sysdrive[h] && (h FS on[k]) in members) return s == "" ? "-" : s - 1
    if (slice[k] != "") return slice[k] - 1
    if (s == "") return "-"
    return s - (on[k] == sysdrive[h] ? boot[h] + rootgib[h] + sliced_gib[h FS on[k]] : 0) - 1
  }
  END {
    for (k in pools) {
      split(k, p, FS)
      if (pools[k] != "dir") capacity[k] = vg_capacity(p[1], p[2])
      else capacity[k] = (p[1] in rootgib) ? rootgib[p[1]] - 1 : "-"
    }
  }'

# host_capacity <topology dir>: one tab-separated line per host, then one per
# storage pool of a host, sorted by host and pool:
#   memory <host> <total> <vms> <reserve> <free>           in MiB
#   cpu    <host> <exclusive threads> <shared threads> <exclusive vCPUs> <shared vCPUs>
#   pool   <host> <pool> <capacity> <vms> <free>           in GiB
# A host file without `cpus` has no cpu line. A pool whose capacity isn't known
# has - for capacity and free. A VM on a host or pool that no host file has is
# left out: the topology module reports those.
host_capacity() {
  local dir=$1 clusters=()
  shopt -s nullglob
  clusters=("$dir"/clusters/*.yaml)
  shopt -u nullglob
  {
    host_rows "$dir"
    if ((${#clusters[@]})); then
      yq -N '.node_pools[].nodes[] | ["vm", .host, .memory_mib, .storage_pool, .system_disk_gib, .cpu_pool, .vcpu] | @tsv' "${clusters[@]}"
      yq -N '.node_pools[].nodes[] | .host as $h | .storage_pool as $p | (.data_disks // {})[] |
        ["disk", $h, .storage_pool // $p, .gib] | @tsv' "${clusters[@]}"
    fi
  } | awk -F'\t' -v OFS='\t' "$_capacity_awk"'
    $1 == "host" { total[$2] = $3; reserve[$2] = $4 }
    $1 == "cpus" { threads[$2] = $3 FS $4 }
    $1 == "vm" { memory[$2] += $3; disk[$2 FS $4] += $5; vcpu[$2 FS $6] += $7 }
    $1 == "disk" { disk[$2 FS $3] += $4 }
    END {
      for (h in total) print "memory", h, total[h], memory[h] + 0, reserve[h], total[h] - reserve[h] - memory[h]
      for (h in threads) print "cpu", h, threads[h], vcpu[h FS "exclusive"] + 0, vcpu[h FS "shared"] + 0
      for (k in pools) print "pool", k, capacity[k], disk[k] + 0, (capacity[k] == "-" ? "-" : capacity[k] - disk[k])
    }' | sort -t$'\t' -k1,1 -k2,2 -k3,3
}

# host_layout_errors <topology dir>: one line per fault in a host file's
# `storage` block: a drive or array that isn't there (storage.system.on included),
# a drive or array used twice, an array no volume group sits on, slices that don't
# fit on their drive or on the system array's smallest drive, or a volume group
# without a size_gib beside slices on a drive other than the system drive. A system
# array follows the rules of a system drive: it needs no volume group, takes slices,
# and at most one volume group without a size_gib.
host_layout_errors() {
  host_rows "$1" | awk -F'\t' "$_capacity_awk"'
    $1 == "drive" { has_drives[$2] = 1 }
    function fault(h, text) { printf "topology/hosts/%s.yaml: %s\n", h, text }
    # known(<host>, <drive>): whether the hardware block lists it; true without a hardware block.
    function known(h, d) { return !has_drives[h] || ((h FS d) in size) }
    END {
      for (k in members) {
        split(k, p, FS); h = p[1]; n = split(members[k], d, ",")
        for (i = 1; i <= n; i++) {
          if (!known(h, d[i])) fault(h, "the array " p[2] " names the drive " d[i] ", which its hardware block doesn\047t list")
          if ((h FS d[i]) in inarray) fault(h, "the drive " d[i] " is in the arrays " inarray[h FS d[i]] " and " p[2])
          inarray[h FS d[i]] = p[2]
        }
      }
      for (h in sysdrive) {
        sd = sysdrive[h]
        if (!((h FS sd) in members) && !known(h, sd)) fault(h, "storage.system.on names " sd ", which is neither an array nor a drive its hardware block lists")
        if ((h FS sd) in inarray) fault(h, "the system drive " sd " is in the array " inarray[h FS sd])
        taken[h FS sd] = boot[h] + rootgib[h]
        sysdisk[h FS sd] = 1
      }
      for (k in vgs) {
        split(k, p, FS); h = p[1]; t = h FS on[k]
        if ((t in members) && on[k] != sysdrive[h]) {
          if (slice[k] != "") fault(h, "the volume group " p[2] " takes a slice of the array " on[k] ": an array is used whole")
          if (t in whole) fault(h, "the array " on[k] " carries the volume groups " whole[t] " and " p[2])
          whole[t] = p[2]
          continue
        }
        if (t in inarray) fault(h, "the volume group " p[2] " is on the drive " on[k] ", which is in the array " inarray[t])
        else if (!(t in members) && !known(h, on[k])) fault(h, "the volume group " p[2] " is on " on[k] ", which is neither an array nor a drive its hardware block lists")
        if (slice[k] != "") { taken[t] += slice[k]; sliced[t] = 1 }
        else {
          if (t in whole) fault(h, "the " ((t in members) ? "array " : "drive ") on[k] " carries the volume groups " whole[t] " and " p[2] ", and neither has a size_gib")
          whole[t] = p[2]
        }
      }
      for (t in members) if (!(t in whole)) {
        split(t, p, FS)
        if (p[2] == sysdrive[p[1]]) continue
        fault(p[1], "the array " p[2] " carries no volume group, so nothing can use it: put a volume group on it, or remove it from storage.arrays")
      }
      for (t in whole) if ((t in sliced) && !(t in members) && !(t in sysdisk)) {
        split(t, p, FS)
        fault(p[1], "the drive " p[2] " carries " whole[t] " without a size_gib, beside other volume groups")
      }
      for (t in taken) {
        split(t, p, FS); cap = disk_gib(p[1], p[2])
        if (cap != "" && taken[t] > cap) fault(p[1], "the " ((t in members) ? "array " : "drive ") p[2] " is over by " taken[t] - cap " GiB (/boot, the root and volume groups take " taken[t] " of " cap ")")
      }
    }' | sort
}
