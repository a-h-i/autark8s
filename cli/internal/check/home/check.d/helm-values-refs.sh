# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# In the build output of each folder Flux builds for a cluster, every ConfigMap a HelmRelease takes values
# from (spec.valuesFrom, kind ConfigMap) exists in the HelmRelease's namespace, or a ResourceSet of the build
# renders it from inputs that are in the build too.
# configMapGenerator adds a hash to names; without a kustomizeconfig.yaml
# nameReference the reference dangles (design/settings-and-configuration.md §3).
check_helm_values_refs() {
  local d dir built have want ref rendered bad=0
  while IFS=$'\t' read -r _ d dir; do
    if ! built=$(cluster_build "$dir" 2>&1); then
      echo "$d: kustomize build failed"
      bad=1
      continue
    fi
    have=$(yq -N 'select(.kind == "ConfigMap") | .metadata.namespace + "/" + .metadata.name' <<<"$built")
    want=$(yq -N 'select(.kind == "HelmRelease") | .metadata.namespace as $ns |
      (.spec.valuesFrom // [])[] | select(.kind == "ConfigMap") | $ns + "/" + .name' <<<"$built")
    if grep -vxF -f <(printf '%s\n' "$have") <<<"$want" | grep -q .; then
      if ! rendered=$(_helm_values_refs_rendered "$built"); then
        echo "$d: $rendered"
        bad=1
        continue
      fi
      have+=$'\n'$rendered
    fi
    while IFS= read -r ref; do
      [[ -n $ref ]] || continue
      if ! grep -qxF -- "$ref" <<<"$have"; then
        echo "$d: HelmRelease values ConfigMap $ref is not in the build output"
        bad=1
      fi
    done <<<"$want"
  done < <(cluster_builds)
  return "$bad"
}

# _helm_values_refs_rendered <build output>: namespace/name of each ConfigMap that the build's ResourceSets render, of those whose
# inputs all come from static providers the build has.
_helm_values_refs_rendered() {
  local built=$1 ns name providers set inputs out
  while IFS=$'\t' read -r ns name providers; do
    [[ -n $name ]] || continue
    set=$(NS=$ns NAME=$name yq 'select(.kind == "ResourceSet" and .metadata.namespace == strenv(NS) and .metadata.name == strenv(NAME))' <<<"$built")
    inputs=$(NS=$ns NAMES=$providers yq 'select(.kind == "ResourceSetInputProvider" and .spec.type == "Static" and .metadata.namespace == strenv(NS)
      and (.metadata.name as $n | strenv(NAMES) | split(" ") | any_c(. == $n)))' <<<"$built")
    [[ $(yq -N '.metadata.name // ""' <<<"$inputs" | wc -w) == "$(wc -w <<<"$providers")" ]] || continue
    if ! out=$(flux-operator build rset -f <(printf '%s\n' "$set") --inputs-from-provider <(printf '%s\n' "$inputs") 2>&1); then
      echo "flux-operator build rset failed for the ResourceSet $ns/$name:"
      echo "$out"
      return 1
    fi
    yq -N 'select(.kind == "ConfigMap") | .metadata.namespace + "/" + .metadata.name' <<<"$out"
  done < <(yq -N 'select(.kind == "ResourceSet" and (.spec.inputsFrom | length) > 0)
    | select([.spec.inputsFrom[] | select(.name == null)] | length == 0)
    | [.metadata.namespace, .metadata.name, ([.spec.inputsFrom[].name] | join(" "))] | @tsv' <<<"$built")
}
