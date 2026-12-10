#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-host-capacity and the host-capacity check, on a fixture
# topology: host a with a sliced system drive, a mirrored volume group and
# exclusive threads, host b with no storage block, so its images pool's size is unknown.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx/topology/hosts" "$fx/topology/clusters"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && export HOME=$BATS_TEST_TMPDIR && cd "$fx" || return
  cat >"$fx/topology/hosts/a.yaml" <<'YAML'
name: a
reserve_mib: 1000
cpus: { exclusive: [0, 1], shared: [2, 3, 4, 5] }
# vms: 101 - 1 = 100. hdd: the smaller drive, 501 - 1 = 500. The drive nvme-1 is full: 1 + 10 + 101.
storage:
  arrays:
    hdd: { raid: 1, drives: [ata-1, ata-2] }
  system: { on: nvme-1, boot_gib: 1, root_gib: 10, encrypted: true, fs: xfs }
  volume_groups:
    vms: { on: nvme-1, size_gib: 101, encrypted: true }
    hdd: { on: hdd, encrypted: true }
hardware:
  memory_mib: 10000
  uplink: { mac: "00:00:00:00:00:01" }
  drives:
    - { id: ata-1, capacity_gib: 501, type: hdd, model: m }
    - { id: ata-2, capacity_gib: 600, type: hdd, model: m }
    - { id: nvme-1, capacity_gib: 112, type: nvme, model: m }
YAML
  cat >"$fx/topology/hosts/b.yaml" <<'YAML'
name: b
reserve_mib: 2000
cpus: { exclusive: [], shared: [0, 1] }
hardware: { memory_mib: 8000 }
YAML
  # c1 has a VM on each host; c2 has a second VM on host a.
  cat >"$fx/topology/clusters/c1.yaml" <<'YAML'
name: c1
node_pools:
  cp:
    nodes:
      c1-cp-1: { host: a, vcpu: 2, cpu_pool: exclusive, memory_mib: 4000, storage_pool: vms, system_disk_gib: 20,
                 data_disks: { data: { gib: 30 }, cold: { gib: 200, storage_pool: hdd } } }
      c1-w-1: { host: b, vcpu: 1, cpu_pool: shared, memory_mib: 5000, storage_pool: vms, system_disk_gib: 40 }
YAML
  cat >"$fx/topology/clusters/c2.yaml" <<'YAML'
name: c2
node_pools:
  cp:
    nodes:
      c2-cp-1: { host: a, vcpu: 6, cpu_pool: shared, memory_mib: 3000, storage_pool: vms, system_disk_gib: 10 }
YAML
}

# block <host>: the host's lines, without the line that names it.
block() {
  "$repo/autark8s-tools/bin/autark8s-host-capacity" | awk -v h="$1" '/^[^ ]/ { cur = $0; next } cur == h && NF'
}

# line <host> <label>: that line of the host's block, its bar dropped and its cells joined by |.
line() {
  block "$1" | sed -E 's/[█▏▎▍▌▋▊▉]+//; s/^ +//; s/  +/|/g' | awk -F'|' -v l="$2" '$1 == l'
}

@test "host-capacity adds up each host's VMs across clusters, per pool, in GiB from 1 GiB up and MiB below" {
  run "$repo/autark8s-tools/bin/autark8s-host-capacity"
  [ "$status" -eq 0 ]
  [ "$(awk '/^[^ ]/' <<<"$output")" = "$(printf 'a\nb')" ]
  # Memory in MiB: 10000 total, 4000 + 3000 for VMs, 1000 reserved, 2000 free. hdd: 200 of 500. images: 9 of 9 free. vms: 20 + 30 + 10 of 100.
  [ "$(line a memory)" = "memory|9.8 GiB|6.8 GiB allocated, 1000 MiB reserved|2 GiB free|80%" ]
  [ "$(line a "disk hdd")" = "disk hdd|500 GiB|200 GiB allocated|300 GiB free|40%" ]
  [ "$(line a "disk images")" = "disk images|9 GiB|0 allocated|9 GiB free|0%" ]
  [ "$(line a "disk vms")" = "disk vms|100 GiB|60 GiB allocated|40 GiB free|60%" ]
}

@test "host-capacity counts exclusive vCPUs against exclusive threads, and shared vCPUs per shared thread" {
  [ "$(line a "cpu exclusive")" = "cpu exclusive|2 threads|2 vCPU allocated|0 free|100%" ]
  [ "$(line a "cpu shared")" = "cpu shared|4 threads|6 vCPU allocated|1.50 per thread|150%" ]
  [ "$(line b cpu)" = "cpu|2 threads|1 vCPU allocated|0.50 per thread|50%" ]
}

@test "host-capacity draws each share as a bar of 20 cells, in eighths" {
  # Memory 80%: 16 full cells. vms 60%: 12. hdd 40%: 8.
  [[ "$(block a | grep '^  memory')" == *"$(printf '█%.0s' {1..16})    "* ]]
  [[ "$(block a | grep '^  memory')" != *"$(printf '█%.0s' {1..17})"* ]]
  yq -i '.node_pools.cp.nodes["c2-cp-1"].system_disk_gib = 11' "$fx/topology/clusters/c2.yaml"
  # vms 61%: 12 full cells and two eighths (12.2 cells).
  [[ "$(block a | grep '^  disk vms')" == *"$(printf '█%.0s' {1..12})▎ "* ]]
}

# on_terminal: host-capacity's output when its stdout is a terminal.
on_terminal() {
  python3 -c 'import pty, sys; pty.spawn(sys.argv[1:])' "$repo/autark8s-tools/bin/autark8s-host-capacity"
}

@test "on a terminal, host-capacity shows every line over 100% in orange, and only those" {
  out=$(on_terminal)
  orange=$'\033[38;5;208m'
  # a's shared CPU is at 150%; its memory, exclusive CPU and pools are at 100% or under.
  [ "$(grep -Fc "$orange" <<<"$out")" -eq 1 ]
  [[ "$(grep -F "$orange" <<<"$out")" == "$orange  cpu shared "* ]]
  yq -i '.node_pools.cp.nodes["c2-cp-1"] |= (.memory_mib = 6000 | .vcpu = 4)' "$fx/topology/clusters/c2.yaml"
  [[ "$(on_terminal | grep -F "$orange")" == "$orange  memory "* ]]
}

@test "host-capacity shows no colour when NO_COLOR is set, or when its output isn't a terminal" {
  [ "$(NO_COLOR=1 on_terminal | grep -c $'\033')" -eq 0 ]
  [ "$("$repo/autark8s-tools/bin/autark8s-host-capacity" | grep -c $'\033')" -eq 0 ]
}

@test "host-capacity leaves out a pool a host lacks, and shows the images pool of a host without a storage block as unknown" {
  [ "$(line b memory)" = "memory|7.8 GiB|4.9 GiB allocated, 2 GiB reserved|1000 MiB free|88%" ]
  [ "$(block b | grep -c '^  disk')" -eq 1 ]
  [ "$(line b "disk images")" = "disk images|unknown|0 allocated" ]
}

@test "host-capacity shows a negative free figure and a share over 100% for an overcommitted host" {
  yq -i '.node_pools.cp.nodes["c2-cp-1"] |= (.memory_mib = 6000 | .system_disk_gib = 70)' "$fx/topology/clusters/c2.yaml"
  [ "$(line a memory)" = "memory|9.8 GiB|9.8 GiB allocated, 1000 MiB reserved|-1000 MiB free|110%" ]
  [ "$(line a "disk vms")" = "disk vms|100 GiB|120 GiB allocated|-20 GiB free|120%" ]
}

@test "the host-capacity check passes when every host's memory and pools fit" {
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only host-capacity
  [ "$status" -eq 0 ]
}

@test "the host-capacity check fails for memory that two clusters overcommit together" {
  yq -i '.node_pools.cp.nodes["c2-cp-1"].memory_mib = 6000' "$fx/topology/clusters/c2.yaml"
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only host-capacity
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/hosts/a.yaml: memory is over by 1000 MiB"* ]]
}

@test "the host-capacity check fails for a pool that is over its capacity, and names it" {
  yq -i '.node_pools.cp.nodes["c1-cp-1"].data_disks.cold.gib = 501' "$fx/topology/clusters/c1.yaml"
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only host-capacity
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/hosts/a.yaml: pool hdd is over by 1 GiB"* ]]
  [[ "$output" != *"pool vms"* ]]
}

@test "the host-capacity check passes a pool whose capacity isn't known, whatever is on it" {
  yq -i '.node_pools.cp.nodes["c1-w-1"].system_disk_gib = 99999' "$fx/topology/clusters/c1.yaml"
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only host-capacity
  [ "$status" -eq 0 ]
}

@test "a dir pool's capacity is root_gib less 1 GiB, and a whole drive's is the drive less /boot, the root and 1 GiB" {
  [[ "$(line a "disk images")" == "disk images|9 GiB|"* ]]

  yq -i 'del(.storage.volume_groups.vms.size_gib) | .storage.system.root_gib = 20' "$fx/topology/hosts/a.yaml"
  [[ "$(line a "disk vms")" == "disk vms|90 GiB|60 GiB allocated|30 GiB free|"* ]]
}

@test "the host-capacity check fails for an array or volume group on a drive the hardware block doesn't list" {
  yq -i '.storage.arrays.hdd.drives[1] = "ata-9" | .storage.volume_groups.vms.on = "nvme-9"' "$fx/topology/hosts/a.yaml"
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only host-capacity
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/hosts/a.yaml: the array hdd names the drive ata-9, which its hardware block doesn't list"* ]]
  [[ "$output" == *"topology/hosts/a.yaml: the volume group vms is on nvme-9, which is neither an array nor a drive its hardware block lists"* ]]
}

@test "the host-capacity check fails for slices that don't fit on their drive" {
  yq -i '.storage.volume_groups.vms.size_gib = 103' "$fx/topology/hosts/a.yaml"
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only host-capacity
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/hosts/a.yaml: the drive nvme-1 is over by 2 GiB (/boot, the root and volume groups take 114 of 112)"* ]]
}

@test "the host-capacity check fails for a drive or array used twice" {
  yq -i '.storage.volume_groups.cold = {"on": "hdd", "encrypted": true} | .storage.volume_groups.raw = {"on": "ata-1", "encrypted": true}' \
    "$fx/topology/hosts/a.yaml"
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only host-capacity
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/hosts/a.yaml: the array hdd carries the volume groups"* ]]
  [[ "$output" == *"topology/hosts/a.yaml: the volume group raw is on the drive ata-1, which is in the array hdd"* ]]

}

@test "the host-capacity check fails for a volume group without a size_gib beside a slice on a drive other than the system drive" {
  yq -i '.hardware.drives += [{"id": "ata-3", "capacity_gib": 100, "type": "hdd", "model": "m"}] |
    .storage.volume_groups.raw = {"on": "ata-3", "encrypted": true} |
    .storage.volume_groups.small = {"on": "ata-3", "size_gib": 1, "encrypted": true}' "$fx/topology/hosts/a.yaml"
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only host-capacity
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/hosts/a.yaml: the drive ata-3 carries raw without a size_gib, beside other volume groups"* ]]
}

@test "a volume group without a size_gib on the system drive takes the rest of it, after /boot, the root and the slices" {
  yq -i 'del(.storage.volume_groups.vms.size_gib) | .storage.volume_groups.small = {"on": "nvme-1", "size_gib": 11, "encrypted": true}' \
    "$fx/topology/hosts/a.yaml"
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only host-capacity
  [ "$status" -eq 0 ]
  # vms: 112 - 1 - 10 - 11 - 1 = 89.
  [[ "$(line a "disk vms")" == "disk vms|89 GiB|60 GiB allocated|29 GiB free|"* ]]
}

@test "the host-capacity check fails for two volume groups without a size_gib on the system drive" {
  yq -i 'del(.storage.volume_groups.vms.size_gib) | .storage.volume_groups.more = {"on": "nvme-1", "encrypted": true}' \
    "$fx/topology/hosts/a.yaml"
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only host-capacity
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/hosts/a.yaml: the drive nvme-1 carries the volume groups "*", and neither has a size_gib"* ]]
}

@test "the host-capacity check fails for an array that no volume group sits on" {
  yq -i 'del(.storage.volume_groups.hdd)' "$fx/topology/hosts/a.yaml"
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only host-capacity
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/hosts/a.yaml: the array hdd carries no volume group, so nothing can use it: put a volume group on it, or remove it from storage.arrays"* ]]
}

# mirrored: host m, whose system sits on a mirror of two HDDs of 5589 and 5600 GiB,
# with /boot of 1 GiB and a root of 40, and `vms` on the same array.
mirrored() {
  cat >"$fx/topology/hosts/m.yaml" <<'YAML'
name: m
reserve_mib: 1000
storage:
  arrays:
    system: { raid: 1, drives: [ata-HDD_A, ata-HDD_B] }
  system: { on: system, boot_gib: 1, root_gib: 40, encrypted: true, fs: xfs }
  volume_groups:
    vms: { on: system, encrypted: true }
hardware:
  memory_mib: 10000
  uplink: { mac: "00:00:00:00:00:02" }
  drives:
    - { id: ata-HDD_A, capacity_gib: 5589, type: hdd, model: m }
    - { id: ata-HDD_B, capacity_gib: 5600, type: hdd, model: m }
YAML
}

# fault_of_m <fault text>: the check fails with exactly one fault, a line holding that text.
fault_of_m() {
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only host-capacity
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/hosts/m.yaml: $1"* ]]
  [ "$(grep -c 'topology/hosts/m.yaml:' <<<"$output")" -eq 1 ]
}

@test "a volume group that takes the rest of a system array has the smaller drive less /boot, the root and 1 GiB" {
  mirrored
  # vms: 5589 - 1 - 40 - 1 = 5547. images: 40 - 1 = 39.
  [ "$(line m "disk vms")" = "disk vms|5547 GiB|0 allocated|5547 GiB free|0%" ]
  [ "$(line m "disk images")" = "disk images|39 GiB|0 allocated|39 GiB free|0%" ]
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only host-capacity
  [ "$status" -eq 0 ]
}

@test "a sized volume group on a system array has its size less 1 GiB" {
  mirrored
  yq -i '.storage.volume_groups.vms.size_gib = 20' "$fx/topology/hosts/m.yaml"
  [ "$(line m "disk vms")" = "disk vms|19 GiB|0 allocated|19 GiB free|0%" ]
}

@test "a system array needs no volume group of its own, while a volume group sits whole on a third drive" {
  mirrored
  yq -i '.hardware.drives += [{"id": "ata-3", "capacity_gib": 100, "type": "hdd", "model": "m"}] |
    del(.storage.volume_groups.vms) | .storage.volume_groups.raw = {"on": "ata-3", "encrypted": true}' "$fx/topology/hosts/m.yaml"
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only host-capacity
  [ "$status" -eq 0 ]
  # The schema asks for more of a host file than the sums do, and hosts a and b don't meet it: check m alone.
  mkdir -p "$BATS_TEST_TMPDIR/m/topology/hosts"
  yq '.region = "fsn1.hetzner" | .address = "192.0.2.1" | .libvirt_uri = "qemu+ssh://root@192.0.2.1/system" |
    .preallocate_memory = true | .cpus = {"exclusive": [0], "shared": [1]}' "$fx/topology/hosts/m.yaml" >"$BATS_TEST_TMPDIR/m/topology/hosts/m.yaml"
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$BATS_TEST_TMPDIR/m" --only topology-schema
  [ "$status" -eq 0 ]
}

@test "the host-capacity check fails for a system.on that is neither an array nor a drive the hardware block lists" {
  mirrored
  yq -i '.storage.system.on = "raid-9" | del(.storage.volume_groups.vms) | del(.storage.arrays)' "$fx/topology/hosts/m.yaml"
  fault_of_m "storage.system.on names raid-9, which is neither an array nor a drive its hardware block lists"
}

@test "the host-capacity check fails for a system drive that is in a second array" {
  mirrored
  yq -i '.storage.arrays.other = {"raid": 1, "drives": ["ata-HDD_A", "ata-HDD_B"]} |
    .storage.volume_groups.bulk = {"on": "other", "encrypted": true}' "$fx/topology/hosts/m.yaml"
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only host-capacity
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/hosts/m.yaml: the drive ata-HDD_A is in the arrays system and other"*
    || "$output" == *"topology/hosts/m.yaml: the drive ata-HDD_A is in the arrays other and system"* ]]
  [[ "$output" != *"over by"* && "$output" != *"carries"* ]]
}

@test "the host-capacity check fails for two volume groups without a size_gib on a system array" {
  mirrored
  yq -i '.storage.volume_groups.more = {"on": "system", "encrypted": true}' "$fx/topology/hosts/m.yaml"
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only host-capacity
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/hosts/m.yaml: the array system carries the volume groups vms and more, and neither has a size_gib"*
    || "$output" == *"topology/hosts/m.yaml: the array system carries the volume groups more and vms, and neither has a size_gib"* ]]
  [ "$(grep -c 'topology/hosts/m.yaml:' <<<"$output")" -eq 1 ]
}

@test "the host-capacity check fails for slices that don't fit on a system array, by its smaller drive" {
  mirrored
  yq -i '.storage.volume_groups.vms.size_gib = 5600' "$fx/topology/hosts/m.yaml"
  fault_of_m "the array system is over by 52 GiB (/boot, the root and volume groups take 5641 of 5589)"
}

@test "the host-capacity check fails for a size_gib on an array that isn't the system's" {
  mirrored
  yq -i '.hardware.drives += [{"id": "ata-3", "capacity_gib": 100, "type": "hdd", "model": "m"}, {"id": "ata-4", "capacity_gib": 100, "type": "hdd", "model": "m"}] |
    .storage.arrays.data = {"raid": 1, "drives": ["ata-3", "ata-4"]} |
    .storage.volume_groups.data = {"on": "data", "size_gib": 10, "encrypted": true}' "$fx/topology/hosts/m.yaml"
  fault_of_m "the volume group data takes a slice of the array data: an array is used whole"
}
