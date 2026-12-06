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
  platform=$BATS_TEST_TMPDIR/platform
  mkdir "$fx"
  cp -r "$repo/fixture-projects/forgejo/autark8s.yaml" "$repo/fixture-projects/forgejo/topology" "$repo/fixture-projects/forgejo/kubernetes" "$fx/"
  cp -r "$repo/kubernetes" "$platform"
  export AUTARK8S_PLATFORM=$platform
}

# Kustomize carries a base's nameReference configuration up to its overlays, so
# a reference dangles only when no kustomizeconfig.yaml is in the chain.
@test "fails when the platform's cilium omits kustomizeconfig.yaml" {
  rm "$platform/controllers/cilium/kustomizeconfig.yaml"
  yq -i 'del(.configurations)' "$platform/controllers/cilium/kustomization.yaml"
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only helm-values-refs
  [ "$status" -eq 1 ]
  [[ "$output" == *"kube-system/cilium-values"* ]]
  [[ "$output" == *"kube-system/cilium-cluster-values"* ]]
}

@test "passes on the reference project" {
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only helm-values-refs
  [ "$status" -eq 0 ]
}
