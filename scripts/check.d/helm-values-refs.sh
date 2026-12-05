# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# In each overlay's build output, every ConfigMap a HelmRelease takes values
# from (spec.valuesFrom, kind ConfigMap) exists in the HelmRelease's namespace.
# configMapGenerator adds a hash to names; without a kustomizeconfig.yaml
# nameReference the reference dangles (design/settings-and-configuration.md §3).
check_helm_values_refs() {
  local d built have want ref bad=0
  for d in kubernetes/infrastructure/controllers/* kubernetes/infrastructure/configs/* \
    kubernetes/apps/* kubernetes/clusters/*; do
    [[ -d $d && ${d##*/} != base ]] || continue
    [[ -f $d/kustomization.yaml || -f $d/kustomization.yml || -f $d/Kustomization ]] || continue
    if ! built=$(kustomize build "$d" 2>&1); then
      echo "$d: kustomize build failed"
      bad=1
      continue
    fi
    have=$(yq -N 'select(.kind == "ConfigMap") | .metadata.namespace + "/" + .metadata.name' <<<"$built")
    want=$(yq -N 'select(.kind == "HelmRelease") | .metadata.namespace as $ns |
      (.spec.valuesFrom // [])[] | select(.kind == "ConfigMap") | $ns + "/" + .name' <<<"$built")
    while IFS= read -r ref; do
      [[ -n $ref ]] || continue
      if ! grep -qxF -- "$ref" <<<"$have"; then
        echo "$d: HelmRelease values ConfigMap $ref is not in the build output"
        bad=1
      fi
    done <<<"$want"
  done
  return "$bad"
}
