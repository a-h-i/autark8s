# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# No overlay object holds a ${...} that Flux's postBuild substitution would
# rewrite: each is a key autark8s-render-cluster-vars produces or a
# ConfigMap kubernetes/clusters/settings/*-vars.yaml sets, or NAME with a
# default (${NAME:-x}, ${NAME:=x}), unless the object carries
# kustomize.toolkit.fluxcd.io/substitute: disabled. Flux blanks the operator
# forms too (${X%/}, ${1}); it leaves the unbraced $labels and $value alone.
check_substitution() {
  local known f d built line id refs ref inner bad=0
  local renderer
  renderer=$(command -v autark8s-render-cluster-vars) || {
    echo "autark8s-render-cluster-vars is not on PATH"
    return 1
  }
  known=$(grep -oE '"[A-Z_]+":' "$renderer" | tr -d '":' | sort -u)
  for f in kubernetes/clusters/settings/*-vars.yaml; do
    [[ -f $f ]] || continue
    known=$(printf '%s\n%s\n' "$known" "$(yq '.data | keys | .[]' "$f")" | sort -u)
  done
  for d in kubernetes/infrastructure/controllers/* kubernetes/infrastructure/configs/* \
    kubernetes/apps/* kubernetes/clusters/*; do
    [[ -d $d && (${d##*/} != base || $d == kubernetes/clusters/base) ]] || continue
    [[ -f $d/kustomization.yaml || -f $d/kustomization.yml || -f $d/Kustomization ]] || continue
    built=$(kustomize build "$d" 2>/dev/null) || continue # the kustomize check reports it
    while IFS=$'\t' read -r id line; do
      refs=$(grep -oE '\$\{[^}]*\}' <<<"$line" | sort -u) || continue
      while IFS= read -r ref; do
        inner=${ref:2:-1}
        [[ $inner =~ ^[A-Za-z_][A-Za-z0-9_]*:?[-=] ]] && continue
        grep -qxF -- "$inner" <<<"$known" && continue
        echo "$d: $id: $ref isn't a cluster-vars key; Flux would rewrite it"
        bad=1
      done <<<"$refs"
    done < <(yq -N 'select(.metadata.annotations["kustomize.toolkit.fluxcd.io/substitute"] != "disabled")
      | .kind + " " + (.metadata.namespace // "") + "/" + .metadata.name + "\t" + (. | @json)' <<<"$built")
  done
  return "$bad"
}
