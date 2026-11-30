# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every overlay builds with kustomize, and its output passes kubeconform -strict
# (kubeconform_manifests in scripts/lib.sh). Overlays: kubernetes/infrastructure/{controllers,configs}/<cluster>,
# kubernetes/apps/<cluster> and kubernetes/clusters/<cluster>, each holding a
# kustomization file; `base` folders are components, not overlays. A cluster
# folder's build must also hold no CLUSTER placeholder: the paths of
# kubernetes/clusters/base name the cluster by it until cluster-vars fills it in.
# Passes when there are no overlays.
check_kustomize() {
  local d built out bad=0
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
    if [[ $d == kubernetes/clusters/* ]] && out=$(grep -nw CLUSTER <<<"$built"); then
      echo "$d: the build still holds the CLUSTER placeholder"
      sed 's/^/  /' <<<"$out"
      bad=1
    fi
    # SOPS-encrypted manifests carry a top-level `sops:` block that Flux
    # removes when it decrypts, so it's dropped before validating.
    [[ -n $built ]] || continue
    if ! out=$(yq 'del(.sops)' <<<"$built" | kubeconform_manifests 2>&1); then
      echo "$d: kubeconform failed"
      sed 's/^/  /' <<<"$out"
      bad=1
    fi
  done
  return "$bad"
}
