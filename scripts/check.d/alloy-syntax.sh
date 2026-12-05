# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every Alloy config an overlay builds is valid: each ConfigMap labelled
# autark8s.org/alloy-config=true is written out as a directory of files and
# checked with `alloy validate`, the way `alloy run` combines them.
check_alloy_syntax() {
  local d built cm tmp out bad=0
  for d in kubernetes/infrastructure/controllers/* kubernetes/infrastructure/configs/* \
    kubernetes/apps/* kubernetes/clusters/*; do
    [[ -d $d && ${d##*/} != base ]] || continue
    [[ -f $d/kustomization.yaml || -f $d/kustomization.yml || -f $d/Kustomization ]] || continue
    if ! built=$(kustomize build "$d" 2>&1); then
      echo "$d: kustomize build failed"
      sed 's/^/  /' <<<"$built"
      bad=1
      continue
    fi
    for cm in $(yq -N 'select(.kind == "ConfigMap" and .metadata.labels["autark8s.org/alloy-config"] == "true")
      | (.metadata.namespace // "") + "/" + .metadata.name' <<<"$built"); do
      tmp=$(mktemp -d)
      # --decode: GNU and every macOS base64 take it; older macOS has no -d.
      CM=$cm yq -N 'select(.kind == "ConfigMap" and (.metadata.namespace // "") + "/" + .metadata.name == strenv(CM))
        | .data | to_entries | .[] | .key + "\t" + (.value | @base64)' <<<"$built" \
        | while IFS=$'\t' read -r key value; do base64 --decode <<<"$value" >"$tmp/$key"; done
      if ! out=$(alloy validate "$tmp" 2>&1); then
        echo "$d: ConfigMap $cm: alloy validate failed"
        sed 's/^/  /' <<<"$out"
        bad=1
      fi
      rm -rf "$tmp"
    done
  done
  return "$bad"
}
