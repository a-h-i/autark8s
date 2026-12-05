#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Unit tests for scripts/lib.sh.

load macos-stubs

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  # A fixture repo: a copy of lib.sh under scripts/, and a topology: cluster v
  # on hosts h1 and h2 and on the vSwitch sw (VLAN 4001), and solo on h1 only.
  fx=$(cd "$BATS_TEST_TMPDIR" && pwd -P)/repo
  mkdir -p "$fx/scripts" "$fx/topology/clusters" "$fx/topology/vswitches"
  cp "$repo/scripts/lib.sh" "$fx/scripts/lib.sh"
  printf 'name: t\nnetwork:\n  gateway: 192.0.2.10\n' >"$fx/topology/clusters/t.yaml"
  cat >"$fx/topology/clusters/v.yaml" <<'EOF'
name: v
id: 5
hosts: [h1, h2]
node_pools:
  cp:
    role: controlplane
    nodes:
      v-cp-2: { host: h1, ip_last_octet: 11 }
      v-cp-1: { host: h2, ip_last_octet: 10 }
  workers:
    role: worker
    nodes:
      v-w-1: { host: h1, ip_last_octet: 21 }
EOF
  cat >"$fx/topology/clusters/solo.yaml" <<'EOF'
name: solo
id: 6
hosts: [h1]
node_pools:
  cp:
    role: controlplane
    nodes:
      solo-cp-1: { host: h1, ip_last_octet: 10 }
EOF
  printf 'name: sw\nvlan: 4001\nclusters:\n  v: { addresses: [] }\n' >"$fx/topology/vswitches/sw.yaml"
  source "$fx/scripts/lib.sh"
  shm_dir=""
}

teardown() {
  [[ -z $shm_dir ]] || rm -rf -- "$shm_dir"
}

# mode_of <path>: the permission bits in octal, such as 700 (GNU stat, else BSD stat).
mode_of() {
  stat -c %a "$1" 2>/dev/null || stat -f %Lp "$1"
}

# A fresh directory on tmpfs, or skip when the machine has none at /dev/shm.
tmpfs_dir() {
  [[ $(findmnt -no FSTYPE --target /dev/shm 2>/dev/null) == tmpfs ]] || skip "/dev/shm is not tmpfs"
  shm_dir=$(mktemp -d /dev/shm/autark8s-test.XXXXXX)
}

@test "repo_root prints the directory above scripts/" {
  run repo_root
  [ "$status" -eq 0 ]
  [ "$output" = "$fx" ]
}

# macOS's /bin/bash is 3.2; the scripts need bash 5 or later.
@test "lib.sh refuses a bash older than 5, saying how to get it" {
  local old='' b
  for b in /bin/bash /usr/bin/bash; do
    [ -x "$b" ] && [ "$("$b" -c 'echo "${BASH_VERSINFO[0]}"')" -lt 5 ] && old=$b
  done
  [ -n "$old" ] || skip "no bash older than 5 here"
  run "$old" -c 'set -euo pipefail; source "$1"; echo sourced' _ "$fx/scripts/lib.sh"
  [ "$status" -eq 1 ]
  [[ "$output" == *"need bash 5 or later"*"install bash 5: brew install bash"* ]]
  [[ "$output" != *sourced* ]]
}

@test "die prints its message and exits 1" {
  run die "something broke"
  [ "$status" -eq 1 ]
  [ "$output" = "something broke" ]
}

@test "runtime_dir fails when XDG_RUNTIME_DIR is unset" {
  unset XDG_RUNTIME_DIR
  run runtime_dir t
  [ "$status" -eq 1 ]
  [[ "$output" == *"XDG_RUNTIME_DIR is not set"* ]]
}

@test "runtime_dir fails when XDG_RUNTIME_DIR is not on tmpfs" {
  # The test directory lives in the checkout, which is on a disk file system.
  # Without findmnt (macOS), the test above covers the refusal.
  command -v findmnt >/dev/null || skip "no findmnt"
  [[ $(findmnt -no FSTYPE --target "$BATS_TEST_DIRNAME") != tmpfs ]] || skip "checkout is on tmpfs"
  XDG_RUNTIME_DIR=$BATS_TEST_DIRNAME run runtime_dir t
  [ "$status" -eq 1 ]
  [[ "$output" == *"not on tmpfs"* ]]
  [ ! -e "$BATS_TEST_DIRNAME/autark8s" ]
}

@test "runtime_dir refuses without findmnt on Linux, under set -e too, and says why" {
  # A script runs with set -e, where the failed lookup once ended it
  # silently, before any message. With no uname on PATH either, it takes the
  # Linux path.
  mkdir "$BATS_TEST_TMPDIR/nopath"
  XDG_RUNTIME_DIR=$BATS_TEST_TMPDIR run bash -c 'set -euo pipefail; source "$1"; PATH=$2; runtime_dir t' _ "$fx/scripts/lib.sh" "$BATS_TEST_TMPDIR/nopath"
  [ "$status" -eq 1 ]
  [[ "$output" == *"cannot tell whether XDG_RUNTIME_DIR"*"is on tmpfs: no findmnt"* ]]
  [[ "$output" == *"Decrypted credentials live only in memory"* ]]
}

@test "runtime_dir sets mode 0700 on what it creates, wherever findmnt says tmpfs" {
  # A stub findmnt lets this run without a tmpfs, on macOS too: the chmod is
  # what's under test. GNU chmod took "0700 --", BSD chmod read -- as a path.
  mkdir "$BATS_TEST_TMPDIR/bin" "$BATS_TEST_TMPDIR/run"
  printf '#!/bin/sh\necho tmpfs\n' >"$BATS_TEST_TMPDIR/bin/findmnt"
  printf '#!/bin/sh\necho Linux\n' >"$BATS_TEST_TMPDIR/bin/uname"
  chmod +x "$BATS_TEST_TMPDIR/bin/findmnt" "$BATS_TEST_TMPDIR/bin/uname"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH XDG_RUNTIME_DIR=$BATS_TEST_TMPDIR/run run runtime_dir t
  [ "$status" -eq 0 ]
  [ "$output" = "$BATS_TEST_TMPDIR/run/autark8s/t" ]
  [ "$(mode_of "$BATS_TEST_TMPDIR/run/autark8s/t")" = 700 ]
  [ "$(mode_of "$BATS_TEST_TMPDIR/run/autark8s")" = 700 ]
}

# macOS has no tmpfs: decrypted files go on a RAM disk.
@test "runtime_dir on macOS accepts a RAM disk, without findmnt, and creates autark8s/<cluster> with mode 0700" {
  macos_stubs
  export STUB_RAM_MOUNT=$BATS_TEST_TMPDIR/ram
  mkdir -p "$STUB_RAM_MOUNT"
  "$BATS_TEST_TMPDIR/bin/diskutil" image attach --noMount ram://131072 >/dev/null
  XDG_RUNTIME_DIR=$STUB_RAM_MOUNT PATH=$BATS_TEST_TMPDIR/bin:$PATH run runtime_dir t
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$output" = "$STUB_RAM_MOUNT/autark8s/t" ]
  [ "$(mode_of "$STUB_RAM_MOUNT/autark8s/t")" = 700 ]
  [ "$(mode_of "$STUB_RAM_MOUNT/autark8s")" = 700 ]
}

@test "runtime_dir on macOS refuses a folder on the system disk, or on a disk image that isn't a RAM disk, and names scripts/ramdisk" {
  macos_stubs
  export STUB_IMAGE_MOUNT=$BATS_TEST_TMPDIR/image
  mkdir -p "$STUB_IMAGE_MOUNT" "$BATS_TEST_TMPDIR/disk"
  for d in "$BATS_TEST_TMPDIR/disk" "$STUB_IMAGE_MOUNT"; do
    XDG_RUNTIME_DIR=$d PATH=$BATS_TEST_TMPDIR/bin:$PATH run runtime_dir t
    [ "$status" -eq 1 ]
    [[ "$output" == *"XDG_RUNTIME_DIR ($d) is not on a RAM disk"*"scripts/ramdisk"* ]]
    [ ! -e "$d/autark8s" ]
  done
}

@test "runtime_dir on macOS refuses once the RAM disk is detached" {
  macos_stubs
  export STUB_RAM_MOUNT=$BATS_TEST_TMPDIR/ram
  mkdir -p "$STUB_RAM_MOUNT"
  XDG_RUNTIME_DIR=$STUB_RAM_MOUNT PATH=$BATS_TEST_TMPDIR/bin:$PATH run runtime_dir t
  [ "$status" -eq 1 ]
  [[ "$output" == *"is not on a RAM disk"* ]]
}

@test "runtime_dir creates autark8s/<cluster> with mode 0700 and prints it" {
  tmpfs_dir
  XDG_RUNTIME_DIR=$shm_dir run runtime_dir t
  [ "$status" -eq 0 ]
  [ "$output" = "$shm_dir/autark8s/t" ]
  [ "$(mode_of "$shm_dir/autark8s/t")" = 700 ]
  [ "$(mode_of "$shm_dir/autark8s")" = 700 ]
}

@test "runtime_dir tightens an existing directory to 0700" {
  tmpfs_dir
  mkdir -p "$shm_dir/autark8s/t"
  chmod 0755 "$shm_dir/autark8s" "$shm_dir/autark8s/t"
  XDG_RUNTIME_DIR=$shm_dir run runtime_dir t
  [ "$status" -eq 0 ]
  [ "$(mode_of "$shm_dir/autark8s/t")" = 700 ]
  [ "$(mode_of "$shm_dir/autark8s")" = 700 ]
}

@test "topo evaluates a yq expression against the cluster's topology file" {
  run topo t '.network.gateway'
  [ "$status" -eq 0 ]
  [ "$output" = "192.0.2.10" ]
}

@test "topo fails for a cluster with no topology file" {
  run topo nosuch '.name'
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/clusters/nosuch.yaml"* ]]
}

@test "topo fails when the expression matches nothing" {
  run topo t '.no.such.key'
  [ "$status" -ne 0 ]
}

@test "node_cidr is 10.32.<id>.0/24" {
  run node_cidr v
  [ "$status" -eq 0 ]
  [ "$output" = 10.32.5.0/24 ]
}

@test "node_ip is 10.32.<id>.<ip_last_octet>" {
  run node_ip v v-w-1
  [ "$status" -eq 0 ]
  [ "$output" = 10.32.5.21 ]
}

@test "node_ip fails for a node the cluster doesn't have, naming it" {
  run node_ip v nosuch
  [ "$status" -eq 1 ]
  [[ "$output" == *"no node nosuch in cluster v"* ]]
}

@test "first_controlplane_ip is the address of the first control plane by name" {
  run first_controlplane_ip v
  [ "$status" -eq 0 ]
  [ "$output" = 10.32.5.10 ]
}

@test "controlplanes lists every control plane by name, and no worker" {
  run controlplanes v
  [ "$status" -eq 0 ]
  [ "$output" = "$(printf 'v-cp-1\nv-cp-2')" ]
}

@test "node_out_ip is 10.33.<id>.<ip_last_octet>" {
  run node_out_ip v v-cp-2
  [ "$status" -eq 0 ]
  [ "$output" = 10.33.5.11 ]
}

@test "cluster_vlan is the VLAN of the cluster's vSwitch, and empty in none" {
  run cluster_vlan v
  [ "$status" -eq 0 ]
  [ "$output" = 4001 ]
  run cluster_vlan solo
  [ "$status" -eq 0 ]
  [ "$output" = "" ]
}

@test "cluster_bridge is br-vlan<vlan> on a vSwitch, and br-local-<id> in none" {
  run cluster_bridge v
  [ "$status" -eq 0 ]
  [ "$output" = br-vlan4001 ]
  run cluster_bridge solo
  [ "$status" -eq 0 ]
  [ "$output" = br-local-6 ]
}

@test "node_mtu is 1400" {
  run node_mtu
  [ "$status" -eq 0 ]
  [ "$output" = 1400 ]
}

@test "cluster_vlan and cluster_bridge fail for a cluster in two vSwitch files, naming both" {
  printf 'name: sw2\nvlan: 4002\nclusters:\n  v: { addresses: [] }\n' >"$fx/topology/vswitches/sw2.yaml"
  run cluster_vlan v
  [ "$status" -eq 1 ]
  [[ "$output" == *"cluster v is in more than one vSwitch file: "* ]]
  [[ "$output" == *" sw.yaml"* && "$output" == *" sw2.yaml"* ]]
  run cluster_bridge v
  [ "$status" -eq 1 ]
  [[ "$output" == *"cluster v is in more than one vSwitch file"* ]]
}

@test "cluster_vlan fails when the cluster's vSwitch has no vlan, naming both" {
  yq -i 'del(.vlan)' "$fx/topology/vswitches/sw.yaml"
  run cluster_vlan v
  [ "$status" -eq 1 ]
  [[ "$output" == *"cluster v is on vSwitch sw, which has no vlan"* ]]
}

@test "cluster_vlan and cluster_bridge fail when another vSwitch file has the same vlan, naming it" {
  printf 'name: other\nvlan: 4001\nclusters: {}\n' >"$fx/topology/vswitches/other.yaml"
  run cluster_vlan v
  [ "$status" -eq 1 ]
  [[ "$output" == *"more than one vSwitch file has the vlan 4001"* ]]
  run cluster_bridge v
  [ "$status" -eq 1 ]
}

@test "cluster_addresses prints the cluster's blocks as JSON lines, in file order, not another cluster's, and nothing in no vSwitch" {
  printf 'name: sw\nvlan: 4001\nclusters:\n  v: { addresses: [{ ip: "198.51.100.2", prefix: 32 }, { ip: "198.51.100.4", prefix: 31 }] }\n  w: { addresses: [{ ip: "198.51.100.6", prefix: 32 }] }\n' >"$fx/topology/vswitches/sw.yaml"
  run cluster_addresses v
  [ "$status" -eq 0 ]
  [ "${lines[0]}" = '{"ip":"198.51.100.2","prefix":32}' ]
  [ "${lines[1]}" = '{"ip":"198.51.100.4","prefix":31}' ]
  [ "${#lines[@]}" -eq 2 ]
  run cluster_addresses solo
  [ "$status" -eq 0 ]
  [ "$output" = "" ]
}

@test "cluster_addresses prints nothing for a cluster on a vSwitch with no blocks" {
  run cluster_addresses v
  [ "$status" -eq 0 ]
  [ "$output" = "" ]
}

@test "cluster_addresses fails for a cluster in two vSwitch files, naming both" {
  printf 'name: sw2\nvlan: 4002\nclusters:\n  v: { addresses: [] }\n' >"$fx/topology/vswitches/sw2.yaml"
  run cluster_addresses v
  [ "$status" -eq 1 ]
  [[ "$output" == *"cluster v is in more than one vSwitch file: "* ]]
}
