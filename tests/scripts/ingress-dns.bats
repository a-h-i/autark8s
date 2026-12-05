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

# use_provider <name>: the observability cluster's two layers list the provider Component <name>.
use_provider() {
  local layer
  for layer in controllers configs; do
    yq -i '.components |= map(sub("provider/[^/]+$", "provider/'"$1"'"))' "$fx/kubernetes/infrastructure/$layer/observability/kustomization.yaml"
  done
}

# external_dns <values path>: a path in the external-dns HelmRelease of the observability cluster, as JSON.
external_dns() {
  built controllers observability | yq -N -o=json -I=0 "select(.kind == \"HelmRelease\" and .metadata.name == \"external-dns\") | .spec.values | $1"
}

# solvers: the observability issuer's solvers, as JSON.
solvers() {
  built configs observability | yq -N -o=json -I=0 'select(.kind == "ClusterIssuer") | .spec.acme.solvers | sort_keys(..)'
}

@test "the Route 53 Components give external-dns the aws provider with its keys, and the issuer one route53 solver" {
  run external_dns '.provider.name'
  [ "$output" = '"aws"' ]
  run external_dns '.env[].valueFrom.secretKeyRef.name // ""'
  [[ "$output" == *external-dns-aws* ]]
  run solvers
  [ "$output" = '[{"dns01":{"route53":{"accessKeyIDSecretRef":{"key":"access_key_id","name":"cert-manager-route53"},"region":"us-east-1","secretAccessKeySecretRef":{"key":"secret_access_key","name":"cert-manager-route53"}}}}]' ]
}

@test "the Azure DNS Components give external-dns the azure provider with azure.json mounted, and the issuer one azureDNS solver with the settings, and no zone" {
  use_provider azure-dns
  run external_dns '.provider.name'
  [ "$output" = '"azure"' ]
  run external_dns '.extraVolumes[0].secret.secretName + " " + .extraVolumeMounts[0].mountPath + " " + (has("env") | tostring) + " " + (has("extraArgs") | tostring)'
  [ "$output" = '"external-dns-azure /etc/kubernetes false false"' ]
  run solvers
  [ "$output" = '[{"dns01":{"azureDNS":{"clientID":"00000000-0000-0000-0000-000000000003","clientSecretSecretRef":{"key":"client_secret","name":"cert-manager-azure-dns"},"resourceGroupName":"example-dns","subscriptionID":"00000000-0000-0000-0000-000000000002","tenantID":"00000000-0000-0000-0000-000000000001"}}}]' ]
}

@test "the Azure settings reach the solver, and the issuer lists both solvers when a cluster lists both Components" {
  use_provider azure-dns
  yq -i '.data.AZURE_DNS_RESOURCE_GROUP = "dns-rg"' "$fx/kubernetes/clusters/settings/azure-dns-vars.yaml"
  yq -i '.components += ["../base/letsencrypt-dns01/provider/route53"]' "$fx/kubernetes/infrastructure/configs/observability/kustomization.yaml"
  run built configs observability
  [ "$status" -eq 0 ]
  [ "$(yq -N 'select(.kind == "ClusterIssuer") | .spec.acme.solvers[0].dns01.azureDNS.resourceGroupName' <<<"$output")" = dns-rg ]
  [ "$(yq -N 'select(.kind == "ClusterIssuer") | .spec.acme.solvers | length' <<<"$output")" = 2 ]
}

@test "the infrastructure layers read the Azure settings only when they exist" {
  run yq -N '.spec.postBuild.substituteFrom[] | select(.name == "azure-dns-vars") | .optional' "$fx/kubernetes/clusters/base/infrastructure.yaml"
  [ "$(grep -c '^true$' <<<"$output")" -eq 2 ]
}
