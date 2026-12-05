#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for kubernetes/clusters/: what a cluster folder builds, what the shared base builds
# for a cluster once Flux's substitution has run, and how the cluster's name gets into the
# paths. Run on the example clusters and on a fixture copy of the base and the settings.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  clusters=$repo/kubernetes/clusters
}

# cluster_dirs: the cluster folders under $clusters, one per line.
cluster_dirs() {
  local c
  for c in "$clusters"/*/; do
    c=${c%/}
    [ "${c##*/}" = base ] || [ "${c##*/}" = settings ] || echo "$c"
  done
}

# base_build <cluster dir>: the base as the cluster's autark8s Kustomization applies it: with the
# Components its spec.components lists, and the variables of its cluster-vars and of the settings
# next to it substituted strictly, as Flux does.
base_build() {
  local dir=$1 root w vars
  root=$(dirname "$dir")
  w=$(mktemp -d "$BATS_TEST_TMPDIR/base.XXXXXX")
  ln -s "$root/base" "$w/base"
  {
    printf 'apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - base\ncomponents:\n'
    yq -N '(.spec.components // [])[] | "  - base/" + .' "$dir/${dir##*/}.autark8s.yaml"
  } >"$w/kustomization.yaml"
  mapfile -t vars < <(yq -N '.data | to_entries | .[] | .key + "=" + .value' "$dir/cluster-vars.yaml" "$root"/settings/*-vars.yaml)
  kustomize build "$w" | env -i "${vars[@]}" "$(command -v flux)" envsubst --strict
}

# paths <cluster dir>: the four paths the cluster's base build names itself in, one "name path" line each:
# the three layers by their names, and sync for the FluxInstance's sync path.
paths() {
  base_build "$1" | yq -N '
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

# components <cluster dir>: the FluxInstance's components in the cluster's base build, comma-joined.
components() {
  base_build "$1" | yq -N 'select(.kind == "FluxInstance") | .spec.components | join(",")'
}

@test "ci builds the four paths with ci in them" {
  expect_paths "$clusters/ci" ci
}

@test "observability builds the four paths with observability in them" {
  expect_paths "$clusters/observability" observability
}

@test "every cluster's base build substitutes every variable it names" {
  local c
  for c in $(cluster_dirs); do
    run base_build "$c"
    [ "$status" -eq 0 ] || {
      echo "$c: $output"; return 1
    }
    if grep -q '\${' <<<"$output"; then
      echo "$c: a \${...} is left in the base build"; return 1
    fi
  done
}

@test "a cluster folder builds its variables, the settings and the Kustomization autark8s" {
  run bash -c 'kustomize build "$1" | yq -N "select(.kind != \"ResourceSetInputProvider\") | .kind + \" \" + .metadata.name" | sort' _ "$clusters/ci"
  [ "$status" -eq 0 ]
  [ "$output" = "$(printf '%s\n' 'ConfigMap azure-dns-vars' 'ConfigMap cluster-vars' 'ConfigMap dns-vars' 'ConfigMap operator-oidc-vars' 'ConfigMap repo-vars' 'Kustomization autark8s')" ]
}

@test "a cluster's base build holds the Flux Operator, the FluxInstance and the three layers" {
  [ "$(base_build "$clusters/ci" | yq -N '.kind + " " + .metadata.name' | sort)" = "$(printf '%s\n' 'FluxInstance flux' 'Kustomization apps' 'Kustomization infra-configs' 'Kustomization infra-controllers' 'ResourceSet flux-operator')" ]
}

@test "the FluxInstance syncs the cluster's folder from the settings' REPO_SYNC_URL" {
  local c
  for c in $(cluster_dirs); do
    [ "$(base_build "$c" | yq -N 'select(.kind == "FluxInstance") | .spec.sync.url + " " + .spec.sync.path')" = \
      "$(yq '.data.REPO_SYNC_URL' "$clusters/settings/repo-vars.yaml") kubernetes/clusters/${c##*/}" ]
  done
}

@test "the controllers of image automation are in example-forgejo's FluxInstance, and in no other cluster's" {
  [[ "$(components "$clusters/example-forgejo")" == *,image-reflector-controller,image-automation-controller ]]
  [[ "$(components "$clusters/ci")" != *image-* ]]
  [[ "$(components "$clusters/observability")" != *image-* ]]
}

@test "every cluster folder lists its two generated files, the settings and its <cluster>.autark8s.yaml" {
  local c
  for c in $(cluster_dirs); do
    [ "$(yq -o=json -I0 '[.resources, .components]' "$c/kustomization.yaml")" = '[["cluster-vars.yaml","lb-pools.yaml","../settings","'"${c##*/}"'.autark8s.yaml"],null]' ]
  done
}

@test "every cluster's autark8s Kustomization applies the base with cluster-vars and repo-vars" {
  local c
  for c in $(cluster_dirs); do
    [ "$(yq -o=json -I0 -N '[.metadata.name, .spec.path, .spec.sourceRef.name, [.spec.postBuild.substituteFrom[].name]]' "$c/${c##*/}.autark8s.yaml")" = \
      '["autark8s","./kubernetes/clusters/base","flux-system",["cluster-vars","repo-vars"]]' ]
  done
}

@test "every overlay a cluster's paths name exists and has a kustomization file" {
  local c p
  for c in $(cluster_dirs); do
    for p in $(paths "$c" | grep -v '^sync ' | cut -d' ' -f2); do
      [ -f "$repo/${p#./}/kustomization.yaml" ]
    done
  done
}

@test "every layer Kustomization gets the helm-defaults patches" {
  [ "$(base_build "$clusters/observability" | yq -N 'select(.kind == "Kustomization") | .spec.patches | length' | sort -u)" = 2 ]
}

@test "the layers keep the Flux settings of the layout: order, decryption, substitution, wait" {
  [ "$(base_build "$clusters/ci" | yq -N 'select(.kind == "Kustomization") | .metadata.name + " " + (.spec.dependsOn[0].name // "-") + " wait=" + (.spec.wait | tostring) + " " + .spec.decryption.secretRef.name + " " + .spec.postBuild.substituteFrom[0].name' | sort)" = "$(printf '%s\n' 'apps infra-configs wait=false sops-age cluster-vars' 'infra-configs infra-controllers wait=true sops-age cluster-vars' 'infra-controllers - wait=true sops-age cluster-vars')" ]
}

# new_cluster <name>: the base, the settings and a cluster folder named <name>, as `autark8s-render-cluster-vars`
# and a copy of another cluster's kustomization.yaml and <cluster>.autark8s.yaml make it, in a fixture.
new_cluster() {
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx/kubernetes/clusters/$1"
  cp -r "$repo/topology" "$fx/"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && export HOME=$BATS_TEST_TMPDIR && cd "$fx"
  cp -r "$clusters/base" "$clusters/settings" "$fx/kubernetes/clusters/"
  yq ".name = \"$1\"" "$repo/topology/clusters/ci.yaml" >"$fx/topology/clusters/$1.yaml"
  cp "$clusters/ci/kustomization.yaml" "$fx/kubernetes/clusters/$1/"
  cp "$clusters/ci/ci.autark8s.yaml" "$fx/kubernetes/clusters/$1/$1.autark8s.yaml"
  yq -i "(.resources[] | select(. == \"ci.autark8s.yaml\")) = \"$1.autark8s.yaml\"" "$fx/kubernetes/clusters/$1/kustomization.yaml"
  (cd "$fx" && "$repo/autark8s-tools/bin/autark8s-render-cluster-vars" "$1" >/dev/null)
}

@test "a new cluster folder gets its own name in the four paths" {
  new_cluster edge-1
  expect_paths "$fx/kubernetes/clusters/edge-1" edge-1
}

@test "a Component listed in one cluster's <cluster>.autark8s.yaml changes that cluster's FluxInstance only" {
  new_cluster edge-1
  cp -r "$fx/kubernetes/clusters/edge-1" "$fx/kubernetes/clusters/edge-2"
  mv "$fx/kubernetes/clusters/edge-2/edge-1.autark8s.yaml" "$fx/kubernetes/clusters/edge-2/edge-2.autark8s.yaml"
  yq -i '(.resources[] | select(. == "edge-1.autark8s.yaml")) = "edge-2.autark8s.yaml"' "$fx/kubernetes/clusters/edge-2/kustomization.yaml"
  yq '.name = "edge-2"' "$fx/topology/clusters/edge-1.yaml" >"$fx/topology/clusters/edge-2.yaml"
  (cd "$fx" && "$repo/autark8s-tools/bin/autark8s-render-cluster-vars" edge-2 >/dev/null)
  yq -i '.spec.components = ["flux-system/image-automation"]' "$fx/kubernetes/clusters/edge-2/edge-2.autark8s.yaml"
  [ "$(components "$fx/kubernetes/clusters/edge-1")" = source-controller,kustomize-controller,helm-controller,notification-controller ]
  [ "$(components "$fx/kubernetes/clusters/edge-2")" = source-controller,kustomize-controller,helm-controller,notification-controller,image-reflector-controller,image-automation-controller ]
  [ "$(paths "$fx/kubernetes/clusters/edge-2" | grep '^apps ')" = "apps ./kubernetes/apps/edge-2" ]
}
