# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Each cluster on Flux (a kubernetes/<cluster>/<cluster>.autark8s.yaml) gets
# its load-balancer pools right:
#   - its cluster folder builds one lb-pools ResourceSetInputProvider per
#     address block of its vSwitch file;
#   - the Flux Operator version the platform's cluster/ installs is the version of
#     the flux-operator CLI that mise.toml pins, which renders ResourceSets offline.
# A cluster whose configs build the ResourceSet lb-pools also gets:
#   - a CiliumL2AnnouncementPolicy in its configs and l2announcements on in its
#     Cilium values (the platform's merged with the cluster's);
#   - `flux-operator build rset` renders one pool per block, with the block as its
#     cidr, and the pools pass kubeconform;
#   - each pool's serviceSelector labels are on the EnvoyProxy's Service, both
#     read from rendered output.
# A cluster with no block is never rendered: the CLI fails on an empty input.
check_lb_pools() {
  local c built want got operator cli bad=0 blocks work tree
  work=$(mktemp -d) || return 1
  trap 'rm -rf -- "$work"' RETURN
  cli=$(flux-operator version --client 2>/dev/null | sed -n 's/^client: //p')
  for c in $(flux_clusters); do
    [[ -f topology/clusters/$c.yaml && -f kubernetes/$c/kustomization.yaml ]] || continue
    tree=$(cluster_tree "$c") || continue # the kustomize check reports it
    if ! built=$(kustomize build "$tree/kubernetes/$c" 2>&1); then
      echo "$c: kubernetes/$c does not build"
      sed 's/^/  /' <<<"$built"
      bad=1
      continue
    fi
    blocks=$(lb_pools_blocks "$c") || {
      echo "$c: cannot read its address blocks"
      bad=1
      continue
    }
    want=$([[ -z $blocks ]] && echo 0 || wc -l <<<"$blocks" | tr -d ' ')
    got=$(yq -N 'select(.kind == "ResourceSetInputProvider" and .metadata.labels["autark8s.org/resourceset"] == "lb-pools") | .metadata.name' <<<"$built" | grep -c . || true)
    if ((got != want)); then
      echo "$c: kubernetes/$c builds $got lb-pools providers, but topology has $want address blocks"
      bad=1
    fi
    operator=$(kustomize build "$tree/kubernetes/autark8s/cluster" 2>/dev/null \
      | yq -N 'select(.kind == "ResourceSet" and .metadata.name == "flux-operator") | .spec.inputs[0].version')
    if [[ $operator != "$cli" ]]; then
      echo "$c: the Flux Operator is ${operator:-missing} in the platform's cluster/, but mise.toml pins the CLI that renders its ResourceSets at $cli"
      bad=1
    fi
    ((want > 0)) || continue
    lb_pools_overlay "$c" "$blocks" "$built" "$work" "$tree" || bad=1
  done
  return "$bad"
}

# lb_pools_blocks <cluster>: its address blocks as sorted ip/prefix lines.
lb_pools_blocks() {
  (
    # shellcheck source=../lib.sh
    source "$CHECK_HOME/lib/lib.sh" || exit 1
    cluster_addresses "$1" | while IFS= read -r block; do
      yq -p json '.ip + "/" + (.prefix | tostring)' <<<"$block"
    done | sort
  )
}

# lb_pools_overlay <cluster> <blocks> <cluster folder build> <work dir> <tree>: the checks on the
# cluster's configs, when it builds the ResourceSet lb-pools; prints each problem.
lb_pools_overlay() {
  local c=$1 blocks=$2 cluster_built=$3 work=$4 tree=$5 configs built rset providers out merged pools got
  local crds='https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json'
  configs=kubernetes/$c/configs
  [[ -f $configs/kustomization.yaml ]] || return 0
  built=$(kustomize build "$tree/$configs" 2>/dev/null) || return 0
  rset=$work/rset.yaml
  yq 'select(.kind == "ResourceSet" and .metadata.name == "lb-pools")' <<<"$built" >"$rset"
  [[ -s $rset ]] || return 0
  providers=$work/providers.yaml
  yq 'select(.kind == "ResourceSetInputProvider" and .metadata.labels["autark8s.org/resourceset"] == "lb-pools")' <<<"$cluster_built" >"$providers"

  local bad=0
  if [[ -z $(yq 'select(.kind == "CiliumL2AnnouncementPolicy")' <<<"$built") ]]; then
    echo "$c: $configs builds no CiliumL2AnnouncementPolicy"
    bad=1
  fi
  merged=$(yq ea '. as $i ireduce ({}; . * $i)' \
    "$tree/kubernetes/autark8s/controllers/cilium/values.yaml" \
    "kubernetes/$c/controllers/cilium/values.yaml" 2>/dev/null \
    || yq '.' "$tree/kubernetes/autark8s/controllers/cilium/values.yaml")
  if [[ $(yq '.l2announcements.enabled // false' <<<"$merged") != true ]]; then
    echo "$c: the Cilium values (the platform's and $c's) don't set l2announcements.enabled: true"
    bad=1
  fi

  if ! out=$(flux-operator build rset -f "$rset" --inputs-from-provider "$providers" 2>&1); then
    echo "$c: flux-operator build rset failed for the ResourceSet lb-pools"
    sed 's/^/  /' <<<"$out"
    return 1
  fi
  pools=$(yq 'select(.kind == "CiliumLoadBalancerIPPool")' <<<"$out")
  got=$(yq -N '.spec.blocks[].cidr' <<<"$pools" | sort)
  if [[ $got != "$blocks" ]]; then
    echo "$c: the pools' cidrs differ from the address blocks"
    echo "  topology: ${blocks//$'\n'/ }"
    echo "  pools:    ${got//$'\n'/ }"
    bad=1
  fi
  if ! out=$(kubeconform -strict -summary -skip CustomResourceDefinition \
    -schema-location default -schema-location "$crds" - <<<"$out" 2>&1); then
    echo "$c: the rendered pools fail kubeconform"
    sed 's/^/  /' <<<"$out"
    bad=1
  fi

  local proxies pool pair key value
  while IFS= read -r pool; do
    [[ -n $pool ]] || continue
    echo "$c: pool $pool has no serviceSelector.matchLabels"
    bad=1
  done < <(yq -N 'select((.spec.serviceSelector.matchLabels // {} | length) == 0) | .metadata.name' <<<"$pools")
  proxies=$(yq 'select(.kind == "EnvoyProxy") | .spec.provider.kubernetes.envoyService.labels // {}' <<<"$built")
  while IFS=$'\t' read -r pool pair; do
    [[ -n $pool ]] || continue
    key=${pair%%=*}
    value=${pair#*=}
    if [[ -z $(K=$key V=$value yq -N 'if (.[strenv(K)] // "") == strenv(V) then "found" else "" end' <<<"$proxies") ]]; then
      echo "$c: pool $pool selects Services labelled $key=$value, but no EnvoyProxy in $configs labels its Service with it"
      bad=1
    fi
  done < <(yq -N '.metadata.name as $n | .spec.serviceSelector.matchLabels | to_entries | .[] | $n + "\t" + .key + "=" + .value' <<<"$pools")
  return "$bad"
}
