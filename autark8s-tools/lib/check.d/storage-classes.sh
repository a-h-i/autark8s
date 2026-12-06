# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Each cluster's kubernetes/infrastructure/controllers/<cluster>/topolvm/ matches
# its topology (autark8s-render-storage --check), and its kustomization.yaml lists
# the rendered files: storage-classes.yaml under resources and
# topolvm-nodes-patch.yaml under patches. Checked for every cluster on Flux
# (kubernetes/clusters/<cluster>/ exists), so one with data disks and no topolvm
# folder fails, and for every cluster that has the folder.
check_storage_classes() {
  local f d cluster clusters=() bad=0
  command -v autark8s-render-storage >/dev/null || return 0
  for f in topology/clusters/*.yaml; do
    [[ -f $f ]] || continue
    cluster=${f##*/}
    cluster=${cluster%.yaml}
    if [[ -d kubernetes/clusters/$cluster || -d kubernetes/infrastructure/controllers/$cluster/topolvm ]]; then
      clusters+=("$cluster")
    fi
  done
  for cluster in "${clusters[@]}"; do
    d=kubernetes/infrastructure/controllers/$cluster/topolvm
    autark8s-render-storage "$cluster" --check || bad=1
    [[ -f $d/storage-classes.yaml ]] || continue
    yq -e '.resources[] | select(. == "storage-classes.yaml")' "$d/kustomization.yaml" >/dev/null 2>&1 \
      || {
        echo "$d/kustomization.yaml doesn't list storage-classes.yaml under resources"
        bad=1
      }
    yq -e '.patches[] | select(.path == "topolvm-nodes-patch.yaml")' "$d/kustomization.yaml" >/dev/null 2>&1 \
      || {
        echo "$d/kustomization.yaml doesn't list topolvm-nodes-patch.yaml under patches"
        bad=1
      }
  done
  return "$bad"
}
