#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-render-cluster-vars: the cluster-vars ConfigMap that every
# Flux layer substitutes from is generated from topology, and kept in sync.

# shellcheck disable=SC2030,SC2031 # shellcheck reads each @test body as a subshell of setup

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
}

# settings_fixture: the fixture project's DNS settings in $fx.
settings_fixture() {
  mkdir -p "$fx/kubernetes/settings"
  cp "$repo/fixture-projects/forgejo/kubernetes/settings/dns-vars.yaml" "$fx/kubernetes/settings/"
}

# obs_fixture: a project in $fx with the fixture's topology and DNS settings.
obs_fixture() {
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx/kubernetes"
  cp -R "$repo/fixture-projects/forgejo/topology" "$fx/"
  touch "$fx/autark8s.yaml" && settings_fixture && export HOME=$BATS_TEST_TMPDIR && cd "$fx" || return
  o=$fx/kubernetes/settings/observability-vars.yaml
}

@test "rendering a cluster writes the ingest under DNS_DOMAIN to the common settings" {
  obs_fixture
  run "$repo/autark8s-tools/bin/autark8s-render-cluster-vars" ci
  [ "$status" -eq 0 ]
  [ "$(yq '.metadata.namespace + "/" + .metadata.name' "$o")" = flux-system/observability-vars ]
  [ "$(yq '.data.OBSERVABILITY_REMOTE_URL' "$o")" = https://observability.infra.example.com ]
  [ "$(yq '.data.OBSERVABILITY_REMOTE_HOST' "$o")" = observability.infra.example.com ]
  [ "$(yq '.data | keys | join(",")' "$fx/kubernetes/ci/cluster-vars.yaml")" = CLUSTER_NAME,NODE_CIDR ]
}

@test "observability.base_remote_url with a path gives the URL as written and its host alone" {
  obs_fixture
  echo 'observability: { base_remote_url: "https://ingest.example.com/acme" }' >"$fx/autark8s.yaml"
  "$repo/autark8s-tools/bin/autark8s-render-cluster-vars" ci >/dev/null
  [ "$(yq '.data.OBSERVABILITY_REMOTE_URL' "$o")" = https://ingest.example.com/acme ]
  [ "$(yq '.data.OBSERVABILITY_REMOTE_HOST' "$o")" = ingest.example.com ]
}

@test "--check fails naming observability-vars.yaml after DNS_DOMAIN changes" {
  obs_fixture
  "$repo/autark8s-tools/bin/autark8s-render-cluster-vars" ci >/dev/null
  yq -i '.data.DNS_DOMAIN = "dns.example.net"' "$fx/kubernetes/settings/dns-vars.yaml"
  run "$repo/autark8s-tools/bin/autark8s-render-cluster-vars" ci --check
  [ "$status" -eq 1 ]
  [ "$output" = "kubernetes/settings/observability-vars.yaml is out of date with autark8s.yaml and dns-vars.yaml; run autark8s-render-cluster-vars ci" ]
}

@test "a cluster with neither observability.base_remote_url nor DNS_DOMAIN fails naming both" {
  obs_fixture
  rm "$fx/kubernetes/settings/dns-vars.yaml"
  run "$repo/autark8s-tools/bin/autark8s-render-cluster-vars" ci
  [ "$status" -ne 0 ]
  [[ "$output" == *observability.base_remote_url* && "$output" == *DNS_DOMAIN* ]]
  [ ! -f "$o" ]
}

@test "--check fails after a topology change without re-rendering" {
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx/kubernetes/ci"
  cp -R "$repo/fixture-projects/forgejo/topology" "$fx/"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && settings_fixture && export HOME=$BATS_TEST_TMPDIR && cd "$fx"
  cp "$repo/fixture-projects/forgejo/kubernetes/ci/cluster-vars.yaml" "$fx/kubernetes/ci/"
  yq -i '.id = 99' "$fx/topology/clusters/ci.yaml"
  run "$repo/autark8s-tools/bin/autark8s-render-cluster-vars" ci --check
  [ "$status" -eq 1 ]
  [[ "$output" == *"kubernetes/ci/cluster-vars.yaml"* ]]
}

@test "a cluster renders only the name and node CIDR keys" {
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx/kubernetes"
  cp -R "$repo/fixture-projects/forgejo/topology" "$fx/"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && settings_fixture && export HOME=$BATS_TEST_TMPDIR && cd "$fx"
  yq '.name = "bare"' "$repo/fixture-projects/forgejo/topology/clusters/ci.yaml" >"$fx/topology/clusters/bare.yaml"
  run "$repo/autark8s-tools/bin/autark8s-render-cluster-vars" bare
  [ "$status" -eq 0 ]
  f=$fx/kubernetes/bare/cluster-vars.yaml
  [ "$(yq '.data | keys | join(",")' "$f")" = CLUSTER_NAME,NODE_CIDR ]
  [ "$(yq '.data.CLUSTER_NAME' "$f")" = bare ]
}

# A fixture repo with the cluster "bare" on a vSwitch that gives it two blocks.
blocks_fixture() {
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx/kubernetes"
  cp -R "$repo/fixture-projects/forgejo/topology" "$fx/"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && settings_fixture && export HOME=$BATS_TEST_TMPDIR && cd "$fx" || return
  yq '.name = "bare"' "$repo/fixture-projects/forgejo/topology/clusters/ci.yaml" >"$fx/topology/clusters/bare.yaml"
  cat >"$fx/topology/vswitches/sw.yaml" <<'YAML'
name: sw
vlan: 4005
subnets:
  - { ip: "198.51.100.0", mask: 29, gateway: "198.51.100.1" }
clusters:
  bare: { addresses: [{ ip: "198.51.100.2", prefix: 32 }, { ip: "198.51.100.4", prefix: 31 }] }
YAML
  f=$fx/kubernetes/bare/lb-pools.yaml
}

@test "each address block becomes one ResourceSetInputProvider, in file order, copied as it is" {
  blocks_fixture
  run "$repo/autark8s-tools/bin/autark8s-render-cluster-vars" bare
  [ "$status" -eq 0 ]
  [ "$(yq -N '.kind' "$f" | sort -u)" = ResourceSetInputProvider ]
  [ "$(yq -N '.metadata.name' "$f" | paste -sd, -)" = lb-pool-198-51-100-2-32,lb-pool-198-51-100-4-31 ]
  [ "$(yq -N '.metadata.namespace + "/" + .metadata.labels["autark8s.org/resourceset"]' "$f" | sort -u)" = flux-system/lb-pools ]
  [ "$(yq -N '.spec.type' "$f" | sort -u)" = Static ]
  [ "$(yq -N '.spec.defaultValues.ip + "/" + .spec.defaultValues.prefix' "$f" | paste -sd, -)" = 198.51.100.2/32,198.51.100.4/31 ]
}

@test "a cluster on no vSwitch gets a lb-pools.yaml with only the header" {
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx/kubernetes"
  cp -R "$repo/fixture-projects/forgejo/topology" "$fx/"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && settings_fixture && export HOME=$BATS_TEST_TMPDIR && cd "$fx"
  run "$repo/autark8s-tools/bin/autark8s-render-cluster-vars" ci
  [ "$status" -eq 0 ]
  f=$fx/kubernetes/ci/lb-pools.yaml
  [ -f "$f" ]
  [ "$(grep -c . "$f")" -eq 1 ]
  [[ "$(cat "$f")" == "# Generated by autark8s-render-cluster-vars"* ]]
}

@test "--check fails after a block changes without re-rendering, naming lb-pools.yaml" {
  blocks_fixture
  "$repo/autark8s-tools/bin/autark8s-render-cluster-vars" bare >/dev/null
  run "$repo/autark8s-tools/bin/autark8s-render-cluster-vars" bare --check
  [ "$status" -eq 0 ]
  yq -i '.clusters.bare.addresses[0].ip = "198.51.100.3"' "$fx/topology/vswitches/sw.yaml"
  run "$repo/autark8s-tools/bin/autark8s-render-cluster-vars" bare --check
  [ "$status" -eq 1 ]
  [[ "$output" == *"kubernetes/bare/lb-pools.yaml is out of date"* ]]
  [[ "$output" != *"cluster-vars.yaml"* ]]
}
