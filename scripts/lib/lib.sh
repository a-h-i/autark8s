# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Shared helpers for the repository scripts. Source this file; don't run it.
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

# project_root: print the project's absolute path: AUTARK8S_PROJECT, else the nearest
# folder from $PWD upward that holds autark8s.yaml, never above $HOME. Failure prints one
# line to stderr and returns 1: call it as root=$(project_root) || exit 1.
project_root() {
  local dir home
  if [[ -n ${AUTARK8S_PROJECT:-} ]]; then
    dir=$(cd -- "$AUTARK8S_PROJECT" 2>/dev/null && pwd -P)
    if [[ -n $dir && -f $dir/autark8s.yaml ]]; then
      printf '%s\n' "$dir"
      return 0
    fi
    printf 'AUTARK8S_PROJECT (%s) holds no autark8s.yaml\n' "$AUTARK8S_PROJECT" >&2
    return 1
  fi
  home=$(cd -- "${HOME:-}" 2>/dev/null && pwd -P) || home=
  if [[ -z ${HOME:-} || -z $home ]]; then
    printf 'HOME is not set to an existing folder: set it, or set AUTARK8S_PROJECT\n' >&2
    return 1
  fi
  dir=$(pwd -P)
  if [[ $dir != "$home" && $dir != "$home"/* ]]; then
    printf '%s is outside $HOME: run from inside your home folder, or set AUTARK8S_PROJECT\n' "$dir" >&2
    return 1
  fi
  while :; do
    if [[ -f $dir/autark8s.yaml ]]; then
      printf '%s\n' "$dir"
      return 0
    fi
    [[ $dir != "$home" && $dir != / ]] || break
    dir=$(dirname -- "$dir")
  done
  printf 'no autark8s.yaml in %s or any folder above it up to $HOME\n' "$(pwd -P)" >&2
  return 1
}

# cluster_layer_dir <cluster> <controllers|configs|apps>: the cluster's folder for one Flux layer, relative to the project root.
cluster_layer_dir() {
  local cluster=${1:?cluster_layer_dir: cluster name required}
  case ${2:?cluster_layer_dir: layer required} in
    controllers | configs | apps) printf 'kubernetes/%s/%s\n' "$cluster" "$2" ;;
    *)
      printf 'cluster_layer_dir: unknown layer %s (controllers, configs or apps)\n' "$2" >&2
      return 1
      ;;
  esac
}

# settings_dir: the folder of the settings every cluster shares, relative to the project root.
settings_dir() {
  echo kubernetes/settings
}

# flux_clusters: the clusters of the project in the current folder that Flux runs, one per line:
# those with a kubernetes/<cluster>/<cluster>.autark8s.yaml.
flux_clusters() {
  local d c
  for d in kubernetes/*/; do
    c=${d%/}
    c=${c##*/}
    [[ -f kubernetes/$c/$c.autark8s.yaml ]] && printf '%s\n' "$c"
  done
  return 0
}

# platform_dir: the folder that holds the platform's Kubernetes files, $AUTARK8S_PLATFORM.
platform_dir() {
  [[ -n ${AUTARK8S_PLATFORM:-} ]] || die "AUTARK8S_PLATFORM is not set: set it to the platform's kubernetes folder"
  [[ -d $AUTARK8S_PLATFORM/cluster ]] || die "AUTARK8S_PLATFORM ($AUTARK8S_PLATFORM) is not the platform's kubernetes folder: it has no cluster/"
  (cd -- "$AUTARK8S_PLATFORM" && pwd -P)
}

# compose_cluster <dir>: lay out in the empty folder <dir> the tree Flux builds the project's clusters
# from: the project's kubernetes/ folder, with the platform's files (platform_dir) as kubernetes/autark8s/.
compose_cluster() {
  local out=${1:?compose_cluster: folder required}
  local root platform
  root=${REPO_ROOT:-$(project_root)} || return 1
  platform=$(platform_dir) || return 1
  mkdir -p -- "$out/kubernetes/autark8s" || return 1
  cp -R -- "$root/kubernetes/." "$out/kubernetes/" || return 1
  cp -R -- "$platform/." "$out/kubernetes/autark8s/"
}

# Put the project's pinned tools (its mise.toml) first on PATH; with no project, tools come from PATH as they are.
if command -v mise >/dev/null 2>&1 && _project=$(project_root 2>/dev/null) && [[ -f $_project/mise.toml ]]; then
  eval "$(mise -C "$_project" env -s bash 2>/dev/null)" || true
fi
unset _project

# topo <cluster> <yq-expr>: evaluate the expression against
# topology/clusters/<cluster>.yaml. Fails when the expression matches nothing.
topo() {
  local cluster=${1:?topo: cluster name required}
  local expr=${2:?topo: yq expression required}
  local file root
  root=$(project_root) || return 1
  file=$root/topology/clusters/$cluster.yaml
  [[ -f $file ]] || die "no topology for cluster $cluster: $file"
  yq -e "$expr" "$file"
}

# The network rules for Ansible. The topology module (tofu/modules/topology) is
# the authority; the network-agreement check compares the two.

# node_ip <cluster> <node>: the node's address, 10.32.<id>.<ip_last_octet>.
node_ip() {
  local cluster=${1:?node_ip: cluster name required} node=${2:?node_ip: node name required} octet
  octet=$(N=$node topo "$cluster" '[.node_pools[].nodes | to_entries[] | select(.key == strenv(N)) | .value.ip_last_octet] | .[0]' 2>/dev/null) \
    || die "no node $node in cluster $cluster"
  echo "$(topo "$cluster" '"10.32.\(.id)"').$octet"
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
  local cluster=${1:?cluster_vswitch_file: cluster name required} f files=() root
  root=$(project_root) || return 1
  topo "$cluster" '.name' >/dev/null || return 1
  for f in "$root"/topology/vswitches/*.yaml; do
    [[ -e $f ]] || continue
    C=$cluster yq -e '(.clusters // {}) | has(strenv(C))' "$f" >/dev/null 2>&1 && files+=("$f")
  done
  ((${#files[@]} <= 1)) || die "cluster $cluster is in more than one vSwitch file: ${files[*]##*/}"
  ((${#files[@]} == 1)) || return 0
  echo "${files[0]}"
}

# cluster_vlan <cluster>: the VLAN of the vSwitch file that lists the cluster, or nothing when none does.
cluster_vlan() {
  local cluster=${1:?cluster_vlan: cluster name required} file f vlan root
  root=$(project_root) || return 1
  file=$(cluster_vswitch_file "$cluster") || return 1
  [[ -n $file ]] || return 0
  vlan=$(yq '.vlan // ""' "$file")
  [[ -n $vlan ]] || die "cluster $cluster is on vSwitch $(yq '.name' "$file"), which has no vlan"
  for f in "$root"/topology/vswitches/*.yaml; do
    [[ $f == "$file" || $(yq '.vlan // ""' "$f") != "$vlan" ]] || die "more than one vSwitch file has the vlan $vlan: ${file##*/} ${f##*/}"
  done
  echo "$vlan"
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
