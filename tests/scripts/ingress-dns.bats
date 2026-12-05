#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the DNS and certificate settings (kubernetes/clusters/settings/dns-vars.yaml)
# and what the observability cluster builds from them. They run on a copy of kubernetes/.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$BATS_TEST_TMPDIR/fx
  mkdir -p "$fx"
  cp -r "$repo/kubernetes" "$fx/"
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX
}

# built <layer> <cluster>: the layer's build with Flux's substitution from cluster-vars and the settings of clusters/settings.
built() {
  local vars
  mapfile -t vars < <(yq -N '.data | to_entries | .[] | .key + "=" + .value' "$fx/kubernetes/clusters/$2/cluster-vars.yaml" "$fx"/kubernetes/clusters/settings/*-vars.yaml)
  kustomize build "$fx/kubernetes/infrastructure/$1/$2" | env -i "${vars[@]}" "$(command -v flux)" envsubst --strict
}

# names: external-dns's domain filter and the ingest name Alloy writes to, from ci's layer.
names() {
  built controllers observability | yq -N 'select(.kind == "HelmRelease" and .metadata.name == "external-dns") | .spec.values.domainFilters[]'
  built controllers ci | yq -N 'select(.kind == "CiliumNetworkPolicy" and .metadata.name == "alloy-egress-to-ingest") | .spec.egress[0].toFQDNs[0].matchName'
  built controllers ci | yq -N 'select(.kind == "HelmRelease") | .spec.values.alloy.extraEnv[] | select(.name == "ALLOY_INGEST_HOST") | .value'
}

@test "the placeholder domain gives external-dns's filter and the ingest name" {
  run names
  [ "$status" -eq 0 ]
  [ "$(sed -n 1p <<<"$output")" = observability.infra.example.com ]
  [ "$(grep -c '^observability.infra.example.com$' <<<"$output")" -eq 4 ]
}

@test "changing DNS_DOMAIN changes external-dns's filter, the ingest policy and both Alloy releases together" {
  yq -i '.data.DNS_DOMAIN = "dns.example.net"' "$fx/kubernetes/clusters/settings/dns-vars.yaml"
  run names
  [ "$status" -eq 0 ]
  [[ "$output" != *infra.example.com* ]]
  [ "$(grep -c '^observability.dns.example.net$' <<<"$output")" -eq 4 ]
}

@test "the region and the email reach external-dns and the issuer, and neither names a zone" {
  yq -i '.data.AWS_REGION = "eu-west-1" | .data.ACME_EMAIL = "ops@example.net"' "$fx/kubernetes/clusters/settings/dns-vars.yaml"
  run bash -c "$(declare -f built); fx=$fx; built controllers observability | yq -N 'select(.kind == \"HelmRelease\" and .metadata.name == \"external-dns\") | .spec.values | (.extraArgs | join(\",\")) + \" \" + (.env[] | select(.name == \"AWS_REGION\") | .value)'"
  [ "$output" = "--aws-zone-type=public eu-west-1" ]
  run bash -c "$(declare -f built); fx=$fx; built configs observability | yq -N 'select(.kind == \"ClusterIssuer\") | .spec.acme.email + \" \" + (.spec.acme.solvers[0].dns01.route53 | has(\"hostedZoneID\") | tostring) + \" \" + .spec.acme.solvers[0].dns01.route53.region'"
  [ "$output" = "ops@example.net false eu-west-1" ]
}

@test "a cluster with an app on another domain may write that name too, through the one solver" {
  run bash -c "$(declare -f built); fx=$fx; built controllers example-forgejo | yq -N 'select(.kind == \"HelmRelease\" and .metadata.name == \"external-dns\") | .spec.values.domainFilters | join(\",\")'"
  [ "$output" = "example-forgejo.infra.example.com,git.example.com" ]
  run bash -c "$(declare -f built); fx=$fx; built configs example-forgejo | yq -N 'select(.kind == \"ClusterIssuer\" and .metadata.name == \"letsencrypt-dns01\") | .spec.acme.solvers | length'"
  [ "$output" = 1 ]
}

@test "both layers substitute from dns-vars" {
  run yq -N '.spec.postBuild.substituteFrom[].name' "$fx/kubernetes/clusters/base/infrastructure.yaml"
  [ "$(grep -c '^dns-vars$' <<<"$output")" -eq 2 ]
}
