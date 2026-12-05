#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the requirement-data check, on a fixture topology: host a fully
# encrypted, and a cluster c that lists it.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx/topology/hosts" "$fx/topology/clusters"
  cat >"$fx/topology/hosts/a.yaml" <<'YAML'
name: a
storage:
  arrays:
    hdd: { raid: 1, drives: [ata-1, ata-2] }
  system: { on: nvme-1, boot_gib: 1, root_gib: 40, encrypted: true, fs: xfs }
  volume_groups:
    vms: { on: nvme-1, size_gib: 400, encrypted: true }
    hdd: { on: hdd, encrypted: true }
YAML
  cat >"$fx/topology/clusters/c.yaml" <<'YAML'
name: c
requirements: { data: customer }
hosts: [a]
YAML
}

check() {
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only requirement-data
}

@test "a data: customer cluster passes on a host whose volume groups are all encrypted" {
  check
  [ "$status" -eq 0 ]
}

@test "a data: customer cluster fails on a host with an unencrypted volume group, and names it" {
  yq -i '.storage.volume_groups.hdd.encrypted = false' "$fx/topology/hosts/a.yaml"
  check
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/clusters/c.yaml: c requires data: customer, but its host a isn't fully encrypted: volume group hdd"* ]]
}

@test "a data: customer cluster fails on a host without a storage block" {
  yq -i 'del(.storage)' "$fx/topology/hosts/a.yaml"
  check
  [ "$status" -eq 1 ]
  [[ "$output" == *"its host a isn't fully encrypted: no storage block"* ]]
}

@test "a data: internal cluster may run on a host with nothing encrypted" {
  yq -i '.requirements.data = "internal"' "$fx/topology/clusters/c.yaml"
  yq -i '.storage.system.encrypted = false | .storage.volume_groups[].encrypted = false' "$fx/topology/hosts/a.yaml"
  check
  [ "$status" -eq 0 ]
}

@test "a host with an encrypted volume group and an unencrypted system fails, whatever runs on it" {
  yq -i '.requirements.data = "internal"' "$fx/topology/clusters/c.yaml"
  yq -i '.storage.system.encrypted = false' "$fx/topology/hosts/a.yaml"
  check
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/hosts/a.yaml: the system isn't encrypted, but a volume group is"* ]]
}

@test "a host with an encrypted system may have an unencrypted volume group" {
  yq -i '.requirements.data = "internal"' "$fx/topology/clusters/c.yaml"
  yq -i '.storage.volume_groups.hdd.encrypted = false' "$fx/topology/hosts/a.yaml"
  check
  [ "$status" -eq 0 ]
}
