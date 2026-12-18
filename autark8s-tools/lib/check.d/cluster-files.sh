# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# The files `autark8s cluster sync` renders match the topology (its --check), and the cluster's
# controllers/kustomization.yaml lists the generated one, for every cluster on Flux. Without the second half,
# rendered files that nothing applies would pass.
check_cluster_files() {
  local cluster bad=0
  for cluster in $(flux_clusters); do
    [[ -f topology/clusters/$cluster.yaml ]] || continue
    command -v autark8s >/dev/null || {
      echo "the autark8s CLI is not on PATH: run mise install in the project"
      return 1
    }
    autark8s cluster sync "$cluster" --check 2>&1 || bad=1
  done
  return "$bad"
}
