#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the helm-values-refs check: every ConfigMap a HelmRelease takes
# values from must exist in the same overlay's build output. configMapGenerator
# adds a hash suffix, so an overlay without its kustomizeconfig.yaml
# (nameReference for spec/valuesFrom/name) leaves the reference dangling.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$BATS_TEST_TMPDIR/fx
  mkdir -p "$fx/kubernetes/infrastructure"
  cp -r "$repo/kubernetes/infrastructure/controllers" "$fx/kubernetes/infrastructure/"
}

# Kustomize carries a base's nameReference configuration up to its overlays, so
# a reference dangles only when no kustomizeconfig.yaml is in the chain.
@test "fails when the overlay and its base omit kustomizeconfig.yaml" {
  for k in base/cilium ci/cilium; do
    rm "$fx/kubernetes/infrastructure/controllers/$k/kustomizeconfig.yaml"
    yq -i 'del(.configurations)' "$fx/kubernetes/infrastructure/controllers/$k/kustomization.yaml"
  done
  run "$repo/autark8s-tools/bin/autark8s-check" --checks "$repo/scripts/check.d" --root "$fx" --only helm-values-refs
  [ "$status" -eq 1 ]
  [[ "$output" == *"kube-system/cilium-values"* ]]
  [[ "$output" == *"kube-system/cilium-cluster-values"* ]]
}

@test "passes on the real repo" {
  AUTARK8S_PROJECT=$repo run "$repo/autark8s-tools/bin/autark8s-check" --checks "$repo/scripts/check.d" --only helm-values-refs
  [ "$status" -eq 0 ]
}
