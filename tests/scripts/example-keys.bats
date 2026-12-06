#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/example-keys, and for the example keys in .sops.yaml and
# autark8s.yaml being the ones it derives.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  # A copy of the repo's SOPS rules, so that sops writes into the test's folder.
  fx=$BATS_TEST_TMPDIR/fx
  mkdir -p "$fx"
  cp "$repo/fixture-projects/forgejo/.sops.yaml" "$fx/"
  cd "$fx"
}

# secret <path>: a Secret with a placeholder value, to encrypt.
secret() {
  mkdir -p "$(dirname "$1")"
  printf 'apiVersion: v1\nkind: Secret\nmetadata:\n  name: x\nstringData:\n  password: placeholder\n' >"$1"
}

@test "the admins in .sops.yaml are the derived example admin, and nobody else" {
  run yq '.x-admins[]' "$repo/fixture-projects/forgejo/.sops.yaml"
  [ "$output" = "$("$repo/scripts/example-keys" admin-age)" ]
}

@test "every cluster key in .sops.yaml is the one derived for that cluster" {
  local name
  for name in $(yq '.x-cluster-keys | keys | .[]' "$repo/fixture-projects/forgejo/.sops.yaml"); do
    [ "$(N=$name yq '.x-cluster-keys[strenv(N)]' "$repo/fixture-projects/forgejo/.sops.yaml")" = "$("$repo/scripts/example-keys" cluster-age "$name")" ] \
      || {
        echo "the key of $name is not the derived one"; return 1
      }
  done
  [ -n "$name" ]
}

@test "the project's only admin SSH key is the derived example key" {
  [ "$(yq '.admins[].ssh_key' "$repo/fixture-projects/forgejo/autark8s.yaml")" = "$("$repo/scripts/example-keys" admin-ssh | cut -d' ' -f1,2)" ]
}

@test "the example SSH key is a key OpenSSH reads" {
  run ssh-keygen -lf /dev/stdin <<<"$(yq '.admins[].ssh_key' "$repo/fixture-projects/forgejo/autark8s.yaml")"
  [ "$status" -eq 0 ]
  [[ "$output" == *"ED25519"* ]]
}

@test "two clusters get different keys, and a key doesn't change between runs" {
  ci=$("$repo/scripts/example-keys" cluster-age ci)
  [ "$ci" != "$("$repo/scripts/example-keys" cluster-age observability)" ]
  [ "$ci" = "$("$repo/scripts/example-keys" cluster-age ci)" ]
  [ "$ci" != "$("$repo/scripts/example-keys" admin-age)" ]
}

@test "sops encrypts a cluster's secret to the example admin and that cluster's key, values only" {
  secret kubernetes/ci/apps/x/secret.sops.yaml
  run sops encrypt --in-place kubernetes/ci/apps/x/secret.sops.yaml
  [ "$status" -eq 0 ]
  run yq '[.sops.age[].recipient] | sort | join(" ")' kubernetes/ci/apps/x/secret.sops.yaml
  [ "$output" = "$(printf '%s\n' "$("$repo/scripts/example-keys" admin-age)" "$("$repo/scripts/example-keys" cluster-age ci)" | sort | tr '\n' ' ' | sed 's/ $//')" ]
  [ "$(yq '.metadata.name' kubernetes/ci/apps/x/secret.sops.yaml)" = x ]
  [[ "$(yq '.stringData.password' kubernetes/ci/apps/x/secret.sops.yaml)" == "ENC["* ]]
}

@test "sops encrypts a Talos secret to the admins only, the whole file" {
  mkdir -p talos/ci
  printf 'token: placeholder\n' >talos/ci/bootstrap.sops.yaml
  run sops encrypt --in-place talos/ci/bootstrap.sops.yaml
  [ "$status" -eq 0 ]
  [ "$(yq '.sops.age[].recipient' talos/ci/bootstrap.sops.yaml)" = "$("$repo/scripts/example-keys" admin-age)" ]
  [[ "$(yq '.token' talos/ci/bootstrap.sops.yaml)" == "ENC["* ]]
}

@test "sops encrypts an outside account's credentials to the admins only" {
  mkdir -p accounts
  printf 'username: placeholder\npassword: placeholder\n' >accounts/hetzner-robot.sops.yaml
  run sops encrypt --in-place accounts/hetzner-robot.sops.yaml
  [ "$status" -eq 0 ]
  [ "$(yq '.sops.age[].recipient' accounts/hetzner-robot.sops.yaml)" = "$("$repo/scripts/example-keys" admin-age)" ]
  [[ "$(yq '.password' accounts/hetzner-robot.sops.yaml)" == "ENC["* ]]
}

@test "in the hosts' group variables, a key ending in _unencrypted stays readable and the rest is encrypted" {
  mkdir -p ansible/inventory/group_vars
  printf 'alloy_ingest_url_unencrypted: https://ingest.example.com\nalloy_ingest_password: placeholder\n' >ansible/inventory/group_vars/hosts.sops.yaml
  run sops encrypt --in-place ansible/inventory/group_vars/hosts.sops.yaml
  [ "$status" -eq 0 ]
  [ "$(yq '.alloy_ingest_url_unencrypted' ansible/inventory/group_vars/hosts.sops.yaml)" = https://ingest.example.com ]
  [[ "$(yq '.alloy_ingest_password' ansible/inventory/group_vars/hosts.sops.yaml)" == "ENC["* ]]
}

@test "sops refuses to encrypt where no rule matches" {
  secret kubernetes/apps/x/secret.sops.yaml
  run sops encrypt --in-place kubernetes/apps/x/secret.sops.yaml
  [ "$status" -ne 0 ]
  [[ "$output" == *"no matching creation rules found"* ]]
}
