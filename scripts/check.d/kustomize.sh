# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every overlay builds with kustomize, and its output passes kubeconform -strict
# (kubeconform_manifests in scripts/lib.sh), after Flux's variable substitution
# from the cluster's cluster-vars and the settings in kubernetes/clusters/settings/*-vars.yaml.
# Overlays: kubernetes/infrastructure/{controllers,configs}/<cluster>,
# kubernetes/apps/<cluster> and kubernetes/clusters/<cluster>, each holding a
# kustomization file; `base` folders are components, not overlays. Each cluster
# folder also builds kubernetes/clusters/base with the Components its <cluster>.autark8s.yaml
# lists, substituted with the cluster's variables as its Flux Kustomization does:
# that build must validate and hold no ${...} left over.
# Passes when there are no overlays.
check_kustomize() {
  local d built out bad=0
  for d in kubernetes/infrastructure/controllers/* kubernetes/infrastructure/configs/* \
    kubernetes/apps/* kubernetes/clusters/*; do
    [[ -d $d && ${d##*/} != base && $d != kubernetes/clusters/settings ]] || continue
    [[ -f $d/kustomization.yaml || -f $d/kustomization.yml || -f $d/Kustomization ]] || continue
    if ! built=$(kustomize build "$d" 2>&1); then
      echo "$d: kustomize build failed"
      sed 's/^/  /' <<<"$built"
      bad=1
      continue
    fi
    # SOPS-encrypted manifests carry a top-level `sops:` block that Flux
    # removes when it decrypts, so it's dropped before validating.
    [[ -n $built ]] || continue
    if [[ $d != kubernetes/clusters/* ]] && ! built=$(kustomize_substitute "$d" "$built" 2>&1); then
      echo "$d: Flux's variable substitution failed"
      sed 's/^/  /' <<<"$built"
      bad=1
      continue
    fi
    if ! out=$(yq 'del(.sops)' <<<"$built" | kubeconform_manifests 2>&1); then
      echo "$d: kubeconform failed"
      sed 's/^/  /' <<<"$out"
      bad=1
    fi
  done
  for d in kubernetes/clusters/*; do
    [[ -f $d/${d##*/}.autark8s.yaml ]] || continue
    check_kustomize_base "$d" || bad=1
  done
  return "$bad"
}

# check_kustomize_base <cluster folder>: the base as the cluster's autark8s Kustomization
# builds it: with its Components, substituted strictly, and valid.
check_kustomize_base() {
  local d=$1 work comp built out vars=() f ok=0
  work=$(mktemp -d) || return 1
  ln -s "$PWD/kubernetes/clusters/base" "$work/base"
  {
    printf 'apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - base\ncomponents:\n'
    while IFS= read -r comp; do printf '  - base/%s\n' "$comp"; done < <(yq -N '(.spec.components // [])[]' "$d/${d##*/}.autark8s.yaml")
  } >"$work/kustomization.yaml"
  if ! built=$(kustomize build "$work" 2>&1); then
    echo "$d: kustomize build of kubernetes/clusters/base failed"
    sed 's/^/  /' <<<"$built"
    ok=1
  else
    for f in "$d/cluster-vars.yaml" kubernetes/clusters/settings/*-vars.yaml; do
      [[ -f $f ]] || continue
      mapfile -t -O "${#vars[@]}" vars < <(yq '.data | to_entries | .[] | .key + "=" + .value' "$f")
    done
    if ! built=$(env -i "${vars[@]}" "$(command -v flux)" envsubst --strict <<<"$built" 2>&1); then
      echo "$d: Flux's variable substitution of kubernetes/clusters/base failed"
      sed 's/^/  /' <<<"$built"
      ok=1
    elif ! out=$(kubeconform_manifests <<<"$built" 2>&1); then
      echo "$d: kubeconform failed on kubernetes/clusters/base"
      sed 's/^/  /' <<<"$out"
      ok=1
    fi
  fi
  rm -rf -- "$work"
  return "$ok"
}

# kustomize_substitute <overlay> <built>: the build with ${VARS} replaced as the
# layers' postBuild does, from the cluster's cluster-vars.yaml (the cluster is the
# overlay's folder name) and the settings in kubernetes/clusters/settings/*-vars.yaml.
# Unchanged when the cluster has no cluster-vars.yaml.
kustomize_substitute() {
  local vars=() f
  [[ -f kubernetes/clusters/${1##*/}/cluster-vars.yaml ]] || {
    printf '%s\n' "$2"
    return 0
  }
  for f in "kubernetes/clusters/${1##*/}/cluster-vars.yaml" kubernetes/clusters/settings/*-vars.yaml; do
    [[ -f $f ]] || continue
    mapfile -t -O "${#vars[@]}" vars < <(yq '.data | to_entries | .[] | .key + "=" + .value' "$f")
  done
  env -i "${vars[@]}" "$(command -v flux)" envsubst <<<"$2"
}
