#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the Alloy base, its signal and write components, and the ingest
# address a writer cluster reads. They run on a copy of the controllers tree.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$BATS_TEST_TMPDIR/fx
  mkdir -p "$fx/kubernetes/infrastructure"
  cp -r "$repo/kubernetes/infrastructure/controllers" "$fx/kubernetes/infrastructure/"
  c=$fx/kubernetes/infrastructure/controllers
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX
}

# every_signal <write>: an overlay "all-<write>" with every signal and the given way to write.
every_signal() {
  mkdir -p "$c/all-$1"
  cat >"$c/all-$1/kustomization.yaml" <<YAML
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - ../base/alloy
components:
  - ../base/alloy/signals/metrics
  - ../base/alloy/signals/logs
  - ../base/alloy/signals/audit
  - ../base/alloy/signals/traces
  - ../base/alloy/write/$1
YAML
}

# env_of <overlay> <release> <variable>: the variable's value in the release's built values.
env_of() {
  kustomize build "$c/$1" | yq -N "select(.kind == \"HelmRelease\" and .metadata.name == \"$2\") | .spec.values.alloy.extraEnv[] | select(.name == \"$3\") | .value"
}

@test "every signal with the local writer is valid Alloy" {
  every_signal local
  run "$repo/autark8s-tools/bin/autark8s-check" --checks "$repo/scripts/check.d" --root "$fx" --only alloy-syntax
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

@test "every signal with the remote writer is valid Alloy" {
  every_signal remote
  run "$repo/autark8s-tools/bin/autark8s-check" --checks "$repo/scripts/check.d" --root "$fx" --only alloy-syntax
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

@test "ci's two Alloy releases read the ingest address, under DNS_DOMAIN, from the egress policy" {
  [ "$(yq '.spec.egress[0].toFQDNs[0].matchName' "$c/base/alloy/write/remote/egress-to-ingest.yaml")" = 'observability.${DNS_DOMAIN}' ]
  addr=$(yq '.spec.egress[0].toFQDNs[0].matchName' "$c/base/alloy/write/remote/egress-to-ingest.yaml")
  [ "$(env_of ci alloy ALLOY_INGEST_HOST)" = "$addr" ]
  [ "$(env_of ci alloy-rules ALLOY_INGEST_HOST)" = "$addr" ]
}

@test "changing the egress policy's host changes the address ci's Alloy writes to" {
  yq -i '.spec.egress[0].toFQDNs[0].matchName = "ingest.${DNS_DOMAIN}"' "$c/base/alloy/write/remote/egress-to-ingest.yaml"
  [ "$(env_of ci alloy ALLOY_INGEST_HOST)" = 'ingest.${DNS_DOMAIN}' ]
  [ "$(env_of ci alloy-rules ALLOY_INGEST_HOST)" = 'ingest.${DNS_DOMAIN}' ]
  run bash -c 'kustomize build "$1" | yq -N "select(.kind == \"CiliumNetworkPolicy\" and .metadata.name == \"alloy-egress-to-ingest\") | .spec.egress[0].toFQDNs[0].matchName"' _ "$c/ci"
  [ "$output" = 'ingest.${DNS_DOMAIN}' ]
}

@test "ci's Alloy takes its credential from the Secret alloy-ingest" {
  run bash -c 'kustomize build "$1" | yq -N "select(.kind == \"Secret\" and .metadata.name == \"alloy-ingest\") | .metadata.namespace + \" \" + (.stringData | keys | join(\",\"))"' _ "$c/ci"
  [ "$output" = "alloy password,username" ]
}

@test "observability's Alloy writes to its own backends, with no ingest address or credential" {
  [ -z "$(env_of observability alloy ALLOY_INGEST_HOST)" ]
  [ -z "$(env_of observability alloy ALLOY_INGEST_USERNAME)" ]
  run bash -c 'kustomize build "$1" | yq -N "select(.kind == \"ConfigMap\" and .metadata.name == \"alloy-node\") | .data[\"write.alloy\"]"' _ "$c/observability"
  [[ "$output" == *"mimir-gateway.lgtm.svc.cluster.local"* ]]
  [[ "$output" != *ALLOY_INGEST* ]]
}
