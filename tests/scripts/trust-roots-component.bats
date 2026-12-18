#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the trust-roots part and its callers' Component, on the fixture project, which names a root,
# and on the repo's platform files.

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

callers=../../autark8s/controllers/trust-roots/callers

# build <cluster> <layer>: the layer's build, in a tree composed from the project as it is now.
build() {
  local w=$BATS_TEST_TMPDIR/tree
  rm -rf "$w"
  compose_cluster "$1" "$w"
  kustomize build "$w/kubernetes/$1/$2"
}

# without_callers <cluster>: takes the callers' Component out of the cluster's apps layer.
without_callers() {
  C=$callers yq -i '.components |= map(select(. != strenv(C))) | del(select(.components == []).components)' \
    "$project/kubernetes/$1/apps/kustomization.yaml"
}

# loki <yq expression>: the expression on Loki's HelmRelease in the build on stdin.
loki() {
  yq -N "select(.kind == \"HelmRelease\" and .metadata.name == \"loki\") | $1"
}

@test "every fixture cluster lists the callers in its apps layer" {
  for c in ci observability production; do
    C=$callers yq -e '.components[] | select(. == strenv(C))' "$project/kubernetes/$c/apps/kustomization.yaml"
  done
}

@test "with the callers, Loki mounts the bundle and its object store reads it" {
  built=$(build observability apps)
  [ "$(loki '.spec.values.loki.storage.s3.http_config.ca_file' <<<"$built")" = /etc/trust-roots/bundle.pem ]
  [ "$(loki '.spec.values.singleBinary.extraVolumes[] | select(.name == "trust-roots") | .configMap.name' <<<"$built")" = autark8s-trust-roots ]
  [ "$(loki '.spec.values.singleBinary.extraVolumeMounts[] | select(.name == "trust-roots") | .mountPath' <<<"$built")" = /etc/trust-roots ]
}

@test "with the callers, a volume and a mount the cluster gives Loki stay" {
  P='[{"op": "add", "path": "/spec/values/singleBinary/extraVolumes/-", "value": {"name": "own", "emptyDir": {}}},
    {"op": "add", "path": "/spec/values/singleBinary/extraVolumeMounts/-", "value": {"name": "own", "mountPath": "/own"}}]' \
    yq -i '.patches += [{"target": {"kind": "HelmRelease", "name": "loki"}, "patch": strenv(P)}]' \
    "$project/kubernetes/observability/apps/lgtm/kustomization.yaml"
  built=$(build observability apps)
  [ "$(loki '.spec.values.singleBinary.extraVolumes[].name' <<<"$built")" = $'own\ntrust-roots' ]
  [ "$(loki '.spec.values.singleBinary.extraVolumeMounts[].name' <<<"$built")" = $'own\ntrust-roots' ]
}

@test "with the callers, an http_config key the cluster gives Loki stays" {
  P='[{"op": "add", "path": "/spec/values/loki/storage/s3/http_config", "value": {"idle_conn_timeout": "5m"}}]' \
    yq -i '.patches += [{"target": {"kind": "HelmRelease", "name": "loki"}, "patch": strenv(P)}]' \
    "$project/kubernetes/observability/apps/lgtm/kustomization.yaml"
  built=$(build observability apps)
  [ "$(loki '.spec.values.loki.storage.s3.http_config.idle_conn_timeout' <<<"$built")" = 5m ]
  [ "$(loki '.spec.values.loki.storage.s3.http_config.ca_file' <<<"$built")" = /etc/trust-roots/bundle.pem ]
}

@test "without the callers, Loki builds as the platform's base has it" {
  without_callers observability
  diff <(build observability apps | loki '.') <(kustomize build "$repo/kubernetes/apps/lgtm" | loki '.')
}

@test "the base gives Loki no CA and only empty lists to add to" {
  built=$(kustomize build "$repo/kubernetes/apps/lgtm")
  [ "$(loki '.spec.values.loki.storage.s3 | has("http_config")' <<<"$built")" = false ]
  [ "$(loki '.spec.values.singleBinary.extraVolumes | length' <<<"$built")" = 0 ]
  [ "$(loki '.spec.values.singleBinary.extraVolumeMounts | length' <<<"$built")" = 0 ]
}

@test "a cluster without Loki builds the same with the callers as without" {
  with=$(build ci apps)
  without_callers ci
  [ "$with" = "$(build ci apps)" ]
}

@test "the Bundle takes the public roots and the project's, from the ConfigMap cluster sync writes" {
  built=$(build observability controllers)
  [ "$(yq -N 'select(.kind == "Bundle") | .spec.sources[0].useDefaultCAs' <<<"$built")" = true ]
  [ "$(yq -N 'select(.kind == "Bundle") | .spec.sources[1].configMap.name + "/" + .spec.sources[1].configMap.key' <<<"$built")" = project-roots/roots.pem ]
  [ "$(yq -N 'select(.kind == "Bundle") | .spec.target.configMap.key' <<<"$built")" = bundle.pem ]
  [ "$(yq -N 'select(.kind == "Bundle") | .spec.target | has("namespaceSelector")' <<<"$built")" = false ]
  [ "$(yq -N 'select(.kind == "ConfigMap" and .metadata.name == "project-roots" and .metadata.namespace == "trust-manager") | .data["roots.pem"]' <<<"$built")" = \
    "$(cat "$repo/fixture-projects/forgejo/trust/fixture-root.pem")" ]
}

@test "trust-manager's CRD comes with the part, and its chart installs none" {
  built=$(build observability controllers)
  [ "$(yq -N 'select(.kind == "CustomResourceDefinition") | .metadata.name' <<<"$built" | grep -c '^bundles.trust.cert-manager.io$')" = 1 ]
  [ "$(yq -N 'select(.kind == "HelmRelease" and .metadata.name == "trust-manager") | .spec.values.crds.enabled' <<<"$built")" = false ]
}
