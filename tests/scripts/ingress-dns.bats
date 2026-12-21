#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the DNS and certificate settings (kubernetes/settings/dns-vars.yaml of a project)
# and what the observability cluster builds from them. They run on a copy of the reference project and on the repo's platform files.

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
  platform=$repo/kubernetes
  mkdir "$project"
  cp -R "$repo/fixture-projects/forgejo/autark8s.yaml" "$repo/fixture-projects/forgejo/kubernetes" "$repo/fixture-projects/forgejo/trust" "$project/"
  export AUTARK8S_PLATFORM=$platform REPO_ROOT=$project HOME=$BATS_TEST_TMPDIR
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX
  cd "$project"
}

# built <layer> <cluster>: the cluster's layer folder, composed with the platform, built with Flux's substitution from cluster-vars and the settings.
built() {
  local vars w rc=0
  w=$(mktemp -d "$BATS_TEST_TMPDIR/tree.XXXXXX")
  compose_cluster "$2" "$w" || return 1
  mapfile -t vars < <(yq -N '.data | to_entries | .[] | .key + "=" + .value' "$project/kubernetes/$2/cluster-vars.yaml" "$project"/kubernetes/settings/*-vars.yaml)
  kustomize build "$w/kubernetes/$2/$1" | env -i "${vars[@]}" "$(command -v flux)" envsubst --strict || rc=$?
  rm -rf -- "$w"
  return "$rc"
}

# q <layer> <cluster> <yq expression>: the expression on the layer's build.
q() {
  built "$1" "$2" | yq -N "$3"
}

# names: external-dns's domain filter, the ingest host ci's egress policy allows, and the ingest URL both of ci's Alloy releases write to.
names() {
  built controllers observability | yq -N 'select(.kind == "HelmRelease" and .metadata.name == "external-dns") | .spec.values.domainFilters[]'
  built controllers ci | yq -N 'select(.kind == "CiliumNetworkPolicy" and .metadata.name == "alloy-egress-to-ingest") | .spec.egress[0].toFQDNs[0].matchName'
  built controllers ci | yq -N 'select(.kind == "HelmRelease") | .spec.values.alloy.extraEnv[] | select(.name == "ALLOY_INGEST_URL") | .value'
}

# render_ci: re-renders ci's variables and the common settings, from the fixture's topology.
render_ci() {
  cp -R "$repo/fixture-projects/forgejo/topology" "$project/"
  autark8s --project "$project" cluster sync ci --files-only >/dev/null
}

@test "the placeholder domain gives external-dns's filter and the ingest name" {
  run names
  [ "$status" -eq 0 ]
  [ "$output" = "$(printf '%s\n' observability.infra.example.com observability.infra.example.com https://observability.infra.example.com https://observability.infra.example.com)" ]
}

@test "changing dns.infra.zone and rendering changes external-dns's filter, the ingest policy and both Alloy releases together" {
  yq -i '.dns.infra.zone = "dns.example.net"' "$project/autark8s.yaml"
  cp -R "$repo/fixture-projects/forgejo/topology" "$project/"
  for f in "$project"/topology/clusters/*.yaml; do
    sed -i.bak 's/infra\.example\.com/dns.example.net/' "$f" && rm "$f.bak"
  done
  for c in ci observability; do autark8s --project "$project" cluster sync "$c" --files-only >/dev/null; done
  run names
  [ "$status" -eq 0 ]
  [ "$output" = "$(printf '%s\n' observability.dns.example.net observability.dns.example.net https://observability.dns.example.net https://observability.dns.example.net)" ]
}

@test "observability.base_remote_url with a path reaches every sender's address before its own path, and the egress policy as its host" {
  yq -i '.observability.base_remote_url = "https://ingest.example.com/acme"' "$project/autark8s.yaml"
  render_ci
  run names
  [ "$(sed -n 2,4p <<<"$output")" = "$(printf '%s\n' ingest.example.com https://ingest.example.com/acme https://ingest.example.com/acme)" ]
  run q controllers ci 'select(.kind == "ConfigMap" and .metadata.name == "alloy-node") | .data["write.alloy"]'
  [[ "$output" == *'sys.env("ALLOY_INGEST_URL") + "/mimir/api/v1/push"'* ]]
  [[ "$output" == *'sys.env("ALLOY_INGEST_URL") + "/loki/api/v1/push"'* ]]
  [[ "$output" == *'sys.env("ALLOY_INGEST_URL") + "/tempo"'* ]]
}

@test "the region and the email reach external-dns and the issuer, and neither names a zone" {
  yq -i '.data.AWS_REGION = "eu-west-1"' "$project/kubernetes/settings/dns-vars.yaml"
  yq -i '.data.ACME_EMAIL = "ops@example.net"' "$project/kubernetes/observability/cluster-vars.yaml"
  run q controllers observability 'select(.kind == "HelmRelease" and .metadata.name == "external-dns") | .spec.values | (.extraArgs | join(",")) + " " + (.env[] | select(.name == "AWS_REGION") | .value)'
  [ "$output" = "--aws-zone-type=public eu-west-1" ]
  run q configs observability 'select(.kind == "ClusterIssuer") | .spec.acme.email + " " + (.spec.acme.solvers[0].dns01.route53 | has("hostedZoneID") | tostring) + " " + .spec.acme.solvers[0].dns01.route53.region'
  [ "$output" = "ops@example.net false eu-west-1" ]
}

@test "a cluster with an app on another domain may write that name too, through the one solver" {
  run q controllers production 'select(.kind == "HelmRelease" and .metadata.name == "external-dns") | .spec.values.domainFilters | join(",")'
  [ "$output" = "production.infra.example.com,git.example.com" ]
  run q configs production 'select(.kind == "ClusterIssuer" and .metadata.name == "letsencrypt-dns01") | .spec.acme.solvers | length'
  [ "$output" = 1 ]
}

@test "both layers substitute from observability-vars, which every cluster must have" {
  for f in infrastructure apps; do
    run yq -N '.spec.postBuild.substituteFrom[] | select(.name == "observability-vars" and (.optional // false) == false) | .name' "$platform/cluster/$f.yaml"
    [ "$(grep -c . <<<"$output")" -eq "$(yq -N '.metadata.name' "$platform/cluster/$f.yaml" | grep -c .)" ]
  done
}

@test "the observability cluster's ingest listener and certificate name the ingest host" {
  yq -i '.observability.base_remote_url = "https://ingest.example.com/acme"' "$project/autark8s.yaml"
  render_ci
  run q apps observability 'select(.kind == "ListenerSet") | .spec.listeners[].hostname'
  [[ "$output" == *ingest.example.com* ]]
  run q apps observability 'select(.kind == "Certificate") | .spec.dnsNames[]'
  [[ "$output" == *ingest.example.com* ]]
}

@test "every layer takes dns-vars as optional, for v0.1's AWS_REGION" {
  for f in infrastructure apps; do
    run yq -N '.spec.postBuild.substituteFrom[] | select(.name == "dns-vars") | .optional' "$platform/cluster/$f.yaml"
    [ "$(grep -c '^true$' <<<"$output")" -eq "$(yq -N '.metadata.name' "$platform/cluster/$f.yaml" | grep -c .)" ]
  done
}

# use_provider <name>: the observability cluster's two layers list the provider Component <name>.
use_provider() {
  local layer
  for layer in controllers configs; do
    yq -i '.components |= map(sub("provider/[^/]+$", "provider/'"$1"'"))' "$project/kubernetes/observability/$layer/kustomization.yaml"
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
  yq -i '.data.AZURE_DNS_RESOURCE_GROUP = "dns-rg"' "$project/kubernetes/settings/azure-dns-vars.yaml"
  yq -i '.components += ["../../autark8s/configs/letsencrypt-dns01/provider/route53"]' "$project/kubernetes/observability/configs/kustomization.yaml"
  run built configs observability
  [ "$status" -eq 0 ]
  [ "$(yq -N 'select(.kind == "ClusterIssuer") | .spec.acme.solvers[0].dns01.azureDNS.resourceGroupName' <<<"$output")" = dns-rg ]
  [ "$(yq -N 'select(.kind == "ClusterIssuer") | .spec.acme.solvers | length' <<<"$output")" = 2 ]
}

@test "the infrastructure layers read the Azure settings only when they exist" {
  run yq -N '.spec.postBuild.substituteFrom[] | select(.name == "azure-dns-vars") | .optional' "$platform/cluster/infrastructure.yaml"
  [ "$(grep -c '^true$' <<<"$output")" -eq 2 ]
}
