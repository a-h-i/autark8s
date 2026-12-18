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

# release <name> <yq expression>: the expression on that HelmRelease in the build on stdin.
release() {
  yq -N "select(.kind == \"HelmRelease\" and .metadata.name == \"$1\") | $2"
}

# loki, mimir, tempo <yq expression>: the expression on that app's HelmRelease in the build on stdin.
loki() { release loki "$1"; }
mimir() { release mimir "$1"; }
tempo() { release tempo "$1"; }

# patch_release <name> <json patch>: a patch of the cluster's own on the release, in the observability cluster's lgtm.
patch_release() {
  P=$2 N=$1 yq -i '.patches += [{"target": {"kind": "HelmRelease", "name": strenv(N)}, "patch": strenv(P)}]' \
    "$project/kubernetes/observability/apps/lgtm/kustomization.yaml"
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

mimir_pods="ingester store_gateway compactor querier ruler alertmanager"

@test "with the callers, Mimir's object store reads the bundle in every block, and each pod that reaches it mounts it" {
  built=$(build observability apps)
  [ "$(mimir '.spec.values.mimir.structuredConfig.common.storage.s3.http.tls_ca_path' <<<"$built")" = /etc/trust-roots/bundle.pem ]
  for c in $mimir_pods; do
    [ "$(mimir ".spec.values.$c.extraVolumes[] | select(.name == \"trust-roots\") | .configMap.name" <<<"$built")" = autark8s-trust-roots ]
    [ "$(mimir ".spec.values.$c.extraVolumeMounts[] | select(.name == \"trust-roots\") | .mountPath" <<<"$built")" = /etc/trust-roots ]
  done
}

@test "with the callers, a volume, a mount and an http key the cluster gives Mimir stay" {
  patch_release mimir '[{"op": "add", "path": "/spec/values/ingester/extraVolumes/-", "value": {"name": "own", "emptyDir": {}}},
    {"op": "add", "path": "/spec/values/ingester/extraVolumeMounts/-", "value": {"name": "own", "mountPath": "/own"}},
    {"op": "add", "path": "/spec/values/mimir/structuredConfig/common/storage/s3/http", "value": {"idle_conn_timeout": "5m"}}]'
  built=$(build observability apps)
  [ "$(mimir '.spec.values.ingester.extraVolumes[].name' <<<"$built")" = $'own\ntrust-roots' ]
  [ "$(mimir '.spec.values.ingester.extraVolumeMounts[].name' <<<"$built")" = $'own\ntrust-roots' ]
  [ "$(mimir '.spec.values.mimir.structuredConfig.common.storage.s3.http.idle_conn_timeout' <<<"$built")" = 5m ]
  [ "$(mimir '.spec.values.mimir.structuredConfig.common.storage.s3.http.tls_ca_path' <<<"$built")" = /etc/trust-roots/bundle.pem ]
}

@test "with the callers, Alertmanager keeps the volumes the fixture's own patch gives it" {
  built=$(build observability apps)
  [ "$(mimir '.spec.values.alertmanager.extraVolumes[].name' <<<"$built")" = $'alertmanager-configs\nalertmanager-rendered\nalertmanager-slack\nalertmanager-dead-mans-switch\ntrust-roots' ]
}

@test "without the callers, Mimir has no bundle and no CA, and the cluster's own settings stay" {
  without_callers observability
  built=$(build observability apps)
  [ "$(mimir '.spec.values | to_yaml | contains("trust-roots")' <<<"$built")" = false ]
  [ "$(mimir '.spec.values.mimir.structuredConfig.common.storage.s3 | has("http")' <<<"$built")" = false ]
  [ "$(mimir '.spec.values.alertmanager.extraVolumes | length' <<<"$built")" = 4 ]
}

@test "the base gives Mimir no CA and only empty lists to add to" {
  built=$(kustomize build "$repo/kubernetes/apps/lgtm")
  [ "$(mimir '.spec.values.mimir.structuredConfig.common.storage.s3 | has("http")' <<<"$built")" = false ]
  for c in $mimir_pods; do
    [ "$(mimir ".spec.values.$c.extraVolumes | length" <<<"$built")" = 0 ]
    [ "$(mimir ".spec.values.$c.extraVolumeMounts | length" <<<"$built")" = 0 ]
  done
}

@test "with the callers, Tempo mounts the bundle and its object store reads it" {
  built=$(build observability apps)
  [ "$(tempo '.spec.values.tempo.storage.trace.s3.tls_ca_path' <<<"$built")" = /etc/trust-roots/bundle.pem ]
  [ "$(tempo '.spec.values.extraVolumes[] | select(.name == "trust-roots") | .configMap.name' <<<"$built")" = autark8s-trust-roots ]
  [ "$(tempo '.spec.values.tempo.extraVolumeMounts[] | select(.name == "trust-roots") | .mountPath' <<<"$built")" = /etc/trust-roots ]
}

@test "with the callers, a volume, a mount and an s3 key the cluster gives Tempo stay" {
  patch_release tempo '[{"op": "add", "path": "/spec/values/extraVolumes/-", "value": {"name": "own", "emptyDir": {}}},
    {"op": "add", "path": "/spec/values/tempo/extraVolumeMounts/-", "value": {"name": "own", "mountPath": "/own"}},
    {"op": "add", "path": "/spec/values/tempo/storage/trace/s3/insecure", "value": true}]'
  built=$(build observability apps)
  [ "$(tempo '.spec.values.extraVolumes[].name' <<<"$built")" = $'own\ntrust-roots' ]
  [ "$(tempo '.spec.values.tempo.extraVolumeMounts[].name' <<<"$built")" = $'own\ntrust-roots' ]
  [ "$(tempo '.spec.values.tempo.storage.trace.s3.insecure' <<<"$built")" = true ]
  [ "$(tempo '.spec.values.tempo.storage.trace.s3.tls_ca_path' <<<"$built")" = /etc/trust-roots/bundle.pem ]
}

@test "without the callers, Tempo has no bundle and no CA" {
  without_callers observability
  built=$(build observability apps)
  [ "$(tempo '.spec.values | to_yaml | contains("trust-roots")' <<<"$built")" = false ]
  [ "$(tempo '.spec.values.tempo.storage.trace.s3 | has("tls_ca_path")' <<<"$built")" = false ]
}

@test "the base gives Tempo no CA and only empty lists to add to" {
  built=$(kustomize build "$repo/kubernetes/apps/lgtm")
  [ "$(tempo '.spec.values.tempo.storage.trace.s3 | has("tls_ca_path")' <<<"$built")" = false ]
  [ "$(tempo '.spec.values.extraVolumes | length' <<<"$built")" = 0 ]
  [ "$(tempo '.spec.values.tempo.extraVolumeMounts | length' <<<"$built")" = 0 ]
}
