# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Downloaded schemas are cached in the checked tree's .cache/kubeconform (or $KUBECONFORM_CACHE), so a later
# run needs no network: delete the folder to fetch them again.

# kubeconform_manifests: validate the manifests on stdin with `kubeconform -strict`.
# Kubernetes' own kinds are checked against the Kubernetes schemas and every other
# kind against the CRDs catalog, each in its own run: kubeconform caches only the
# schemas it finds, so trying both sources for every kind would go online on every
# run. No CustomResourceDefinition is checked (the API server validates those). A kind
# without a schema fails.
kubeconform_manifests() {
  local cache=${KUBECONFORM_CACHE:-${REPO_ROOT:?kubeconform_manifests: set KUBECONFORM_CACHE or run it from a check}/.cache/kubeconform}
  local builtin='^(v1|(apps|batch|policy|autoscaling|(admissionregistration|apiextensions|apiregistration|authentication|authorization|certificates|coordination|discovery|events|networking|node|scheduling|storage|rbac.authorization|flowcontrol.apiserver)\.k8s\.io)/.+)$'
  local k8s="https://raw.githubusercontent.com/yannh/kubernetes-json-schema/master/{{.NormalizedKubernetesVersion}}-standalone{{.StrictSuffix}}/{{.ResourceKind}}{{.KindSuffix}}.json"
  local crds="https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json"
  local manifests part bad=0
  mkdir -p -- "$cache" || return 1
  manifests=$(cat)
  part=$(B=$builtin yq 'select(.apiVersion | test(strenv(B)))' <<<"$manifests") || return 1
  if [[ -n $part ]]; then
    kubeconform -strict -summary -skip CustomResourceDefinition -cache "$cache" -schema-location "$k8s" - <<<"$part" || bad=1
  fi
  part=$(B=$builtin yq 'select(.apiVersion | test(strenv(B)) | not)' <<<"$manifests") || return 1
  if [[ -n $part ]]; then
    kubeconform -strict -summary -skip CustomResourceDefinition -cache "$cache" -schema-location "$crds" - <<<"$part" || bad=1
  fi
  return "$bad"
}

# Every folder Flux builds for a cluster builds with kustomize, and its output passes
# kubeconform -strict (kubeconform_manifests above), after Flux's variable substitution from the
# cluster's cluster-vars and the settings in kubernetes/settings/*-vars.yaml. The folders are the
# cluster's own, kubernetes/<cluster>/, and its controllers, configs and apps, in the tree Flux
# builds them in: the project's kubernetes/ with the platform's files as kubernetes/autark8s/.
# Each cluster also builds the platform's cluster/ folder with the Components its
# <cluster>.autark8s.yaml lists, substituted strictly as its Flux Kustomization does: that build
# must validate and hold no ${...} left over. Passes when the project has no cluster on Flux.
check_kustomize() {
  local c d dir tree built out bad=0
  for c in $(flux_clusters); do
    if ! tree=$(cluster_tree "$c"); then
      echo "$tree"
      bad=1
      continue
    fi
    check_kustomize_base "$c" "$tree" || bad=1
  done
  while IFS=$'\t' read -r c d dir; do
    if ! built=$(kustomize build "$dir" 2>&1); then
      echo "$d: kustomize build failed"
      sed 's/^/  /' <<<"$built"
      bad=1
      continue
    fi
    [[ -n $built ]] || continue
    if [[ $d != "kubernetes/$c" ]] && ! built=$(cluster_substitute "$c" <<<"$built" 2>&1); then
      echo "$d: Flux's variable substitution failed"
      sed 's/^/  /' <<<"$built"
      bad=1
      continue
    fi
    # SOPS-encrypted manifests carry a top-level `sops:` block that Flux
    # removes when it decrypts, so it's dropped before validating.
    if ! out=$(yq 'del(.sops)' <<<"$built" | kubeconform_manifests 2>&1); then
      echo "$d: kubeconform failed"
      sed 's/^/  /' <<<"$out"
      bad=1
    fi
  done < <(cluster_builds)
  return "$bad"
}

# check_kustomize_base <cluster> <tree>: the platform's cluster/ folder as the cluster's autark8s
# Kustomization builds it: with its Components, substituted strictly, and valid.
check_kustomize_base() {
  local c=$1 tree=$2 work comp built out ok=0
  work=$tree/kubernetes/.check-base
  mkdir -p -- "$work" || return 1
  {
    printf 'apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - ../autark8s/cluster\ncomponents:\n'
    while IFS= read -r comp; do printf '  - ../autark8s/cluster/%s\n' "$comp"; done \
      < <(yq -N 'select(.kind == "Kustomization") | (.spec.components // [])[]' "kubernetes/$c/$c.autark8s.yaml")
  } >"$work/kustomization.yaml"
  if ! built=$(kustomize build "$work" 2>&1); then
    echo "$c: kustomize build of the platform's cluster/ failed"
    sed 's/^/  /' <<<"$built"
    ok=1
  elif ! built=$(cluster_substitute "$c" --strict <<<"$built" 2>&1); then
    echo "$c: Flux's variable substitution of the platform's cluster/ failed"
    sed 's/^/  /' <<<"$built"
    ok=1
  elif ! out=$(kubeconform_manifests <<<"$built" 2>&1); then
    echo "$c: kubeconform failed on the platform's cluster/"
    sed 's/^/  /' <<<"$out"
    ok=1
  fi
  rm -rf -- "$work"
  return "$ok"
}
