# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every Alertmanager config an overlay builds is valid: each key of a ConfigMap
# labelled autark8s.org/alertmanager-config=true is one tenant's config, checked
# with `amtool check-config`.
check_alertmanager_config() {
  local d built cm key tmp out bad=0
  for d in kubernetes/infrastructure/controllers/* kubernetes/infrastructure/configs/* \
    kubernetes/apps/* kubernetes/clusters/*; do
    [[ -d $d && ${d##*/} != base ]] || continue
    [[ -f $d/kustomization.yaml || -f $d/kustomization.yml || -f $d/Kustomization ]] || continue
    built=$(kustomize build "$d" 2>/dev/null) || continue # the kustomize check reports it
    for cm in $(yq -N 'select(.kind == "ConfigMap" and .metadata.labels["autark8s.org/alertmanager-config"] == "true")
      | (.metadata.namespace // "") + "/" + .metadata.name' <<<"$built"); do
      tmp=$(mktemp -d)
      for key in $(CM=$cm yq -N 'select(.kind == "ConfigMap" and (.metadata.namespace // "") + "/" + .metadata.name == strenv(CM))
        | .data | keys | .[]' <<<"$built"); do
        CM=$cm KEY=$key yq -N 'select(.kind == "ConfigMap" and (.metadata.namespace // "") + "/" + .metadata.name == strenv(CM))
          | .data[strenv(KEY)]' <<<"$built" > "$tmp/$key"
        if ! out=$(amtool check-config "$tmp/$key" 2>&1); then
          echo "$d: ConfigMap $cm, key $key: amtool check-config failed"
          sed 's/^/  /' <<<"$out"
          bad=1
        fi
      done
      rm -rf "$tmp"
    done
  done
  return "$bad"
}
