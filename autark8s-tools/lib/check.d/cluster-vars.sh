# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Each cluster's kubernetes/<cluster>/cluster-vars.yaml and lb-pools.yaml, and
# kubernetes/settings/observability-vars.yaml, match what autark8s-render-cluster-vars
# writes (its --check), for every cluster on Flux.
check_cluster_vars() {
  local cluster bad=0
  command -v autark8s-render-cluster-vars >/dev/null || return 0
  for cluster in $(flux_clusters); do
    [[ -f topology/clusters/$cluster.yaml ]] || continue
    autark8s-render-cluster-vars "$cluster" --check || bad=1
  done
  return "$bad"
}
