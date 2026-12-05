#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for kubernetes/clusters/: what a cluster folder builds on the shared base,
# and how the cluster's name gets into the paths. Run on the example clusters
# and on a fixture copy of the base.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  clusters=$repo/kubernetes/clusters
}

# paths <cluster dir>: the four paths a cluster's build names itself in, one "name path" line each:
# the three layers by their names, and sync for the FluxInstance's sync path.
paths() {
  kustomize build "$1" | yq -N '
    (select(.kind == "Kustomization") | .metadata.name + " " + .spec.path),
    (select(.kind == "FluxInstance") | "sync " + .spec.sync.path)' | sort
}

# expect_paths <cluster dir> <name>: <dir>'s four paths are the ones for a cluster called <name>.
expect_paths() {
  run paths "$1"
  [ "$status" -eq 0 ]
  [ "$output" = "$(printf '%s\n' \
    "apps ./kubernetes/apps/$2" \
    "infra-configs ./kubernetes/infrastructure/configs/$2" \
    "infra-controllers ./kubernetes/infrastructure/controllers/$2" \
    "sync kubernetes/clusters/$2")" ]
}

@test "ci builds the four paths with ci in them" {
  expect_paths "$clusters/ci" ci
}

@test "observability builds the four paths with observability in them" {
  expect_paths "$clusters/observability" observability
}

@test "no cluster's build holds the CLUSTER placeholder" {
  local c built
  for c in "$clusters"/*/; do
    c=${c%/}
    [ "${c##*/}" != base ] || continue
    built=$(kustomize build "$c")
    [[ $built == *"kind: FluxInstance"* ]]
    ! grep -qw CLUSTER <<<"$built"
  done
}

@test "a cluster builds the Flux Operator, the FluxInstance, the three layers and the settings ConfigMaps" {
  run bash -c 'kustomize build "$1" | yq -N "select(.kind != \"ResourceSetInputProvider\") | .kind + \" \" + .metadata.name" | sort' _ "$clusters/ci"
  [ "$status" -eq 0 ]
  [ "$output" = "$(printf '%s\n' 'ConfigMap cluster-vars' 'ConfigMap dns-vars' 'ConfigMap operator-oidc-vars' 'ConfigMap repo-vars' 'FluxInstance flux' 'Kustomization apps' 'Kustomization infra-configs' 'Kustomization infra-controllers' 'ResourceSet flux-operator')" ]
}

@test "every cluster folder lists its two generated files and the shared base, whatever it patches" {
  local c
  for c in "$clusters"/*/; do
    c=${c%/}
    [ "${c##*/}" != base ] || continue
    [ "$(yq -o=json -I0 '[.resources, .components]' "$c/kustomization.yaml")" = '[["cluster-vars.yaml","lb-pools.yaml"],["../base"]]' ]
  done
}

@test "every overlay a cluster's paths name exists and has a kustomization file" {
  local c name p
  for c in "$clusters"/*/; do
    c=${c%/}
    name=${c##*/}
    [ "$name" != base ] || continue
    for p in $(paths "$c" | grep -v '^sync ' | cut -d' ' -f2); do
      [ -f "$repo/${p#./}/kustomization.yaml" ]
    done
  done
}

@test "every layer Kustomization gets the helm-defaults patches" {
  run bash -c 'kustomize build "$1" | yq -N "select(.kind == \"Kustomization\") | .spec.patches | length" | sort -u' _ "$clusters/observability"
  [ "$status" -eq 0 ]
  [ "$output" = 2 ]
}

@test "the layers keep the Flux settings of the layout: order, decryption, substitution, wait" {
  run bash -c 'kustomize build "$1" | yq -N "select(.kind == \"Kustomization\") | .metadata.name + \" \" + (.spec.dependsOn[0].name // \"-\") + \" wait=\" + (.spec.wait | tostring) + \" \" + .spec.decryption.secretRef.name + \" \" + .spec.postBuild.substituteFrom[0].name" | sort' _ "$clusters/ci"
  [ "$status" -eq 0 ]
  [ "$output" = "$(printf '%s\n' 'apps infra-configs wait=false sops-age cluster-vars' 'infra-configs infra-controllers wait=true sops-age cluster-vars' 'infra-controllers - wait=true sops-age cluster-vars')" ]
}

# new_cluster <name>: the base and a cluster folder named <name>, as `scripts/render-cluster-vars`
# and a copy of another cluster's kustomization.yaml make it, in a fixture.
new_cluster() {
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx/kubernetes/clusters/$1"
  cp -r "$repo/scripts" "$repo/topology" "$fx/"
  cp -r "$clusters/base" "$fx/kubernetes/clusters/"
  yq ".name = \"$1\"" "$repo/topology/clusters/ci.yaml" >"$fx/topology/clusters/$1.yaml"
  cp "$clusters/ci/kustomization.yaml" "$fx/kubernetes/clusters/$1/"
  (cd "$fx" && scripts/render-cluster-vars "$1" >/dev/null)
}

@test "a new cluster folder gets its own name in the four paths" {
  new_cluster edge-1
  expect_paths "$fx/kubernetes/clusters/edge-1" edge-1
}

@test "a patch in one cluster's kustomization.yaml changes that cluster only" {
  new_cluster edge-1
  cp -r "$fx/kubernetes/clusters/edge-1" "$fx/kubernetes/clusters/edge-2"
  yq '.name = "edge-2"' "$fx/topology/clusters/edge-1.yaml" >"$fx/topology/clusters/edge-2.yaml"
  (cd "$fx" && scripts/render-cluster-vars edge-2 >/dev/null)
  cat >>"$fx/kubernetes/clusters/edge-2/kustomization.yaml" <<'YAML'
patches:
  - target: {kind: Kustomization, name: apps}
    patch: |
      - {op: replace, path: /spec/timeout, value: 90m}
YAML
  [ "$(kustomize build "$fx/kubernetes/clusters/edge-1" | yq -N 'select(.metadata.name == "apps").spec.timeout')" = 45m ]
  [ "$(kustomize build "$fx/kubernetes/clusters/edge-2" | yq -N 'select(.metadata.name == "apps").spec.timeout')" = 90m ]
  [ "$(paths "$fx/kubernetes/clusters/edge-2" | grep '^apps ')" = "apps ./kubernetes/apps/edge-2" ]
}
