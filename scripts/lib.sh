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

# runtime_dir <cluster>: create $XDG_RUNTIME_DIR/autark8s/<cluster> with mode 0700
# and print it. Decrypted credentials live only here, so it refuses anything
# that isn't in memory: tmpfs on Linux, a RAM disk on macOS, which
# has no tmpfs (scripts/ramdisk; design/secrets.md).
runtime_dir() {
  local cluster=${1:?runtime_dir: cluster name required}
  [[ -n ${XDG_RUNTIME_DIR:-} ]] || die "XDG_RUNTIME_DIR is not set"
  if [[ $(uname -s 2>/dev/null) == Darwin ]]; then
    on_ram_disk "$XDG_RUNTIME_DIR" \
      || die "XDG_RUNTIME_DIR ($XDG_RUNTIME_DIR) is not on a RAM disk: make one with scripts/ramdisk, and set XDG_RUNTIME_DIR to the folder it prints (design/secrets.md)"
  else
    command -v findmnt >/dev/null 2>&1 \
      || die "cannot tell whether XDG_RUNTIME_DIR ($XDG_RUNTIME_DIR) is on tmpfs: no findmnt (util-linux). Decrypted credentials live only in memory (design/secrets.md)"
    local fstype
    fstype=$(findmnt -no FSTYPE --target "$XDG_RUNTIME_DIR" 2>/dev/null) || true
    [[ $fstype == tmpfs ]] || die "XDG_RUNTIME_DIR ($XDG_RUNTIME_DIR) is not on tmpfs"
  fi
  local dir=$XDG_RUNTIME_DIR/autark8s/$cluster
  (umask 077 && mkdir -p -- "$dir") || die "cannot create $dir"
  # The -- goes before the mode: BSD chmod reads one after it as a path.
  chmod -- 0700 "$XDG_RUNTIME_DIR/autark8s" "$dir" || die "cannot set mode 0700 on $dir"
  printf '%s\n' "$dir"
}

# on_ram_disk <path>: the path is on a disk attached from ram:// (macOS;
# scripts/ramdisk attaches it with diskutil). df names the path's device; `hdiutil info` lists each attached
# image's image-path, then its devices.
on_ram_disk() {
  local dev
  dev=$(df -P -- "$1" 2>/dev/null | awk 'NR == 2 {print $1}') || return 1
  [[ $dev == /dev/disk* ]] || return 1
  hdiutil info 2>/dev/null | awk -v dev="$dev" -v whole="${dev%s[0-9]*}" '
    /^=+$/ { ram = 0 }
    $1 == "image-path" { ram = ($3 ~ /^ram:\/\//) }
    ram && ($1 == dev || $1 == whole) { found = 1 }
    END { exit !found }'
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
  octet=$(N=$node topo "$cluster" '[.node_pools[].nodes | to_entries[] | select(.key == strenv(N)) | .value.ip_last_octet] | .[0]' 2>/dev/null) \
    || die "no node $node in cluster $cluster"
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

# controlplanes <cluster>: the names of the cluster's control planes, sorted, one per line.
controlplanes() {
  topo "$1" '[.node_pools[] | select(.role == "controlplane") | .nodes | keys | .[]] | sort | .[]'
}

# node_out_ip <cluster> <node>: the node's way-out address, 10.33.<id>.<ip_last_octet>.
node_out_ip() {
  local ip
  ip=$(node_ip "$1" "$2") || return 1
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

# Downloaded schemas are cached in .cache/kubeconform (or $KUBECONFORM_CACHE), so a later
# run needs no network: delete the folder to fetch them again.

# kubeconform_manifests: validate the manifests on stdin with `kubeconform -strict`.
# Kubernetes' own kinds are checked against the Kubernetes schemas and every other
# kind against the CRDs catalog, each in its own run: kubeconform caches only the
# schemas it finds, so trying both sources for every kind would go online on every
# run. No CustomResourceDefinition is checked (the API server validates those). A kind
# without a schema fails.
kubeconform_manifests() {
  local cache=${KUBECONFORM_CACHE:-$(repo_root)/.cache/kubeconform}
  local builtin='^(v1|(apps|batch|policy|autoscaling|(admissionregistration|apiextensions|apiregistration|authentication|authorization|certificates|coordination|discovery|events|networking|node|scheduling|storage|rbac.authorization|flowcontrol.apiserver)\.k8s\.io)/.+)$'
  local k8s="https://raw.githubusercontent.com/yannh/kubernetes-json-schema/master/{{.NormalizedKubernetesVersion}}-standalone{{.StrictSuffix}}/{{.ResourceKind}}{{.KindSuffix}}.json"
  local crds="https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json"
  local manifests part bad=0
  mkdir -p -- "$cache" || return 1
  manifests=$(cat)
  part=$(B=$builtin yq 'select(.apiVersion | test(strenv(B)))' <<<"$manifests") || return 1
  if [[ -n $part ]]; then
    kubeconform -strict -summary -skip CustomResourceDefinition -cache "$cache" -schema-location "$k8s" - <<<"$part" || bad=1
  fi
  part=$(B=$builtin yq 'select(.apiVersion | test(strenv(B)) | not)' <<<"$manifests") || return 1
  if [[ -n $part ]]; then
    kubeconform -strict -summary -skip CustomResourceDefinition -cache "$cache" -schema-location "$crds" - <<<"$part" || bad=1
  fi
  return "$bad"
}
