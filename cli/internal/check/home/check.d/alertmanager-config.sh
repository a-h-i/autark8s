# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every Alertmanager config a cluster's folders build is valid: each key of a ConfigMap
# labelled autark8s.org/alertmanager-config=true is one tenant's config, checked
# with `amtool check-config`. A layer is read with the cluster's variables filled in, as Flux applies it.
check_alertmanager_config() {
  local c d dir built cm key tmp out bad=0
  while IFS=$'\t' read -r c d dir; do
    built=$(cluster_build "$dir" 2>/dev/null) || continue # the kustomize check reports it
    [[ $d == "kubernetes/$c" ]] || built=$(cluster_substitute "$c" <<<"$built") || {
      bad=1
      continue
    }
    for cm in $(yq -N 'select(.kind == "ConfigMap" and .metadata.labels["autark8s.org/alertmanager-config"] == "true")
      | (.metadata.namespace // "") + "/" + .metadata.name' <<<"$built"); do
      tmp=$(mktemp -d)
      for key in $(CM=$cm yq -N 'select(.kind == "ConfigMap" and (.metadata.namespace // "") + "/" + .metadata.name == strenv(CM))
        | .data | keys | .[]' <<<"$built"); do
        CM=$cm KEY=$key yq -N 'select(.kind == "ConfigMap" and (.metadata.namespace // "") + "/" + .metadata.name == strenv(CM))
          | .data[strenv(KEY)]' <<<"$built" >"$tmp/$key"
        if ! out=$(amtool check-config "$tmp/$key" 2>&1); then
          echo "$d: ConfigMap $cm, key $key: amtool check-config failed"
          sed 's/^/  /' <<<"$out"
          bad=1
        fi
      done
      rm -rf "$tmp"
    done
  done < <(cluster_builds)
  return "$bad"
}
