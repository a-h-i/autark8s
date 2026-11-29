#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/check and the checks in scripts/check.d/.
# Each test builds a fixture tree and runs one check against it with --root.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$BATS_TEST_TMPDIR/fx
  mkdir -p "$fx"
  # A git hook exports these for the real repo; tools would then read the real
  # repo instead of the fixture.
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX
}

@test "gitleaks fails on a private key" {
  ssh-keygen -q -t ed25519 -N '' -C '' -f "$fx/leak"
  run "$repo/scripts/check" --root "$fx" --only gitleaks
  [ "$status" -eq 1 ]
  [[ "$output" == *"FAIL gitleaks"* ]]
  [[ "$output" == *"private-key"* ]]
}

@test "gitleaks passes on a tree with no secret" {
  printf 'a: 1\n' > "$fx/ok.yaml"
  run "$repo/scripts/check" --root "$fx" --only gitleaks
  [ "$status" -eq 0 ]
  [ "$output" = "PASS gitleaks" ]
}

@test "editorconfig passes for files that follow .editorconfig" {
  cp "$repo/.editorconfig" "$fx/"
  printf 'a:\n  b: 1\n' > "$fx/ok.yaml"
  # A list item's text sits under its marker, three spaces in: indent size isn't checked.
  printf '1. Step:\n\n   ```\n   run\n   ```\n' > "$fx/ok.md"
  run "$repo/scripts/check" --root "$fx" --only editorconfig
  [ "$status" -eq 0 ]
  [[ "$output" == *"PASS editorconfig"* ]]
}

@test "editorconfig fails on a tab indent, a missing final newline and trailing whitespace" {
  cp "$repo/.editorconfig" "$fx/"
  printf 'a:\n\tb: 1\n' > "$fx/tab.yaml"
  printf 'echo x' > "$fx/no-newline.sh"
  printf 'text  \n' > "$fx/spaces.md"
  run "$repo/scripts/check" --root "$fx" --only editorconfig
  [ "$status" -eq 1 ]
  [[ "$output" == *"tab.yaml"*"tabs instead of spaces"* ]]
  [[ "$output" == *"no-newline.sh"*"no final newline"* ]]
  [[ "$output" == *"spaces.md"*"trailing whitespace"* ]]
}

@test "tofu-fmt fails on an unformatted .tf file" {
  mkdir -p "$fx/tofu/modules/x"
  printf 'variable "a" {\ntype=string\n}\n' > "$fx/tofu/modules/x/main.tf"
  run "$repo/scripts/check" --root "$fx" --only tofu-fmt
  [ "$status" -eq 1 ]
  [[ "$output" == *"main.tf"* ]]
}

# tofu_module <assert value> [dir]: a module in tofu/<dir> (default modules/x)
# with output a = 1 and a test that asserts a == <assert value>.
tofu_module() {
  local d=$fx/tofu/${2:-modules/x}
  mkdir -p "$d/tests"
  printf 'output "a" {\n  value = 1\n}\n' > "$d/main.tf"
  printf 'run "a" {\n  command = plan\n\n  assert {\n    condition     = output.a == %s\n    error_message = "a is wrong"\n  }\n}\n' "$1" \
    > "$d/tests/a.tftest.hcl"
}

@test "tofu-test passes when every module test passes" {
  tofu_module 1
  run "$repo/scripts/check" --root "$fx" --only tofu-test
  [ "$status" -eq 0 ]
}

@test "tofu-test fails when a module test fails" {
  tofu_module 2
  run "$repo/scripts/check" --root "$fx" --only tofu-test
  [ "$status" -eq 1 ]
  [[ "$output" == *"tofu/modules/x"* ]]
  [[ "$output" == *"a is wrong"* ]]
}

@test "tofu-test runs a root module's tests" {
  tofu_module 2 r
  run "$repo/scripts/check" --root "$fx" --only tofu-test
  [ "$status" -eq 1 ]
  [[ "$output" == *"tofu/r: tofu test failed"* ]]
  [[ "$output" == *"a is wrong"* ]]
}

# tofu_root <input name>: a module tofu/modules/m with input `a`, and a root
# tofu/clusters/c that calls it, passing <input name>.
tofu_root() {
  mkdir -p "$fx/tofu/modules/m" "$fx/tofu/clusters/c"
  printf 'variable "a" {\n  type = string\n}\n' > "$fx/tofu/modules/m/main.tf"
  printf 'module "m" {\n  source = "../../modules/m"\n  %s = "x"\n}\n' "$1" > "$fx/tofu/clusters/c/main.tf"
}

# topology: copy the real topology files into the fixture.
topology() {
  cp -r "$repo/topology" "$fx/"
}

@test "topology-schema passes for the real topology files" {
  topology
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 0 ]
}

@test "topology-schema fails for a typo of an optional VM field" {
  topology
  yq -i '.node_pools.services.nodes["ci-services"] |= (.data_disk = .data_disks | del(.data_disks))' \
    "$fx/topology/clusters/ci.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/clusters/ci.yaml"* ]]
  [[ "$output" == *"additional properties 'data_disk' not allowed"* ]]
}

@test "topology-schema fails for a typo of a cluster field" {
  topology
  yq -i '.host = .hosts | del(.hosts)' "$fx/topology/clusters/ci.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"additional properties 'host' not allowed"* ]]
  [[ "$output" == *"missing property 'hosts'"* ]]
}

@test "topology-schema fails for a cpu_pool that is neither exclusive nor shared" {
  topology
  yq -i '.node_pools.controlplane.nodes["ci-cp-1"].cpu_pool = "exclusiv"' "$fx/topology/clusters/ci.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"/node_pools/controlplane/nodes/ci-cp-1/cpu_pool': value must be one of"* ]]
}

@test "topology-schema fails for a VM missing a required field" {
  topology
  yq -i 'del(.node_pools.controlplane.nodes["ci-cp-1"].cpu_shares)' "$fx/topology/clusters/ci.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"missing property 'cpu_shares'"* ]]
}

@test "topology-schema fails for an ip_last_octet outside 10 to 254, or a typed ip" {
  topology
  yq -i '.node_pools.controlplane.nodes["ci-cp-1"].ip_last_octet = 255' "$fx/topology/clusters/ci.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"/nodes/ci-cp-1/ip_last_octet': maximum: got 255, want 254"* ]]

  yq -i '.node_pools.controlplane.nodes["ci-cp-1"] |= (.ip_last_octet = 9 | .ip = "10.32.2.9")' "$fx/topology/clusters/ci.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"minimum: got 9, want 10"* ]]
  [[ "$output" == *"additional properties 'ip' not allowed"* ]]
}

@test "topology-schema fails for a typo of a vSwitch field" {
  topology
  yq -i '.cluster = .clusters | del(.clusters)' "$fx/topology/vswitches/ingress.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/vswitches/ingress.yaml"* ]]
  [[ "$output" == *"additional properties 'cluster' not allowed"* ]]
  [[ "$output" == *"missing property 'clusters'"* ]]
}

@test "topology-schema fails for a vSwitch cluster that isn't a cluster name, or an address without a prefix" {
  topology
  yq -i '.clusters = {"bad_name": {"addresses": []}}' "$fx/topology/vswitches/ingress.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"invalid propertyName 'bad_name'"* ]]

  yq -i '.clusters = {"observability": {"addresses": [{"ip": "192.0.2.3"}]}}' "$fx/topology/vswitches/ingress.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"missing property 'prefix'"* ]]
}

@test "topology-schema fails for an IPv6 address block, and for a prefix above 32" {
  topology
  yq -i '.clusters = {"observability": {"addresses": [{"ip": "2001:db8::2", "prefix": 128}]}}' "$fx/topology/vswitches/ingress.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/vswitches/ingress.yaml"* ]]
  [[ "$output" == *"/ip"* ]]

  yq -i '.clusters = {"observability": {"addresses": [{"ip": "192.0.2.3", "prefix": 33}]}}' "$fx/topology/vswitches/ingress.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"/prefix': maximum: got 33, want 32"* ]]
}

@test "topology-schema passes for a vSwitch with no clusters, and fails for a VLAN outside 4000 to 4091" {
  topology
  yq -i '.clusters = {} | .vlan = 4000' "$fx/topology/vswitches/ingress.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 0 ]

  yq -i '.vlan = 4092' "$fx/topology/vswitches/ingress.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"/vlan"* ]]
}

@test "topology-schema fails for a typo of a host field" {
  topology
  yq -i '.lock_memroy = .lock_memory | del(.lock_memory)' "$fx/topology/hosts/host-1.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/hosts/host-1.yaml"* ]]
  [[ "$output" == *"additional properties 'lock_memroy' not allowed"* ]]
}

@test "topology-schema fails for a storage array that isn't a mirror" {
  topology
  yq -i '.storage = {"arrays": {"hdd": {"raid": 5, "drives": ["ata-a", "ata-b"]}}, "system": {"drive": "nvme-a", "boot_gib": 1, "root_gib": 40, "encrypted": true, "fs": "xfs"},
    "volume_groups": {"vms": {"on": "nvme-a", "size_gib": 40, "encrypted": true}}}' \
    "$fx/topology/hosts/host-1.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"/storage/arrays/hdd/raid"* ]]
}

@test "topology-schema fails for a volume group that doesn't say whether it's encrypted" {
  topology
  yq -i '.storage = {"system": {"drive": "nvme-a", "boot_gib": 1, "root_gib": 40, "encrypted": true, "fs": "xfs"},
    "volume_groups": {"vms": {"on": "nvme-a", "size_gib": 40}}}' \
    "$fx/topology/hosts/host-1.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"missing property 'encrypted'"* ]]
}

@test "topology-schema fails for a system block without root_gib" {
  topology
  yq -i '.storage = {"system": {"drive": "nvme-a", "boot_gib": 1, "encrypted": true, "fs": "xfs"},
    "volume_groups": {"vms": {"on": "nvme-a", "size_gib": 40, "encrypted": true}}}' \
    "$fx/topology/hosts/host-1.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"missing property 'root_gib'"* ]]
}

@test "topology-schema fails for a volume group named system" {
  topology
  yq -i '.storage = {"system": {"drive": "nvme-a", "boot_gib": 1, "root_gib": 40, "encrypted": true, "fs": "xfs"},
    "volume_groups": {"system": {"on": "nvme-a", "size_gib": 40, "encrypted": true}}}' \
    "$fx/topology/hosts/host-1.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"invalid propertyName 'system'"* ]]
}

@test "topology-schema fails for a volume group named images" {
  topology
  yq -i '.storage = {"system": {"drive": "nvme-a", "boot_gib": 1, "root_gib": 40, "encrypted": true, "fs": "xfs"},
    "volume_groups": {"images": {"on": "nvme-a", "size_gib": 40, "encrypted": true}}}' \
    "$fx/topology/hosts/host-1.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"invalid propertyName 'images'"* ]]
}

@test "topology-schema fails for a host file with storage_pools" {
  topology
  yq -i '.storage_pools = [{"name": "images", "type": "dir"}]' "$fx/topology/hosts/host-1.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"additional properties 'storage_pools' not allowed"* ]]
}

@test "topology-schema checks a host file that no cluster lists" {
  topology
  yq '.name = "spare" | .hardware.memory_mib = "lots"' "$fx/topology/hosts/host-1.yaml" > "$fx/topology/hosts/spare.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/hosts/spare.yaml"* ]]
  [[ "$output" == *"/hardware/memory_mib'"* ]]
}

@test "topology-schema fails when a file's name doesn't match its file name" {
  topology
  cp "$fx/topology/hosts/host-1.yaml" "$fx/topology/hosts/ws2.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/hosts/ws2.yaml: name is host-1, but the file is ws2.yaml"* ]]
}

@test "topology-schema fails for a cluster id above 127" {
  topology
  yq -i '.id = 128' "$fx/topology/clusters/ci.yaml"
  run "$repo/scripts/check" --root "$fx" --only topology-schema
  [ "$status" -eq 1 ]
  [[ "$output" == *"/id': maximum: got 128, want 127"* ]]
}

@test "checks find the pinned tools when PATH has none of them" {
  # mise shims pick a version from the current directory, and a fixture lies
  # outside the repo. Leave only mise, bash and the base system on PATH: a
  # Mac's /bin/bash is 3.2, which the scripts refuse.
  ssh-keygen -q -t ed25519 -N '' -C '' -f "$fx/leak"
  PATH="$(dirname "$(command -v mise)"):$(dirname "$(command -v bash)"):/usr/bin:/bin" run "$repo/scripts/check" --root "$fx" --only gitleaks
  [ "$status" -eq 1 ]
  [[ "$output" == *"private-key"* ]]
}

@test "--only with an unknown check fails" {
  run "$repo/scripts/check" --root "$fx" --only no-such-check
  [ "$status" -ne 0 ]
  [[ "$output" == *"no-such-check"* ]]
}

# check_home: a copy of scripts/check and lib.sh with two checks of its own,
# alpha and beta, which always pass, so a test sees which ones ran.
check_home() {
  home=$BATS_TEST_TMPDIR/home
  mkdir -p "$home/scripts/check.d"
  cp "$repo/scripts/check" "$repo/scripts/lib.sh" "$home/scripts/"
  for n in alpha beta; do
    printf 'check_%s() { return 0; }\n' "$n" > "$home/scripts/check.d/$n.sh"
  done
}

@test "--skip leaves out the named check and runs the others" {
  check_home
  run "$home/scripts/check" --root "$fx" --skip alpha
  [ "$status" -eq 0 ]
  [ "$output" = "PASS beta" ]
}

@test "--skip applies after --only" {
  check_home
  run "$home/scripts/check" --root "$fx" --only alpha --only beta --skip beta
  [ "$status" -eq 0 ]
  [ "$output" = "PASS alpha" ]
}

@test "--skip names any check, not only one --only chose" {
  check_home
  run "$home/scripts/check" --root "$fx" --only alpha --skip beta
  [ "$status" -eq 0 ]
  [ "$output" = "PASS alpha" ]
}

@test "--skip of every check fails rather than run nothing" {
  check_home
  run "$home/scripts/check" --root "$fx" --skip alpha --skip beta
  [ "$status" -eq 1 ]
  [[ "$output" == *"--skip leaves no check to run"* ]]
}

@test "--skip with an unknown check fails, and names the checks" {
  check_home
  run "$home/scripts/check" --root "$fx" --skip no-such-check
  [ "$status" -eq 1 ]
  [[ "$output" == *"unknown check: no-such-check (checks: alpha beta)"* ]]
}

@test "a failing check prints FAIL with its output, and the run exits 1" {
  check_home
  printf 'check_beta() { echo bad/file; return 1; }\n' > "$home/scripts/check.d/beta.sh"
  run "$home/scripts/check" --root "$fx"
  [ "$status" -eq 1 ]
  [ "$output" = $'PASS alpha\nFAIL beta\n  bad/file' ]
}
