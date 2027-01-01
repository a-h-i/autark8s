#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Unit tests for autark8s-tools/lib/lib.sh.

load macos-stubs

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  # A fixture project under a fake home, with a topology: cluster v
  # on hosts h1 and h2 and on the vSwitch sw (VLAN 4001), and solo on h1 only.
  home=$(cd "$BATS_TEST_TMPDIR" && pwd -P)/home
  fx=$home/repo
  mkdir -p "$fx/topology/clusters" "$fx/topology/vswitches"
  export HOME=$home
  unset AUTARK8S_PROJECT
  touch "$fx/autark8s.yaml"
  cd "$fx" || return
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
  source "$repo/autark8s-tools/lib/lib.sh"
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

@test "project_root finds autark8s.yaml in the working folder" {
  mkdir "$home/p" && touch "$home/p/autark8s.yaml"
  cd "$home/p"
  run project_root
  [ "$status" -eq 0 ]
  [ "$output" = "$home/p" ]
}

@test "project_root walks up to the nearest autark8s.yaml" {
  mkdir -p "$home/p/a/b" "$home/p/inner/x"
  touch "$home/p/autark8s.yaml" "$home/p/inner/autark8s.yaml"
  cd "$home/p/a/b"
  run project_root
  [ "$output" = "$home/p" ]
  cd "$home/p/inner/x"
  run project_root
  [ "$output" = "$home/p/inner" ]
}

@test "project_root ignores <cluster>.autark8s.yaml" {
  mkdir -p "$home/p/sub"
  touch "$home/p/autark8s.yaml" "$home/p/sub/ci.autark8s.yaml"
  cd "$home/p/sub"
  run project_root
  [ "$output" = "$home/p" ]
}

@test "project_root checks \$HOME itself and stops there" {
  mkdir -p "$home/p"
  touch "$home/autark8s.yaml"
  cd "$home/p"
  run project_root
  [ "$status" -eq 0 ]
  [ "$output" = "$home" ]
  rm "$home/autark8s.yaml"
  touch "$BATS_TEST_TMPDIR/autark8s.yaml"
  run project_root
  [ "$status" -eq 1 ]
  [[ "$output" == "no autark8s.yaml in $home/p or any folder above it up to \$HOME" ]]
}

@test "project_root refuses a folder outside \$HOME" {
  mkdir "$BATS_TEST_TMPDIR/elsewhere"
  cd "$BATS_TEST_TMPDIR/elsewhere"
  run project_root
  [ "$status" -eq 1 ]
  [[ "$output" == *"is outside \$HOME: run from inside your home folder, or set AUTARK8S_PROJECT" ]]
}

@test "project_root resolves a symlinked HOME" {
  mkdir -p "$home/p/a" && touch "$home/p/autark8s.yaml"
  ln -s "$home" "$BATS_TEST_TMPDIR/link"
  export HOME=$BATS_TEST_TMPDIR/link
  cd "$BATS_TEST_TMPDIR/link/p/a"
  run project_root
  [ "$status" -eq 0 ]
  [ "$output" = "$home/p" ]
}

@test "project_root refuses a missing HOME" {
  HOME=$BATS_TEST_TMPDIR/nonexistent run timeout 10 bash -c 'source "$1"; project_root' _ "$repo/autark8s-tools/lib/lib.sh"
  [ "$status" -eq 1 ]
  [ "$output" = "HOME is not set to an existing folder: set it, or set AUTARK8S_PROJECT" ]
}

@test "AUTARK8S_PROJECT works without a HOME" {
  touch "$fx/autark8s.yaml"
  run env -u HOME AUTARK8S_PROJECT="$fx" bash -c 'source "$1"; project_root' _ "$repo/autark8s-tools/lib/lib.sh"
  [ "$status" -eq 0 ]
  [ "$output" = "$fx" ]
}

@test "AUTARK8S_PROJECT wins over the walk" {
  mkdir -p "$BATS_TEST_TMPDIR/proj" "$BATS_TEST_TMPDIR/empty"
  touch "$BATS_TEST_TMPDIR/proj/autark8s.yaml"
  cd "$BATS_TEST_TMPDIR/empty"
  AUTARK8S_PROJECT=$BATS_TEST_TMPDIR/proj run project_root
  [ "$status" -eq 0 ]
  [ "$output" = "$(cd "$BATS_TEST_TMPDIR/proj" && pwd -P)" ]
  AUTARK8S_PROJECT=$BATS_TEST_TMPDIR/empty run project_root
  [ "$status" -eq 1 ]
  [[ "$output" == "AUTARK8S_PROJECT ($BATS_TEST_TMPDIR/empty) holds no autark8s.yaml" ]]
}

# macOS's /bin/bash is 3.2; the scripts need bash 5 or later.
@test "lib.sh refuses a bash older than 5, saying how to get it" {
  local old='' b
  for b in /bin/bash /usr/bin/bash; do
    [ -x "$b" ] && [ "$("$b" -c 'echo "${BASH_VERSINFO[0]}"')" -lt 5 ] && old=$b
  done
  [ -n "$old" ] || skip "no bash older than 5 here"
  run "$old" -c 'set -euo pipefail; source "$1"; echo sourced' _ "$repo/autark8s-tools/lib/lib.sh"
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
  XDG_RUNTIME_DIR=$BATS_TEST_TMPDIR run bash -c 'set -euo pipefail; source "$1"; PATH=$2; runtime_dir t' _ "$repo/autark8s-tools/lib/lib.sh" "$BATS_TEST_TMPDIR/nopath"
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

@test "runtime_dir on macOS refuses a folder on the system disk, or on a disk image that isn't a RAM disk, and names autark8s-ramdisk" {
  macos_stubs
  export STUB_IMAGE_MOUNT=$BATS_TEST_TMPDIR/image
  mkdir -p "$STUB_IMAGE_MOUNT" "$BATS_TEST_TMPDIR/disk"
  for d in "$BATS_TEST_TMPDIR/disk" "$STUB_IMAGE_MOUNT"; do
    XDG_RUNTIME_DIR=$d PATH=$BATS_TEST_TMPDIR/bin:$PATH run runtime_dir t
    [ "$status" -eq 1 ]
    [[ "$output" == *"XDG_RUNTIME_DIR ($d) is not on a RAM disk"*"autark8s-ramdisk"* ]]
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

@test "tools_root is the absolute path of the tree lib.sh sits in" {
  [ "$(tools_root)" = "$repo/autark8s-tools" ]
}

@test "cluster_dir is the cluster's folder, relative to the project root" {
  [ "$(cluster_dir ci)" = kubernetes/ci ]
}

@test "cluster_layer_dir is the cluster's folder in one Flux layer" {
  [ "$(cluster_layer_dir ci controllers)" = kubernetes/ci/controllers ]
  [ "$(cluster_layer_dir ci configs)" = kubernetes/ci/configs ]
  [ "$(cluster_layer_dir ci apps)" = kubernetes/ci/apps ]
}

@test "cluster_layer_dir refuses another layer, saying so" {
  run cluster_layer_dir ci base
  [ "$status" -eq 1 ]
  [[ "$output" == *"unknown layer base"* ]]
}

@test "settings_dir is the folder of the settings every cluster shares" {
  [ "$(settings_dir)" = kubernetes/settings ]
}

@test "print_header prints the comment block after the licence, up to the first line that isn't a comment" {
  cat >"$BATS_TEST_TMPDIR/tool" <<'TOOL'
#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Usage: tool <thing>
#
# Does `one` thing to <thing>.
#
# - `--flag`: a flag
set -euo pipefail
# shellcheck disable=SC2034
x=1
TOOL
  run print_header "$BATS_TEST_TMPDIR/tool"
  [ "$status" -eq 0 ]
  [ "$output" = "$(printf 'Usage: tool <thing>\n\nDoes `one` thing to <thing>.\n\n- `--flag`: a flag')" ]
}

@test "observability_remote_url is observability.base_remote_url as written" {
  printf 'observability:\n  base_remote_url: https://ingest.example.com/acme\n' >"$fx/autark8s.yaml"
  run observability_remote_url "$fx"
  [ "$status" -eq 0 ]
  [ "$output" = https://ingest.example.com/acme ]
}

@test "observability_remote_url defaults to observability under DNS_DOMAIN" {
  mkdir -p "$fx/kubernetes/settings"
  printf 'kind: ConfigMap\nmetadata:\n  name: dns-vars\ndata:\n  DNS_DOMAIN: infra.example.com\n' >"$fx/kubernetes/settings/dns-vars.yaml"
  run observability_remote_url "$fx"
  [ "$status" -eq 0 ]
  [ "$output" = https://observability.infra.example.com ]
}

@test "observability_remote_url prints nothing with neither the setting nor DNS_DOMAIN" {
  run observability_remote_url "$fx"
  [ "$status" -eq 0 ]
  [ -z "$output" ]
}

@test "observability_remote_url refuses a trailing slash, a port and http, naming the setting" {
  for url in https://x.example.com/ https://x.example.com:8443 http://x.example.com; do
    printf 'observability:\n  base_remote_url: %s\n' "$url" >"$fx/autark8s.yaml"
    run observability_remote_url "$fx"
    [ "$status" -ne 0 ]
    [[ "$output" == *"observability.base_remote_url"* ]]
  done
}

@test "observability_remote_url refuses a path with a dollar sign or a space" {
  for url in 'https://x.example.com/a$b' 'https://x.example.com/a b'; do
    printf 'observability:\n  base_remote_url: "%s"\n' "$url" >"$fx/autark8s.yaml"
    run observability_remote_url "$fx"
    [ "$status" -ne 0 ]
    [[ "$output" == *"observability.base_remote_url"* ]]
  done
}

@test "observability_remote_url fails on a project file it can't read, naming it" {
  printf 'observability: [\n' >"$fx/autark8s.yaml"
  run observability_remote_url "$fx"
  [ "$status" -ne 0 ]
  [[ "$output" == *autark8s.yaml* ]]
}

# platform_fixture: cluster p pins a release by digest; flux and a BSD mv, which has no -T, go first on PATH.
# The flux stub records each pull to $BATS_TEST_TMPDIR/pulls and writes a file into --output; with
# STUB_RACE set, it first fills the cache itself, as another run that finished first would.
platform_fixture() {
  mkdir -p "$fx/kubernetes/p" "$BATS_TEST_TMPDIR/bin"
  printf 'kind: OCIRepository\nspec:\n  url: oci://registry.test/autark8s/kubernetes\n  ref:\n    digest: sha256:abc\n' >"$fx/kubernetes/p/p.autark8s.yaml"
  export XDG_CACHE_HOME=$home/cache REAL_MV
  REAL_MV=$(command -v mv)
  cat >"$BATS_TEST_TMPDIR/bin/flux" <<'STUB'
#!/usr/bin/env bash
echo "flux $*" >>"$BATS_TEST_TMPDIR/pulls"
while (($#)); do [[ $1 == --output ]] && out=$2; shift; done
if [[ -n ${STUB_RACE:-} ]]; then mkdir -p "${out%.*}" && echo other >"${out%.*}/cluster"; fi
echo pulled >"$out/cluster"
STUB
  cat >"$BATS_TEST_TMPDIR/bin/mv" <<'STUB'
#!/usr/bin/env bash
for a; do
  if [[ $a == -T ]]; then
    echo "mv: illegal option -- T" >&2
    echo "usage: mv [-f | -i | -n] [-hv] source target" >&2
    exit 64
  fi
done
exec "$REAL_MV" "$@"
STUB
  cat >"$BATS_TEST_TMPDIR/bin/cosign" <<'STUB'
#!/usr/bin/env bash
echo "cosign $*" >>"$BATS_TEST_TMPDIR/verifies"
[[ " $* " == *" --certificate-identity-regexp ^good$ "* ]] || { echo "no matching signature" >&2; exit 1; }
echo '[{"critical":{}}]'
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/flux" "$BATS_TEST_TMPDIR/bin/mv" "$BATS_TEST_TMPDIR/bin/cosign"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH
}

# verify_block <subject>...: give cluster p's OCIRepository a keyless cosign verify block, one identity per subject.
verify_block() {
  printf '  verify:\n    provider: cosign\n    matchOIDCIdentity:\n' >>"$fx/kubernetes/p/p.autark8s.yaml"
  for s; do
    printf "      - issuer: '^https://issuer$'\n        subject: '%s'\n" "$s" >>"$fx/kubernetes/p/p.autark8s.yaml"
  done
}

@test "platform_dir pulls the pinned release once into the cache, with BSD mv too" {
  platform_fixture
  run platform_dir p
  [ "$status" -eq 0 ]
  [ "$output" = "$(echo "$home"/cache/autark8s/kubernetes/abc*)" ]
  [ "$(cat "$output/cluster")" = pulled ]
  run platform_dir p
  [ "$status" -eq 0 ]
  [ "$(wc -l <"$BATS_TEST_TMPDIR/pulls")" -eq 1 ]
}

@test "platform_dir keeps the cache another run filled first, and leaves nothing of its own pull in it" {
  platform_fixture
  STUB_RACE=1 run platform_dir p
  [ "$status" -eq 0 ]
  [ "$output" = "$(echo "$home"/cache/autark8s/kubernetes/abc*)" ]
  [ "$(cat "$output/cluster")" = other ]
  [ "$(ls -A "$output")" = cluster ]
  [ "$(ls -A "$home/cache/autark8s/kubernetes")" = "${output##*/}" ]
}

@test "platform_dir verifies nothing when the file has no verify block" {
  platform_fixture
  run platform_dir p
  [ "$status" -eq 0 ]
  [ ! -e "$BATS_TEST_TMPDIR/verifies" ]
}

@test "platform_dir verifies the release with the file's identity before it pulls it, once" {
  platform_fixture
  verify_block '^good$'
  run platform_dir p
  [ "$status" -eq 0 ]
  [ "$output" = "$(echo "$home"/cache/autark8s/kubernetes/abc*)" ]
  [ "$(cat "$BATS_TEST_TMPDIR/verifies")" = 'cosign verify --certificate-oidc-issuer-regexp ^https://issuer$ --certificate-identity-regexp ^good$ registry.test/autark8s/kubernetes@sha256:abc' ]
  run platform_dir p
  [ "$status" -eq 0 ]
  [ "$(wc -l <"$BATS_TEST_TMPDIR/verifies")" -eq 1 ]
}

@test "platform_dir takes a release that any one of the file's identities signed" {
  platform_fixture
  verify_block '^bad$' '^good$'
  run platform_dir p
  [ "$status" -eq 0 ]
  [ "$(cat "$output/cluster")" = pulled ]
}

@test "platform_dir refuses a release no identity signed, and neither pulls nor caches it" {
  platform_fixture
  verify_block '^bad$'
  run platform_dir p
  [ "$status" -ne 0 ]
  [[ "$output" == *"registry.test/autark8s/kubernetes@sha256:abc has no valid signature"*"no matching signature"* ]]
  [ ! -e "$BATS_TEST_TMPDIR/pulls" ]
  [ ! -e "$home/cache/autark8s/kubernetes" ]
}

@test "platform_dir refuses a cached release that the file's verify block refuses" {
  platform_fixture
  cp "$fx/kubernetes/p/p.autark8s.yaml" "$BATS_TEST_TMPDIR/unverified"
  for cached in '' '^good$'; do
    cp "$BATS_TEST_TMPDIR/unverified" "$fx/kubernetes/p/p.autark8s.yaml"
    [[ -z $cached ]] || verify_block "$cached"
    run platform_dir p
    [ "$status" -eq 0 ]
    cp "$BATS_TEST_TMPDIR/unverified" "$fx/kubernetes/p/p.autark8s.yaml"
    verify_block '^bad$'
    run platform_dir p
    [ "$status" -ne 0 ]
    [[ "$output" == *"has no valid signature"*"no matching signature"* ]]
  done
}

@test "platform_dir verifies a cached release again for another address, issuer or insecure" {
  platform_fixture
  verify_block '^good$'
  cp "$fx/kubernetes/p/p.autark8s.yaml" "$BATS_TEST_TMPDIR/verified"
  run platform_dir p
  [ "$status" -eq 0 ]
  while IFS='|' read -r change want; do
    sed "$change" "$BATS_TEST_TMPDIR/verified" >"$fx/kubernetes/p/p.autark8s.yaml"
    rm "$BATS_TEST_TMPDIR/verifies"
    run platform_dir p
    [ "$status" -eq 0 ]
    [[ "$(cat "$BATS_TEST_TMPDIR/verifies")" == *"$want"* ]]
  done <<'EOF_CASES'
s/registry.test/other.test/| other.test/autark8s/kubernetes@sha256:abc
s/https:..issuer/https:\/\/other/| ^https://other$
s/^  ref:/  insecure: true\n  ref:/| --allow-insecure-registry
EOF_CASES
}

@test "platform_dir takes nothing from a cache folder named after the digest alone" {
  platform_fixture
  verify_block '^bad$'
  mkdir -p "$home/cache/autark8s/kubernetes/abc"
  run platform_dir p
  [ "$status" -ne 0 ]
  [[ "$output" == *"no matching signature"* ]]
}

@test "platform_dir refuses a verify block it cannot check" {
  platform_fixture
  printf '  verify:\n    provider: cosign\n    secretRef:\n      name: keys\n' >>"$fx/kubernetes/p/p.autark8s.yaml"
  run platform_dir p
  [ "$status" -ne 0 ]
  [[ "$output" == *"not keyless cosign"* ]]
  [ ! -e "$BATS_TEST_TMPDIR/pulls" ]
}

# ghcr_release <tag> <compare status> [<line's compare status>]: cluster p pins <tag> of oci://ghcr.io/o/r/kubernetes,
# verify block ^good$; the curl stub answers GitHub's compare of main with <tag> by <compare status>, and of the tag's
# release branch by <line's compare status> (diverged by default), or fails for "down".
ghcr_release() {
  platform_fixture
  printf 'kind: OCIRepository\nspec:\n  url: oci://ghcr.io/o/r/kubernetes\n  ref:\n    tag: %s\n    digest: sha256:abc\n' "$1" >"$fx/kubernetes/p/p.autark8s.yaml"
  verify_block '^good$'
  export STUB_COMPARE=$2 STUB_COMPARE_LINE=${3:-diverged}
  cat >"$BATS_TEST_TMPDIR/bin/curl" <<'STUB'
#!/usr/bin/env bash
echo "curl ${*: -1}" >>"$BATS_TEST_TMPDIR/asks"
status=$STUB_COMPARE
[[ ${*: -1} == */compare/release%2F* ]] && status=$STUB_COMPARE_LINE
[[ $status == down ]] && { echo "curl: (6) Could not resolve host" >&2; exit 6; }
printf '{"status":"%s","merge_base_commit":{"sha":"%s"}}\n' "$status" 0123456789abcdef0123456789abcdef01234567
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/curl"
}

@test "platform_dir binds a ghcr release's signature to the workflow run on its tag, at that tag's commit on main" {
  ghcr_release v1.2.3 behind
  run platform_dir p
  [ "$status" -eq 0 ]
  [ "$(cat "$BATS_TEST_TMPDIR/asks")" = 'curl https://api.github.com/repos/o/r/compare/main...v1.2.3?per_page=1' ]
  [ "$(cat "$BATS_TEST_TMPDIR/verifies")" = 'cosign verify --certificate-oidc-issuer-regexp ^https://issuer$ --certificate-identity-regexp ^good$ --certificate-github-workflow-repository o/r --certificate-github-workflow-ref refs/tags/v1.2.3 --certificate-github-workflow-sha 0123456789abcdef0123456789abcdef01234567 ghcr.io/o/r/kubernetes@sha256:abc' ]
}

@test "platform_dir asks for the commit of another tag of a cached ghcr release" {
  ghcr_release v1.2.3 behind
  run platform_dir p
  [ "$status" -eq 0 ]
  sed 's/tag: v1.2.3/tag: v1.2.4/' "$fx/kubernetes/p/p.autark8s.yaml" >"$BATS_TEST_TMPDIR/moved"
  cp "$BATS_TEST_TMPDIR/moved" "$fx/kubernetes/p/p.autark8s.yaml"
  run platform_dir p
  [ "$status" -eq 0 ]
  [[ "$(tail -n 1 "$BATS_TEST_TMPDIR/verifies")" == *" refs/tags/v1.2.4 "* ]]
}

@test "platform_dir takes a ghcr release tagged on main's tip" {
  ghcr_release v1.2.3-rc.1 identical
  run platform_dir p
  [ "$status" -eq 0 ]
}

@test "platform_dir takes a ghcr patch release tagged on its own line's release branch" {
  ghcr_release v1.2.3 diverged behind
  run platform_dir p
  [ "$status" -eq 0 ]
  [ "$(cat "$BATS_TEST_TMPDIR/asks")" = $'curl https://api.github.com/repos/o/r/compare/main...v1.2.3?per_page=1\ncurl https://api.github.com/repos/o/r/compare/release%2Fv1.2...v1.2.3?per_page=1' ]
  [[ "$(cat "$BATS_TEST_TMPDIR/verifies")" == *"--certificate-github-workflow-sha 0123456789abcdef0123456789abcdef01234567 "* ]]
}

@test "platform_dir refuses a ghcr release whose tag is on neither main nor its own line's release branch, and neither verifies nor pulls it" {
  for compare in diverged ahead down; do
    ghcr_release v1.2.3 "$compare"
    rm -f "$BATS_TEST_TMPDIR/verifies" "$BATS_TEST_TMPDIR/pulls"
    run platform_dir p
    [ "$status" -ne 0 ]
    [[ "$output" == *"must name a commit on main"* ]]
    [ ! -e "$BATS_TEST_TMPDIR/verifies" ]
    [ ! -e "$BATS_TEST_TMPDIR/pulls" ]
  done
}

@test "platform_dir refuses a ghcr release whose tag is not vX.Y.Z or vX.Y.Z-rc.N, without asking GitHub" {
  for tag in main v1 'v1.2.3/../x' v1.2.3-evil; do
    ghcr_release "$tag" behind
    rm -f "$BATS_TEST_TMPDIR/asks"
    run platform_dir p
    [ "$status" -ne 0 ]
    [[ "$output" == *"is not a release"* ]]
    [ ! -e "$BATS_TEST_TMPDIR/asks" ]
  done
}
