#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for a project's cluster folders: what a cluster folder builds, what the platform's cluster/ folder builds
# for a cluster once Flux's substitution has run, and how the cluster's name gets into the
# paths. Run on a copy of the reference project and on the repo's platform files.

# The fixture's DNS provider's driver, which `cluster sync` asks for the version its image tags carry.
setup_file() {
  local repo
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  go build -C "$repo/adi/drivers/route53" -o "$BATS_FILE_TMPDIR/bin/autark8s-dns-route53" ./cmd/autark8s-dns-route53
}

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  PATH=$BATS_FILE_TMPDIR/bin:$PATH
  source "$repo/autark8s-tools/lib/lib.sh"
  project=$BATS_TEST_TMPDIR/project
  mkdir "$project"
  cp -R "$repo/fixture-projects/forgejo/autark8s.yaml" "$repo/fixture-projects/forgejo/topology" "$repo/fixture-projects/forgejo/kubernetes" "$repo/fixture-projects/forgejo/trust" "$project/"
  export AUTARK8S_PLATFORM=$repo/kubernetes REPO_ROOT=$project HOME=$BATS_TEST_TMPDIR
  clusters=$project/kubernetes
  cd "$project"
}

# cluster_dirs: the cluster folders of the project, one per line.
cluster_dirs() {
  local c
  for c in "$clusters"/*/; do
    c=${c%/}
    [ "${c##*/}" = settings ] || echo "$c"
  done
}

# compose <cluster dir>: the tree Flux builds the cluster from, in a new folder whose path is printed.
compose() {
  local w
  w=$(mktemp -d "$BATS_TEST_TMPDIR/tree.XXXXXX")
  compose_cluster "${1##*/}" "$w" || return 1
  echo "$w"
}

# base_build <cluster dir>: the platform's cluster/ folder as the cluster's autark8s Kustomization applies it: with
# the Components its spec.components lists, and the variables of its cluster-vars and of the settings next to it
# substituted strictly, as Flux does.
base_build() {
  local dir=$1 w vars rc=0
  w=$(compose "$dir")
  {
    printf 'apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - kubernetes/autark8s/cluster\ncomponents:\n'
    yq -N 'select(.kind == "Kustomization") | (.spec.components // [])[] | "  - kubernetes/autark8s/cluster/" + .' "$dir/${dir##*/}.autark8s.yaml"
  } >"$w/kustomization.yaml"
  mapfile -t vars < <(yq -N '.data | to_entries | .[] | .key + "=" + .value' "$dir/cluster-vars.yaml" "$clusters"/settings/*-vars.yaml)
  kustomize build "$w" | env -i "${vars[@]}" "$(command -v flux)" envsubst --strict || rc=$?
  rm -rf -- "$w"
  return "$rc"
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
    "apps ./kubernetes/$2/apps" \
    "infra-configs ./kubernetes/$2/configs" \
    "infra-controllers ./kubernetes/$2/controllers" \
    "sync kubernetes/$2")" ]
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

@test "a cluster folder builds its variables, the settings, the release and the Kustomization autark8s" {
  run bash -c 'kustomize build "$1" | yq -N "select(.kind != \"ResourceSetInputProvider\") | .kind + \" \" + .metadata.name" | sort' _ "$clusters/ci"
  [ "$status" -eq 0 ]
  [ "$output" = "$(printf '%s\n' 'ArtifactGenerator autark8s' 'ConfigMap azure-dns-vars' 'ConfigMap cluster-vars' 'ConfigMap dns-vars' 'ConfigMap observability-vars' 'ConfigMap operator-oidc-vars' 'ConfigMap repo-vars' 'Kustomization autark8s' 'OCIRepository autark8s')" ]
}

@test "a cluster's base build holds the Flux Operator, the FluxInstance and the three layers" {
  [ "$(base_build "$clusters/ci" | yq -N '.kind + " " + .metadata.name' | sort)" = "$(printf '%s\n' 'FluxInstance flux' 'Kustomization apps' 'Kustomization infra-configs' 'Kustomization infra-controllers' 'ResourceSet flux-operator')" ]
}

@test "the FluxInstance syncs the cluster's folder from the settings' REPO_SYNC_URL" {
  local c
  for c in $(cluster_dirs); do
    [ "$(base_build "$c" | yq -N 'select(.kind == "FluxInstance") | .spec.sync.url + " " + .spec.sync.path')" = \
      "$(yq '.data.REPO_SYNC_URL' "$clusters/settings/repo-vars.yaml") kubernetes/${c##*/}" ]
  done
}

@test "every cluster folder lists its two generated files, the settings and its <cluster>.autark8s.yaml" {
  local c
  for c in $(cluster_dirs); do
    [ "$(yq -o=json -I0 '[.resources, .components]' "$c/kustomization.yaml")" = '[["cluster-vars.yaml","lb-pools.yaml","../settings","'"${c##*/}"'.autark8s.yaml"],null]' ]
  done
}

@test "every cluster's autark8s Kustomization applies the platform's cluster folder with cluster-vars and repo-vars" {
  local c
  for c in $(cluster_dirs); do
    [ "$(yq ea -o=json -I0 'select(.kind == "Kustomization") | [.metadata.name, .spec.path, .spec.sourceRef.name, [.spec.postBuild.substituteFrom[].name]]' "$c/${c##*/}.autark8s.yaml")" = \
      '["autark8s","./kubernetes/autark8s/cluster","autark8s",["cluster-vars","repo-vars"]]' ]
  done
}

@test "every overlay a cluster's paths name exists and has a kustomization file" {
  local c p w
  for c in $(cluster_dirs); do
    w=$(compose "$c")
    for p in $(paths "$c" | grep -v '^sync ' | cut -d' ' -f2); do
      [ -f "$w/${p#./}/kustomization.yaml" ]
    done
  done
}

@test "every layer Kustomization gets the helm-defaults patches" {
  [ "$(base_build "$clusters/observability" | yq -N 'select(.kind == "Kustomization") | .spec.patches | length' | sort -u)" = 2 ]
}

@test "the layers keep the Flux settings of the layout: order, decryption, substitution, wait" {
  [ "$(base_build "$clusters/ci" | yq -N 'select(.kind == "Kustomization") | .metadata.name + " " + (.spec.dependsOn[0].name // "-") + " wait=" + (.spec.wait | tostring) + " " + .spec.decryption.secretRef.name + " " + .spec.postBuild.substituteFrom[0].name' | sort)" = "$(printf '%s\n' 'apps infra-configs wait=false sops-age cluster-vars' 'infra-configs infra-controllers wait=true sops-age cluster-vars' 'infra-controllers - wait=true sops-age cluster-vars')" ]
}

# new_cluster <name>: a cluster folder named <name> in the project, as `autark8s cluster sync`
# and a copy of another cluster's kustomization.yaml files and <cluster>.autark8s.yaml make it.
new_cluster() {
  local d=$clusters/$1
  mkdir "$d"
  yq ".name = \"$1\" | .api_hostname = \"k8s.$1.infra.example.com\"" "$project/topology/clusters/ci.yaml" >"$project/topology/clusters/$1.yaml"
  cp "$clusters/ci/kustomization.yaml" "$d/"
  cp "$clusters/ci/ci.autark8s.yaml" "$d/$1.autark8s.yaml"
  yq -i "(.resources[] | select(. == \"ci.autark8s.yaml\")) = \"$1.autark8s.yaml\"" "$d/kustomization.yaml"
  mkdir "$d/controllers"
  cp "$clusters/ci/controllers/kustomization.yaml" "$d/controllers/"
  autark8s --project "$project" cluster sync "$1" --files-only >/dev/null
}

@test "a new cluster folder gets its own name in the four paths" {
  new_cluster edge-1
  expect_paths "$clusters/edge-1" edge-1
}

@test "a Component listed in one cluster's <cluster>.autark8s.yaml changes that cluster's FluxInstance only" {
  new_cluster edge-1
  new_cluster edge-2
  yq -i '(select(.kind == "Kustomization") | .spec.components) = ["flux-system/image-automation"]' "$clusters/edge-2/edge-2.autark8s.yaml"
  [ "$(components "$clusters/edge-1")" = source-controller,kustomize-controller,helm-controller,notification-controller,source-watcher ]
  [ "$(components "$clusters/edge-2")" = source-controller,kustomize-controller,helm-controller,notification-controller,source-watcher,image-reflector-controller,image-automation-controller ]
  [ "$(paths "$clusters/edge-2" | grep '^apps ')" = "apps ./kubernetes/edge-2/apps" ]
}
