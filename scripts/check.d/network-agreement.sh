# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The bash rules in autark8s-tools/lib/lib.sh, the CLI inventory, and the cluster-vars.yaml
# the autark8s CLI renders, derive the same network as the topology module, which is the authority:
# every cluster's node network, bridge, VLAN and MTU, each VM's address and every control plane's way-out address. The module runs through the test-only
# root tofu/tests/network over the topology/ of the fixture project, fixture-projects/forgejo, or of
# the checked tree itself when it has no such folder. Passes when there is no cluster.

# network_module_lines <work dir>: the module's lines, from tofu/tests/network.
network_module_lines() {
  local work=$1 root=$REPO_ROOT/tofu/tests/network out
  if ! out=$(TF_DATA_DIR=$work/tf tofu -chdir="$root" init -backend=false -input=false -no-color 2>&1 \
    && TF_DATA_DIR=$work/tf tofu -chdir="$root" apply -auto-approve -input=false -no-color \
      -state="$work/state" -var "topology_dir=$PWD/topology" 2>&1); then
    echo "tofu/tests/network: the topology module failed" >&2
    sed 's/^/  /' <<<"$out" >&2
    return 1
  fi
  TF_DATA_DIR=$work/tf tofu -chdir="$root" output -no-color -state="$work/state" -json clusters | yq -p json '
    to_entries[] | .key as $c | .value as $v | (
      "cluster " + $c + " cidr " + $v.cidr,
      "cluster " + $c + " bridge " + $v.bridge,
      "cluster " + $c + " vlan " + (($v.vlan // "none") | tostring),
      "cluster " + $c + " mtu " + ($v.mtu | tostring),
      ($v.vms | to_entries[] | "node " + $c + " " + .key + " ip " + .value.ip),
      ($v.vms | to_entries[] | select(.value.role == "controlplane") | "controlplane_out " + $c + " " + .value.host + " " + .value.out_ip)
    )'
}

# network_lib_lines: the same lines from the lib.sh functions, in a subshell
# that sources the checked tree's lib.sh. A function that fails gives FAILED.
network_lib_lines() (
  source "$REPO_ROOT/autark8s-tools/lib/lib.sh" || exit 1
  export AUTARK8S_PROJECT=$PWD
  # value <function> <args>...: the function's output, or FAILED with its message on stderr.
  value() {
    local v
    if v=$("$@" 2>&1); then
      echo "$v"
    else
      echo "autark8s-tools/lib/lib.sh: $* failed: $v" >&2
      echo FAILED
    fi
  }
  for f in topology/clusters/*.yaml; do
    c=${f##*/}
    c=${c%.yaml}
    echo "cluster $c bridge $(value cluster_bridge "$c")"
    vlan=$(value cluster_vlan "$c")
    echo "cluster $c vlan ${vlan:-none}"
    echo "cluster $c mtu $(value node_mtu)"
    cps=" $(value controlplanes "$c" | xargs) "
    while read -r vm host <&3; do
      echo "node $c $vm ip $(value node_ip "$c" "$vm")"
      [[ $cps != *" $vm "* ]] || echo "controlplane_out $c $host $(value node_out_ip "$c" "$vm")"
    done 3< <(yq '.node_pools[].nodes | to_entries[] | .key + " " + .value.host' "$f")
  done
)

# network_rendered_lines: each cluster's node network in the cluster-vars.yaml it has.
network_rendered_lines() {
  local f
  for f in kubernetes/*/cluster-vars.yaml; do
    [[ ! -f $f ]] || yq '"cluster " + .data.CLUSTER_NAME + " cidr " + .data.NODE_CIDR' "$f"
  done
}

# network_inventory_lines projects the CLI's public hosts.yaml without loading project variables.
network_inventory_lines() {
  local out
  # shellcheck source=../capture-inventory.sh
  source "$REPO_ROOT/scripts/capture-inventory.sh" || return 1
  out=$(capture_inventory "$AUTARK8S" "$PWD") || return 1
  [[ -n $out ]] || return 1
  yq -e '
    .hosts.hosts | to_entries[] | .key as $h | .value.clusters[] | . as $c | (
      "cluster " + .name + " bridge " + .bridge,
      "cluster " + .name + " vlan " + ((.vlan // "none") | tostring),
      "cluster " + .name + " mtu " + (.mtu | tostring),
      (.controlplanes[] | "controlplane_out " + $c.name + " " + $h + " " + .out_ip)
    )' <<<"$out"
}

# network_differ <name> <module lines> <other lines>: prints the lines that differ.
network_differ() {
  local name=$1 module=$2 other=$3
  [[ $module != "$other" ]] || return 1
  echo "$name disagrees with the topology module (tofu/modules/topology):"
  comm -23 <(echo "$module") <(echo "$other") | sed 's/^/  module: /'
  comm -13 <(echo "$module") <(echo "$other") | sed "s|^|  $name: |"
}

check_network_agreement() {
  set -o pipefail
  local work module lib rendered inventory bad=0
  [[ ! -d fixture-projects/forgejo/topology ]] || cd fixture-projects/forgejo || return 1
  compgen -G 'topology/clusters/*.yaml' >/dev/null || return 0
  work=$(mktemp -d) || return 1
  if ! module=$(network_module_lines "$work"); then
    rm -rf -- "$work"
    return 1
  fi
  rm -rf -- "$work"
  module=$(sort -u <<<"$module")
  lib=$(network_lib_lines | sort -u) || bad=1
  if ! inventory=$(network_inventory_lines) || [[ -z $inventory ]]; then
    echo "hosts.yaml: cannot read the generated inventory" >&2
    return 1
  fi
  inventory=$(sort -u <<<"$inventory") || return 1
  network_differ autark8s-tools/lib/lib.sh "$(grep -vE '^cluster [^ ]+ cidr ' <<<"$module")" "$lib" && bad=1
  rendered=$(network_rendered_lines | sort -u)
  [[ -z $rendered ]] || { network_differ cluster-vars.yaml "$(grep -E '^cluster [^ ]+ cidr ' <<<"$module")" "$rendered" && bad=1; }
  network_differ hosts.yaml "$(grep -E '^(cluster [^ ]+ (bridge|vlan|mtu)|controlplane_out) ' <<<"$module")" "$inventory" && bad=1
  return "$bad"
}
