#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the settings the observability stack reads: its object store (the
# ConfigMap object-storage in the cluster's folder), the domain (dns.infra.zone, in cluster-vars.yaml) and
# the OpenID Connect provider (operator-oidc-vars.yaml) each reach every manifest that uses them.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  source "$repo/autark8s-tools/lib/lib.sh"
  project=$BATS_TEST_TMPDIR/project
  mkdir "$project"
  cp -R "$repo/fixture-projects/forgejo/autark8s.yaml" "$repo/fixture-projects/forgejo/kubernetes" "$project/"
  export AUTARK8S_PLATFORM=$repo/kubernetes REPO_ROOT=$project HOME=$BATS_TEST_TMPDIR project
  export -f built compose_cluster platform_dir project_root die
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX
  cd "$project"
}

# built <layer> <cluster>: the cluster's layer folder, composed with the platform, built with Flux's substitution from the
# settings of the layer's Kustomization. An object that opts out (substitute: disabled) is left as built.
built() {
  local vars out w
  w=$(mktemp -d "$BATS_TEST_TMPDIR/tree.XXXXXX")
  compose_cluster "$2" "$w" || return 1
  mapfile -t vars < <(yq -N '.data | to_entries | .[] | .key + "=" + .value' "$project/kubernetes/$2/cluster-vars.yaml" "$project"/kubernetes/settings/*-vars.yaml)
  out=$(kustomize build "$w/kubernetes/$2/$1")
  rm -rf -- "$w"
  {
    yq 'select(.metadata.annotations["kustomize.toolkit.fluxcd.io/substitute"] != "disabled")' <<<"$out" | env -i "${vars[@]}" "$(command -v flux)" envsubst --strict
    echo '---'
    yq 'select(.metadata.annotations["kustomize.toolkit.fluxcd.io/substitute"] == "disabled")' <<<"$out"
  }
}

# set_cluster_var <cluster> <key> <value>: a key of the cluster's cluster-vars.yaml, where sync writes DNS_DOMAIN.
set_cluster_var() { yq -i ".data.$2 = \"$3\"" "$project/kubernetes/$1/cluster-vars.yaml"; }

set_var() { yq -i ".data.$2 = \"$3\"" "$project/kubernetes/settings/$1-vars.yaml"; }

@test "Mimir, Loki and Tempo take the object store from the ConfigMap" {
  run bash -c "built apps observability | yq -N 'select(.kind == \"HelmRelease\" and (.metadata.name == \"mimir\" or .metadata.name == \"loki\" or .metadata.name == \"tempo\")) | .metadata.name + \" \" + ([.. | select(tag == \"!!map\" and has(\"configMapRef\")) | .configMapRef.name] | join(\",\"))'"
  [ "$status" -eq 0 ]
  [ "$(grep -c ' object-storage$' <<<"$output")" -eq 3 ]
}

@test "the domain, and the ingest host rendered from it, reach the ingest and Grafana listeners, their certificates, Grafana's address and Radar's callback" {
  set_cluster_var observability DNS_DOMAIN sentinel.example.org
  set_var observability OBSERVABILITY_REMOTE_URL https://observability.sentinel.example.org
  set_var observability OBSERVABILITY_REMOTE_HOST observability.sentinel.example.org
  run bash -c "built apps observability | yq -N '[select(.kind == \"ListenerSet\").spec.listeners[].hostname, select(.kind == \"Certificate\").spec.dnsNames[], select(.kind == \"ConfigMap\" and .metadata.name == \"grafana-settings\").data.GF_SERVER_ROOT_URL, select(.kind == \"ConfigMap\" and .metadata.name == \"radar-oidc-values\").data[\"values.yaml\"]] | .[]' | grep -c 'sentinel.example.org'"
  [ "$output" -eq 8 ]
  run bash -c "built apps observability | grep -c 'infra.example.com'"
  [ "$output" = 0 ]
}

@test "the OIDC settings reach Grafana's ConfigMap, Radar's values and both egress policies" {
  set_var operator-oidc OIDC_ISSUER_URL https://sentinel.example.org
  set_var operator-oidc OIDC_HOST sentinel.example.org
  set_var operator-oidc GRAFANA_OIDC_AUTH_URL https://sentinel.example.org/authorize
  set_var operator-oidc OIDC_GROUPS_CLAIM sentinel-groups
  run bash -c "built apps observability | yq -N 'select(.kind == \"ConfigMap\" and .metadata.name == \"grafana-settings\") | .data | .GF_AUTH_GENERIC_OAUTH_AUTH_URL + \" \" + .GF_AUTH_GENERIC_OAUTH_GROUPS_ATTRIBUTE_PATH'"
  [ "$output" = "https://sentinel.example.org/authorize sentinel-groups" ]
  run bash -c "built apps observability | yq -N 'select(.kind == \"ConfigMap\" and .metadata.name == \"radar-oidc-values\") | .data[\"values.yaml\"]' | yq '.auth.oidc | .issuerURL + \" \" + .groupsClaim'"
  [ "$output" = "https://sentinel.example.org sentinel-groups" ]
  run bash -c "built apps observability | yq -N 'select(.kind == \"CiliumNetworkPolicy\" and (.metadata.name == \"grafana\" or .metadata.name == \"radar-egress\")) | .spec.egress[].toFQDNs[].matchName' | grep -c '^sentinel.example.org$'"
  [ "$output" -eq 2 ]
}

@test "the prefix reaches the role bindings' groups, and each app signs in as its own client" {
  set_var operator-oidc OIDC_PREFIX "sentinel:"
  set_var operator-oidc GRAFANA_OIDC_CLIENT_ID sentinel-grafana
  set_var operator-oidc RADAR_OIDC_CLIENT_ID sentinel-radar
  run bash -c "built configs observability | yq -N 'select(.kind == \"ClusterRoleBinding\" and (.metadata.name == \"oidc-admin\" or .metadata.name == \"oidc-developer\")) | .subjects[0].name'"
  [ "$output" = "$(printf 'sentinel:admin\nsentinel:developer')" ]
  run bash -c "built apps observability | yq -N 'select(.kind == \"ConfigMap\" and .metadata.name == \"grafana-settings\") | .data.GF_AUTH_GENERIC_OAUTH_CLIENT_ID'"
  [ "$output" = sentinel-grafana ]
  run bash -c "built apps observability | yq -N 'select(.kind == \"ConfigMap\" and .metadata.name == \"radar-oidc-values\") | .data[\"values.yaml\"]' | yq '.auth.oidc.clientID'"
  [ "$output" = sentinel-radar ]
}

@test "Grafana has no password login unless the opt-in patch is listed, and the patch turns both settings off" {
  run bash -c "built apps observability | yq -N 'select(.kind == \"ConfigMap\" and .metadata.name == \"grafana-settings\") | .data.GF_AUTH_DISABLE_LOGIN_FORM + \" \" + .data.GF_SECURITY_DISABLE_INITIAL_ADMIN_CREATION'"
  [ "$output" = "true true" ]
  yq -i '.patches += [{"path": "grafana-local-admin.yaml", "target": {"kind": "ConfigMap", "name": "grafana-settings"}}]' "$project/kubernetes/observability/apps/lgtm/kustomization.yaml"
  run bash -c "built apps observability | yq -N 'select(.kind == \"ConfigMap\" and .metadata.name == \"grafana-settings\") | .data.GF_AUTH_DISABLE_LOGIN_FORM + \" \" + .data.GF_SECURITY_DISABLE_INITIAL_ADMIN_CREATION'"
  [ "$output" = "false false" ]
}
