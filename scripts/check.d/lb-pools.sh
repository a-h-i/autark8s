# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Each cluster on Flux (a kubernetes/clusters/<cluster>/kustomization.yaml) gets
# its load-balancer pools right:
#   - its cluster folder builds one lb-pools ResourceSetInputProvider per
#     address block of its vSwitch file;
#   - the Flux Operator version it installs is the version of the flux-operator
#     CLI that mise.toml pins, which renders ResourceSets offline.
check_lb_pools() {
  local f c built want got operator cli bad=0
  cli=$(flux-operator version --client 2>/dev/null | sed -n 's/^client: //p')
  for f in topology/clusters/*.yaml; do
    [[ -f $f ]] || continue
    c=${f##*/}
    c=${c%.yaml}
    [[ -f kubernetes/clusters/$c/kustomization.yaml ]] || continue
    if ! built=$(kustomize build "kubernetes/clusters/$c" 2>&1); then
      echo "$c: kubernetes/clusters/$c does not build"
      sed 's/^/  /' <<<"$built"
      bad=1
      continue
    fi
    want=$(lb_pools_blocks "$c") || {
      echo "$c: cannot read its address blocks"
      bad=1
      continue
    }
    got=$(yq -N 'select(.kind == "ResourceSetInputProvider" and .metadata.labels["autark8s.org/resourceset"] == "lb-pools") | .metadata.name' <<<"$built" | grep -c . || true)
    if ((got != want)); then
      echo "$c: kubernetes/clusters/$c builds $got lb-pools providers, but topology has $want address blocks"
      bad=1
    fi
    operator=$(yq -N 'select(.kind == "ResourceSet" and .metadata.name == "flux-operator") | .spec.inputs[0].version' <<<"$built")
    if [[ $operator != "$cli" ]]; then
      echo "$c: the Flux Operator is ${operator:-missing} in kubernetes/clusters/$c, but mise.toml pins the CLI that renders its ResourceSets at $cli"
      bad=1
    fi
  done
  return "$bad"
}

# lb_pools_blocks <cluster>: the number of address blocks in its vSwitch file.
lb_pools_blocks() {
  (
    source "$PWD/scripts/lib.sh" || exit 1
    cluster_addresses "$1" | grep -c . || true
  )
}
