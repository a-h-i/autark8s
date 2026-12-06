# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Each cluster's kubernetes/clusters/<cluster>/cluster-vars.yaml matches its
# topology (autark8s-render-cluster-vars --check). Clusters without a
# kubernetes/clusters/<cluster>/ folder aren't on Flux and are skipped.
check_cluster_vars() {
  local f cluster bad=0
  command -v autark8s-render-cluster-vars >/dev/null || return 0
  for f in topology/clusters/*.yaml; do
    [[ -f $f ]] || continue
    cluster=${f##*/}
    cluster=${cluster%.yaml}
    [[ -d kubernetes/clusters/$cluster ]] || continue
    autark8s-render-cluster-vars "$cluster" --check || bad=1
  done
  return "$bad"
}
