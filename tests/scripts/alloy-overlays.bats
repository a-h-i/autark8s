#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the Alloy base, its signal and write components, and the ingest
# URL a writer cluster reads. They run on a copy of the reference project and on the repo's platform files.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  source "$repo/autark8s-tools/lib/lib.sh"
  project=$BATS_TEST_TMPDIR/project
  mkdir "$project"
  cp -R "$repo/fixture-projects/forgejo/autark8s.yaml" "$repo/fixture-projects/forgejo/kubernetes" "$project/"
  export AUTARK8S_PLATFORM=$repo/kubernetes REPO_ROOT=$project HOME=$BATS_TEST_TMPDIR
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX
  cd "$project"
}

# every_signal <write>: a cluster "all-<write>" alone in the project, with every signal and the given way to write.
every_signal() {
  local d=$project/kubernetes/all-$1
  find "$project/kubernetes" -mindepth 1 -maxdepth 1 -not -name settings -exec rm -rf {} +
  mkdir -p "$d/controllers"
  cat >"$d/kustomization.yaml" <<YAML
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - cluster-vars.yaml
  - ../settings
  - all-$1.autark8s.yaml
YAML
  printf 'apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: cluster-vars\n  namespace: flux-system\ndata:\n  CLUSTER_NAME: all-%s\n' "$1" >"$d/cluster-vars.yaml"
  cp "$repo/fixture-projects/forgejo/kubernetes/ci/ci.autark8s.yaml" "$d/all-$1.autark8s.yaml"
  cat >"$d/controllers/kustomization.yaml" <<YAML
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - ../../autark8s/controllers/alloy
components:
  - ../../autark8s/controllers/alloy/signals/metrics
  - ../../autark8s/controllers/alloy/signals/logs
  - ../../autark8s/controllers/alloy/signals/audit
  - ../../autark8s/controllers/alloy/signals/traces
  - ../../autark8s/controllers/alloy/write/$1
YAML
}

# env_of <cluster> <release> <variable>: the variable's value in the release's built values.
env_of() {
  local w
  w=$BATS_TEST_TMPDIR/tree.$1
  [ -d "$w" ] || compose_cluster "$1" "$w"
  kustomize build "$w/kubernetes/$1/controllers" | yq -N "select(.kind == \"HelmRelease\" and .metadata.name == \"$2\") | .spec.values.alloy.extraEnv[] | select(.name == \"$3\") | .value"
}

# built <cluster> <kind> <name> <yq expression>: the expression on the object in the cluster's controllers build.
built() {
  local w
  w=$BATS_TEST_TMPDIR/tree.$1
  [ -d "$w" ] || compose_cluster "$1" "$w"
  kustomize build "$w/kubernetes/$1/controllers" | yq -N "select(.kind == \"$2\" and .metadata.name == \"$3\") | $4"
}

@test "every signal with the local writer is valid Alloy" {
  every_signal local
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$project" --only alloy-syntax
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

@test "every signal with the remote writer is valid Alloy" {
  every_signal remote
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$project" --only alloy-syntax
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

@test "ci's two Alloy releases read the ingest URL, and the egress policy its host, from the common settings" {
  [ "$(env_of ci alloy ALLOY_INGEST_URL)" = '${OBSERVABILITY_REMOTE_URL}' ]
  [ "$(env_of ci alloy-rules ALLOY_INGEST_URL)" = '${OBSERVABILITY_REMOTE_URL}' ]
  [ "$(built ci CiliumNetworkPolicy alloy-egress-to-ingest '.spec.egress[0].toFQDNs[0].matchName')" = '${OBSERVABILITY_REMOTE_HOST}' ]
}

@test "observability's Alloy writes to its own backends, with no ingest address or credential" {
  [ -z "$(env_of observability alloy ALLOY_INGEST_URL)" ]
  [ -z "$(env_of observability alloy ALLOY_INGEST_USERNAME)" ]
  run built observability ConfigMap alloy-node '.data["write.alloy"]'
  [[ "$output" == *"mimir-gateway.lgtm.svc.cluster.local"* ]]
  [[ "$output" != *ALLOY_INGEST* ]]
}

# A release with no rules of its own gets the chart's, which grant both, so none counts as "*".
@test "neither Alloy release may read Secrets or ConfigMaps" {
  local cluster release
  local reads='[(.spec.values.rbac.rules // [{"resources": ["*"]}])[], (.spec.values.rbac.clusterRules // [])[]]
    | [.[].resources[] | select(test("^(secrets|configmaps|[*])$"))]'
  for cluster in ci observability; do
    for release in alloy alloy-rules; do
      run built "$cluster" HelmRelease "$release" ".metadata.name + \" reads: \" + ($reads | join(\", \"))"
      echo "$cluster: $output"
      [ "$output" = "$release reads: " ]
    done
  done
}
