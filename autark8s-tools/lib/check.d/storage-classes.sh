# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Each cluster's kubernetes/<cluster>/controllers/topolvm/ matches its topology
# (autark8s-render-storage --check), and the cluster's controllers/kustomization.yaml lists the
# rendered files: topolvm/storage-classes.yaml under resources and topolvm/topolvm-nodes-patch.yaml
# under patches. Checked for every cluster on Flux, so one with data disks and no topolvm folder
# fails, and for every cluster that has the folder.
check_storage_classes() {
  local f d list cluster clusters=() bad=0
  command -v autark8s-render-storage >/dev/null || return 0
  for f in topology/clusters/*.yaml; do
    [[ -f $f ]] || continue
    cluster=${f##*/}
    cluster=${cluster%.yaml}
    if [[ -f kubernetes/$cluster/$cluster.autark8s.yaml || -d kubernetes/$cluster/controllers/topolvm ]]; then
      clusters+=("$cluster")
    fi
  done
  for cluster in ${clusters[@]+"${clusters[@]}"}; do
    d=kubernetes/$cluster/controllers/topolvm
    list=kubernetes/$cluster/controllers/kustomization.yaml
    autark8s-render-storage "$cluster" --check || bad=1
    [[ -f $d/storage-classes.yaml ]] || continue
    yq -e '.resources[] | select(. == "topolvm/storage-classes.yaml")' "$list" >/dev/null 2>&1 \
      || {
        echo "$list doesn't list topolvm/storage-classes.yaml under resources"
        bad=1
      }
    yq -e '.patches[] | select(.path == "topolvm/topolvm-nodes-patch.yaml")' "$list" >/dev/null 2>&1 \
      || {
        echo "$list doesn't list topolvm/topolvm-nodes-patch.yaml under patches"
        bad=1
      }
  done
  return "$bad"
}
