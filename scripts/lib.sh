# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Shared helpers for the scripts in scripts/. Source this file; don't run it.
# It sets no shell options: each script sets its own.

# The scripts need bash 5 or later. macOS's /bin/bash is 3.2; Homebrew's is
# current, and `brew shellenv` puts it first on PATH. This test parses in
# bash 3.2, so it refuses there with a message rather than a syntax error.
if [ -z "${BASH_VERSINFO-}" ] || [ "${BASH_VERSINFO[0]}" -lt 5 ]; then
  printf 'the scripts need bash 5 or later, and this is bash %s: install bash 5: brew install bash, and put it first on PATH\n' "${BASH_VERSION-?}" >&2
  exit 1
fi

# die <msg>: print the message to stderr and exit 1.
die() {
  printf '%s\n' "$*" >&2
  exit 1
}

# repo_root: print the absolute path of the repo (the directory above scripts/).
repo_root() {
  (cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)
}

# Put this repo's pinned tools (mise.toml) first on PATH. mise shims pick a
# version from the current directory, and scripts may run from elsewhere, such
# as a test fixture. Where mise or mise.toml is absent (a fixture copy of
# scripts/), tools come from PATH as they are: there, `mise env` would remove
# the tool directories that a parent `mise exec` or bats put on PATH.
if command -v mise >/dev/null 2>&1 && [[ -f $(repo_root)/mise.toml ]]; then
  eval "$(mise -C "$(repo_root)" env -s bash 2>/dev/null)" || true
fi

# topo <cluster> <yq-expr>: evaluate the expression against
# topology/clusters/<cluster>.yaml. Fails when the expression matches nothing.
topo() {
  local cluster=${1:?topo: cluster name required}
  local expr=${2:?topo: yq expression required}
  local file
  file=$(repo_root)/topology/clusters/$cluster.yaml
  [[ -f $file ]] || die "no topology for cluster $cluster: $file"
  yq -e "$expr" "$file"
}

# The network rules for Ansible. The topology module (tofu/modules/topology) is
# the authority; the network-agreement check compares the two.

# node_cidr <cluster>: the cluster's node network, 10.32.<id>.0/24.
node_cidr() {
  topo "$1" '"10.32.\(.id).0/24"'
}

# node_ip <cluster> <node>: the node's address, 10.32.<id>.<ip_last_octet>.
node_ip() {
  local cluster=${1:?node_ip: cluster name required} node=${2:?node_ip: node name required} octet
  octet=$(N=$node topo "$cluster" '[.node_pools[].nodes | to_entries[] | select(.key == strenv(N)) | .value.ip_last_octet] | .[0]' 2>/dev/null) ||
    die "no node $node in cluster $cluster"
  echo "$(topo "$cluster" '"10.32.\(.id)"').$octet"
}

# first_controlplane <cluster>: the name of the first control plane by name.
first_controlplane() {
  topo "$1" '[.node_pools[] | select(.role == "controlplane") | .nodes | keys | .[]] | sort | .[0]'
}

# first_controlplane_ip <cluster>: the node address of the first control plane by name.
first_controlplane_ip() {
  local name
  name=$(first_controlplane "$1") || return 1
  node_ip "$1" "$name"
}

# first_controlplane_out_ip <cluster>: the way-out address of the first control plane by name, 10.33.<id>.<ip_last_octet>.
first_controlplane_out_ip() {
  local ip
  ip=$(first_controlplane_ip "$1") || return 1
  echo "10.33.${ip#10.32.}"
}

# cluster_vswitch_file <cluster>: the path of the vSwitch file that lists the cluster, or nothing when none does.
cluster_vswitch_file() {
  local cluster=${1:?cluster_vswitch_file: cluster name required} f files=()
  topo "$cluster" '.name' >/dev/null || return 1
  for f in "$(repo_root)"/topology/vswitches/*.yaml; do
    [[ -e $f ]] || continue
    C=$cluster yq -e '(.clusters // {}) | has(strenv(C))' "$f" >/dev/null 2>&1 && files+=("$f")
  done
  ((${#files[@]} <= 1)) || die "cluster $cluster is in more than one vSwitch file: ${files[*]##*/}"
  ((${#files[@]} == 1)) || return 0
  echo "${files[0]}"
}

# cluster_vlan <cluster>: the VLAN of the vSwitch file that lists the cluster, or nothing when none does.
cluster_vlan() {
  local cluster=${1:?cluster_vlan: cluster name required} file f vlan
  file=$(cluster_vswitch_file "$cluster") || return 1
  [[ -n $file ]] || return 0
  vlan=$(yq '.vlan // ""' "$file")
  [[ -n $vlan ]] || die "cluster $cluster is on vSwitch $(yq '.name' "$file"), which has no vlan"
  for f in "$(repo_root)"/topology/vswitches/*.yaml; do
    [[ $f == "$file" || $(yq '.vlan // ""' "$f") != "$vlan" ]] || die "more than one vSwitch file has the vlan $vlan: ${file##*/} ${f##*/}"
  done
  echo "$vlan"
}

# cluster_addresses <cluster>: the cluster's address blocks in its vSwitch file, one JSON object per line, in file order.
cluster_addresses() {
  local cluster=${1:?cluster_addresses: cluster name required} file
  file=$(cluster_vswitch_file "$cluster") || return 1
  [[ -n $file ]] || return 0
  C=$cluster yq -o=json -I=0 '.clusters[strenv(C)].addresses[]' "$file"
}

# cluster_bridge <cluster>: the host bridge the cluster's VMs attach to: br-vlan<vlan> on a vSwitch, else br-local-<id>.
cluster_bridge() {
  local vlan
  vlan=$(cluster_vlan "$1") || return 1
  if [[ -n $vlan ]]; then
    echo "br-vlan$vlan"
  else
    topo "$1" '"br-local-\(.id)"'
  fi
}

# node_mtu: the MTU of every node network, its bridges and their VLANs.
node_mtu() {
  echo 1400
}
