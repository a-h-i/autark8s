# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Each cluster's kubernetes/infrastructure/controllers/<cluster>/cilium/values.yaml
# sets cluster.name and cluster.id to its topology's name and id. The
# values are literal, because autark8s-cluster-bootstrap installs Cilium from
# the same files Flux applies. A cluster without the file is skipped.
check_cilium_cluster() {
  local f cluster values want got bad=0
  for f in topology/clusters/*.yaml; do
    [[ -f $f ]] || continue
    cluster=${f##*/}
    cluster=${cluster%.yaml}
    values=kubernetes/infrastructure/controllers/$cluster/cilium/values.yaml
    [[ -f $values ]] || continue
    want=$(yq '.name + " " + (.id | tostring)' "$f")
    got=$(yq '(.cluster.name // "") + " " + (.cluster.id // "" | tostring)' "$values")
    if [[ $got != "$want" ]]; then
      echo "$values: cluster.name and cluster.id are \"$got\", but topology says \"$want\""
      bad=1
    fi
  done
  return "$bad"
}
