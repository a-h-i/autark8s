#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the settings the observability stack reads: the object store
# (object-storage-vars.yaml), the domain (dns-vars.yaml) and the OpenID Connect
# provider (oidc-vars.yaml) each reach every manifest that uses them.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx"
  cp -r "$repo/kubernetes" "$fx/"
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX
}

# built <layer> <cluster>: the layer's build with Flux's substitution, from the settings of the
# layer's Kustomization. An object that opts out (substitute: disabled) is left as built.
built() {
  local vars out
  mapfile -t vars < <(yq -N '.data | to_entries | .[] | .key + "=" + .value' "$fx/kubernetes/clusters/$2/cluster-vars.yaml" "$fx"/kubernetes/clusters/base/*-vars.yaml)
  out=$(kustomize build "$fx/kubernetes/$1/$2")
  {
    yq 'select(.metadata.annotations["kustomize.toolkit.fluxcd.io/substitute"] != "disabled")' <<<"$out" | env -i "${vars[@]}" "$(command -v flux)" envsubst --strict
    echo '---'
    yq 'select(.metadata.annotations["kustomize.toolkit.fluxcd.io/substitute"] == "disabled")' <<<"$out"
  }
}

set_var() { yq -i ".data.$2 = \"$3\"" "$fx/kubernetes/clusters/base/$1-vars.yaml"; }

@test "the object store's endpoint, region and buckets reach the egress policy and the ConfigMap the backends read" {
  set_var object-storage S3_ENDPOINT s3.sentinel.example.org
  set_var object-storage S3_REGION sentinel-region
  set_var object-storage S3_BUCKET_MIMIR sentinel-mimir
  run bash -c "$(declare -f built); fx=$fx; built apps observability | yq -N 'select(.kind == \"ConfigMap\" and .metadata.name == \"object-storage\") | .data | .S3_ENDPOINT + \" \" + .S3_REGION + \" \" + .S3_BUCKET_MIMIR'"
  [ "$output" = "s3.sentinel.example.org sentinel-region sentinel-mimir" ]
  run bash -c "$(declare -f built); fx=$fx; built infrastructure/configs observability | yq -N 'select(.kind == \"CiliumClusterwideNetworkPolicy\" and .metadata.name == \"egress-to-object-storage\") | .spec.egress[0].toFQDNs[].matchName, .spec.egress[0].toFQDNs[].matchPattern'"
  [[ "$output" == *"s3.sentinel.example.org"* ]]
  [[ "$output" == *'*.s3.sentinel.example.org'* ]]
}

@test "Mimir, Loki and Tempo take the object store from the ConfigMap" {
  run bash -c "$(declare -f built); fx=$fx; built apps observability | yq -N 'select(.kind == \"HelmRelease\" and (.metadata.name == \"mimir\" or .metadata.name == \"loki\" or .metadata.name == \"tempo\")) | .metadata.name + \" \" + ([.. | select(tag == \"!!map\" and has(\"configMapRef\")) | .configMapRef.name] | join(\",\"))'"
  [ "$status" -eq 0 ]
  [ "$(grep -c ' object-storage$' <<<"$output")" -eq 3 ]
}

@test "the domain reaches the ingest and Grafana listeners, their certificates, Grafana's address and Radar's callback" {
  set_var dns DNS_DOMAIN sentinel.example.org
  run bash -c "$(declare -f built); fx=$fx; built apps observability | yq -N '[select(.kind == \"ListenerSet\").spec.listeners[].hostname, select(.kind == \"Certificate\").spec.dnsNames[], select(.kind == \"ConfigMap\" and .metadata.name == \"grafana-settings\").data.GF_SERVER_ROOT_URL, select(.kind == \"ConfigMap\" and .metadata.name == \"radar-oidc-values\").data[\"values.yaml\"]] | .[]' | grep -c 'sentinel.example.org'"
  [ "$output" -eq 8 ]
  run bash -c "$(declare -f built); fx=$fx; built apps observability | grep -c 'infra.example.com'"
  [ "$output" = 0 ]
}

@test "the OIDC settings reach Grafana's ConfigMap, Radar's values and both egress policies" {
  set_var oidc OIDC_ISSUER_URL https://sentinel.example.org
  set_var oidc OIDC_HOST sentinel.example.org
  set_var oidc GRAFANA_OIDC_AUTH_URL https://sentinel.example.org/authorize
  set_var oidc OIDC_GROUPS_CLAIM sentinel-groups
  run bash -c "$(declare -f built); fx=$fx; built apps observability | yq -N 'select(.kind == \"ConfigMap\" and .metadata.name == \"grafana-settings\") | .data | .GF_AUTH_GENERIC_OAUTH_AUTH_URL + \" \" + .GF_AUTH_GENERIC_OAUTH_GROUPS_ATTRIBUTE_PATH'"
  [ "$output" = "https://sentinel.example.org/authorize sentinel-groups" ]
  run bash -c "$(declare -f built); fx=$fx; built apps observability | yq -N 'select(.kind == \"ConfigMap\" and .metadata.name == \"radar-oidc-values\") | .data[\"values.yaml\"]' | yq '.auth.oidc | .issuerURL + \" \" + .groupsClaim'"
  [ "$output" = "https://sentinel.example.org sentinel-groups" ]
  run bash -c "$(declare -f built); fx=$fx; built apps observability | yq -N 'select(.kind == \"CiliumNetworkPolicy\" and (.metadata.name == \"grafana\" or .metadata.name == \"radar-egress\")) | .spec.egress[].toFQDNs[].matchName' | grep -c '^sentinel.example.org$'"
  [ "$output" -eq 2 ]
}

@test "Grafana has no password login unless the opt-in patch is listed, and the patch turns both settings off" {
  run bash -c "$(declare -f built); fx=$fx; built apps observability | yq -N 'select(.kind == \"ConfigMap\" and .metadata.name == \"grafana-settings\") | .data.GF_AUTH_DISABLE_LOGIN_FORM + \" \" + .data.GF_SECURITY_DISABLE_INITIAL_ADMIN_CREATION'"
  [ "$output" = "true true" ]
  yq -i '.patches += [{"path": "grafana-local-admin.yaml", "target": {"kind": "ConfigMap", "name": "grafana-settings"}}]' "$fx/kubernetes/apps/observability/lgtm/kustomization.yaml"
  run bash -c "$(declare -f built); fx=$fx; built apps observability | yq -N 'select(.kind == \"ConfigMap\" and .metadata.name == \"grafana-settings\") | .data.GF_AUTH_DISABLE_LOGIN_FORM + \" \" + .data.GF_SECURITY_DISABLE_INITIAL_ADMIN_CREATION'"
  [ "$output" = "false false" ]
}
