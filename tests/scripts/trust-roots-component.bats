#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the trust-roots part and its callers' Component, on the fixture project, which names a root,
# and on the repo's platform files.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  source "$repo/scripts/lib/lib.sh"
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
  compose_cluster "$w"
  kustomize build "$w/kubernetes/$1/$2"
}

# without_callers <cluster> [layer]: takes the callers' Component out of the cluster's layer, apps by default.
without_callers() {
  C=$callers yq -i '.components |= map(select(. != strenv(C))) | del(select(.components == []).components)' \
    "$project/kubernetes/$1/${2:-apps}/kustomization.yaml"
}

# release <name> <yq expression>: the expression on that HelmRelease in the build on stdin.
release() {
  yq -N "select(.kind == \"HelmRelease\" and .metadata.name == \"$1\") | $2"
}

# loki, mimir, tempo <yq expression>: the expression on that app's HelmRelease in the build on stdin.
loki() { release loki "$1"; }
mimir() { release mimir "$1"; }
tempo() { release tempo "$1"; }

# snapshot <yq expression>: the expression on the pod spec of the OpenBao snapshot job in the build on stdin.
snapshot() {
  yq -N "select(.kind == \"CronJob\" and .metadata.name == \"openbao-snapshot\") | .spec.jobTemplate.spec.template.spec | $1"
}

# stores <yq expression>: the expression on each Postgres object store in the build on stdin.
stores() {
  yq -N "select(.kind == \"ObjectStore\") | $1"
}

# add_store <name> <namespace> <yq expression>: an object store of the production cluster's own, in its forgejo app, shaped by the expression.
add_store() {
  N=$1 NS=$2 yq -n '.apiVersion = "barmancloud.cnpg.io/v1" | .kind = "ObjectStore" | .metadata.name = strenv(N) |
    .metadata.namespace = strenv(NS) | .spec.configuration.destinationPath = "s3://own/" | '"$3" \
    >"$project/kubernetes/production/apps/forgejo/$1-store.yaml"
  F=$1-store.yaml yq -i '.resources += [strenv(F)]' "$project/kubernetes/production/apps/forgejo/kustomization.yaml"
}

# own_store <name> <yq expression>: the expression on that object store's configuration in the build on stdin.
own_store() {
  N=$1 stores "select(.metadata.name == strenv(N)) | .spec.configuration | $2"
}

# patch_snapshot <json patch>: a patch of the production cluster's own on the snapshot job.
patch_snapshot() {
  P=$1 yq -i '.patches += [{"target": {"kind": "CronJob", "name": "openbao-snapshot"}, "patch": strenv(P)}]' \
    "$project/kubernetes/production/controllers/openbao/kustomization.yaml"
}

# patch_release <name> <json patch>: a patch of the cluster's own on the release, in the observability cluster's lgtm.
patch_release() {
  P=$2 N=$1 yq -i '.patches += [{"target": {"kind": "HelmRelease", "name": strenv(N)}, "patch": strenv(P)}]' \
    "$project/kubernetes/observability/apps/lgtm/kustomization.yaml"
}

@test "every fixture cluster lists the callers in its controllers and apps layers" {
  for c in ci observability production; do
    for layer in controllers apps; do
      C=$callers yq -e '.components[] | select(. == strenv(C))' "$project/kubernetes/$c/$layer/kustomization.yaml"
    done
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

@test "a cluster without Loki, Mimir and Tempo builds the same with the callers as without" {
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

@test "the Bundle also writes the Secret autark8s-trust-roots, and the HelmRelease authorizes that Secret alone" {
  built=$(build observability controllers)
  [ "$(yq -N 'select(.kind == "Bundle") | .metadata.name + "/" + .spec.target.secret.key' <<<"$built")" = autark8s-trust-roots/bundle.pem ]
  [ "$(release trust-manager '.spec.values.secretTargets.enabled' <<<"$built")" = true ]
  [ "$(release trust-manager '.spec.values.secretTargets.authorizedSecrets[]' <<<"$built")" = autark8s-trust-roots ]
  [ "$(release trust-manager '.spec.values.secretTargets | has("authorizedSecretsAll")' <<<"$built")" = false ]
}

@test "trust-manager's CRD comes with the part, and its chart installs none" {
  built=$(build observability controllers)
  [ "$(yq -N 'select(.kind == "CustomResourceDefinition") | .metadata.name' <<<"$built" | grep -c '^bundles.trust.cert-manager.io$')" = 1 ]
  [ "$(yq -N 'select(.kind == "HelmRelease" and .metadata.name == "trust-manager") | .spec.values.crds.enabled' <<<"$built")" = false ]
}

@test "with the callers, Mimir's object store reads the bundle in every block, and every Mimir pod mounts it" {
  built=$(build observability apps)
  [ "$(mimir '.spec.values.mimir.structuredConfig.common.storage.s3.http.tls_ca_path' <<<"$built")" = /etc/trust-roots/bundle.pem ]
  [ "$(mimir '.spec.values.global.extraVolumes[] | select(.name == "trust-roots") | .configMap.name' <<<"$built")" = autark8s-trust-roots ]
  [ "$(mimir '.spec.values.global.extraVolumeMounts[] | select(.name == "trust-roots") | .mountPath' <<<"$built")" = /etc/trust-roots ]
}

@test "with the callers, a volume, a mount and an http key the cluster gives Mimir stay" {
  patch_release mimir '[{"op": "add", "path": "/spec/values/global/extraVolumes/-", "value": {"name": "own", "emptyDir": {}}},
    {"op": "add", "path": "/spec/values/global/extraVolumeMounts/-", "value": {"name": "own", "mountPath": "/own"}},
    {"op": "add", "path": "/spec/values/mimir/structuredConfig/common/storage/s3/http", "value": {"idle_conn_timeout": "5m"}}]'
  built=$(build observability apps)
  [ "$(mimir '.spec.values.global.extraVolumes[].name' <<<"$built")" = $'own\ntrust-roots' ]
  [ "$(mimir '.spec.values.global.extraVolumeMounts[].name' <<<"$built")" = $'own\ntrust-roots' ]
  [ "$(mimir '.spec.values.mimir.structuredConfig.common.storage.s3.http.idle_conn_timeout' <<<"$built")" = 5m ]
  [ "$(mimir '.spec.values.mimir.structuredConfig.common.storage.s3.http.tls_ca_path' <<<"$built")" = /etc/trust-roots/bundle.pem ]
}

@test "with the callers, a component's own volumes in Mimir are as without them" {
  with=$(build observability apps)
  without_callers observability
  without=$(build observability apps)
  [ "$(mimir '.spec.values.alertmanager.extraVolumes' <<<"$with")" = "$(mimir '.spec.values.alertmanager.extraVolumes' <<<"$without")" ]
  [ "$(mimir '.spec.values.alertmanager.extraVolumes | length' <<<"$with")" != 0 ]
}

@test "without the callers, Mimir has no bundle and no CA" {
  without_callers observability
  built=$(build observability apps)
  [ "$(mimir '.spec.values | to_yaml | contains("trust-roots")' <<<"$built")" = false ]
  [ "$(mimir '.spec.values.mimir.structuredConfig.common.storage.s3 | has("http")' <<<"$built")" = false ]
}

@test "the base gives Mimir no CA and only empty lists to add to" {
  built=$(kustomize build "$repo/kubernetes/apps/lgtm")
  [ "$(mimir '.spec.values.mimir.structuredConfig.common.storage.s3 | has("http")' <<<"$built")" = false ]
  [ "$(mimir '.spec.values.global.extraVolumes | length' <<<"$built")" = 0 ]
  [ "$(mimir '.spec.values.global.extraVolumeMounts | length' <<<"$built")" = 0 ]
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

@test "with the callers, the snapshot job's upload mounts the bundle and the AWS CLI reads it" {
  built=$(build production controllers)
  [ "$(snapshot '.volumes[] | select(.name == "trust-roots") | .configMap.name' <<<"$built")" = autark8s-trust-roots ]
  [ "$(snapshot '.containers[] | select(.name == "upload") | .volumeMounts[] | select(.name == "trust-roots") | .mountPath' <<<"$built")" = /etc/trust-roots ]
  [ "$(snapshot '.containers[] | select(.name == "upload") | .env[] | select(.name == "AWS_CA_BUNDLE") | .value' <<<"$built")" = /etc/trust-roots/bundle.pem ]
}

@test "with the callers, the container that talks to OpenBao is as without them" {
  with=$(build production controllers | snapshot '.initContainers')
  without_callers production controllers
  [ "$with" = "$(build production controllers | snapshot '.initContainers')" ]
}

@test "with the callers, a volume, a mount and a variable the cluster gives the snapshot job stay" {
  patch_snapshot '[{"op": "add", "path": "/spec/jobTemplate/spec/template/spec/volumes/-", "value": {"name": "own", "emptyDir": {}}},
    {"op": "add", "path": "/spec/jobTemplate/spec/template/spec/containers/0/volumeMounts/-", "value": {"name": "own", "mountPath": "/own"}},
    {"op": "add", "path": "/spec/jobTemplate/spec/template/spec/containers/0/env/-", "value": {"name": "OWN", "value": "1"}}]'
  built=$(build production controllers)
  [ "$(snapshot '.volumes[].name' <<<"$built")" = $'snapshots\ntmp\nown\ntrust-roots' ]
  [ "$(snapshot '.containers[0].volumeMounts[].name' <<<"$built")" = $'snapshots\ntmp\nown\ntrust-roots' ]
  [ "$(snapshot '.containers[0].env[].name' <<<"$built" | tail -2)" = $'OWN\nAWS_CA_BUNDLE' ]
}

@test "without the callers, the snapshot job builds as the platform's base has it" {
  without_callers production controllers
  diff <(build production controllers | snapshot '.') <(kustomize build "$repo/kubernetes/controllers/openbao" | snapshot '.')
}

@test "with the callers, every Postgres object store a starter writes names the bundle's Secret as its endpoint CA" {
  built=$(build production apps)
  ids=$(grep -rl '^kind: ObjectStore' "$repo/cli/internal/component/starters" | xargs yq -N 'select(.kind == "ObjectStore") | .metadata.namespace + "/" + .metadata.name')
  [ -n "$ids" ]
  for id in $ids; do
    [ "$(I=$id stores 'select(.metadata.namespace + "/" + .metadata.name == strenv(I)) | .spec.configuration.endpointCA.name + "/" + .spec.configuration.endpointCA.key' <<<"$built")" = \
      autark8s-trust-roots/bundle.pem ]
  done
  [ "$(stores 'select(.metadata.name == "db-postgres") | .spec.configuration.destinationPath' <<<"$built")" = s3://forgejo-db/ ]
}

@test "with the callers, a labelled store of the cluster's own, of any name and namespace, names the bundle's Secret" {
  add_store other elsewhere '.metadata.labels["autark8s.org/trust-roots"] = "true"'
  [ "$(build production apps | own_store other '.endpointCA.name + "/" + .endpointCA.key')" = autark8s-trust-roots/bundle.pem ]
}

@test "with the callers, a starter's store whose label is taken off keeps the endpoint CA set on it" {
  yq -i 'del(.metadata.labels) | .spec.configuration.endpointCA = {"name": "own-ca", "key": "ca.crt"}' \
    "$project/kubernetes/production/apps/forgejo/db-postgres/objectstore.yaml"
  [ "$(build production apps | own_store db-postgres '.endpointCA.name')" = own-ca ]
}

@test "without the callers, a labelled store has no endpoint CA" {
  add_store other elsewhere '.metadata.labels["autark8s.org/trust-roots"] = "true"'
  without_callers production
  [ "$(build production apps | own_store other 'has("endpointCA")')" = false ]
}

@test "without the callers, the Postgres object store has no endpoint CA, and only that differs" {
  with=$(build production apps | stores 'del(.spec.configuration.endpointCA)')
  without_callers production
  built=$(build production apps)
  [ "$(stores '.spec.configuration | has("endpointCA")' <<<"$built")" = false ]
  [ "$with" = "$(stores '.' <<<"$built")" ]
}

@test "with the callers, an endpoint CA set on a labelled starter's store gives way to the bundle's Secret" {
  yq -i '.spec.configuration.endpointCA = {"name": "own-ca", "key": "ca.crt"}' "$project/kubernetes/production/apps/forgejo/db-postgres/objectstore.yaml"
  [ "$(build production apps | stores '.spec.configuration.endpointCA.name')" = autark8s-trust-roots ]
}
