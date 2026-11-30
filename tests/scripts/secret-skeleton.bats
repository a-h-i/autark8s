#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/secret-skeleton. Each test runs a copy of the script in a
# small tree with the repo's .sops.yaml, whose example keys can encrypt.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$BATS_TEST_TMPDIR/fx
  mkdir -p "$fx/scripts"
  cp "$repo/scripts/secret-skeleton" "$repo/scripts/lib.sh" "$fx/scripts/"
  cp "$repo/.sops.yaml" "$fx/"
}

@test "writes a Kubernetes Secret with empty values, readable metadata and SOPS's integrity check" {
  run "$fx/scripts/secret-skeleton" --secret my-app/db kubernetes/apps/ci/my-app/db.sops.yaml user password
  [ "$status" -eq 0 ]
  [[ "$output" == *"sops edit kubernetes/apps/ci/my-app/db.sops.yaml"* ]]
  f=$fx/kubernetes/apps/ci/my-app/db.sops.yaml
  [ "$(yq '.kind + " " + .metadata.namespace + "/" + .metadata.name + " " + .type' "$f")" = "Secret my-app/db Opaque" ]
  [ "$(yq '.stringData | keys | join(",")' "$f")" = "user,password" ]
  [ "$(yq '.stringData.password' "$f")" = "" ]
  yq -e '.sops.mac' "$f"
}

@test "--type sets the Secret's type" {
  "$fx/scripts/secret-skeleton" --secret my-app/pull --type kubernetes.io/dockerconfigjson kubernetes/apps/ci/my-app/pull.sops.yaml .dockerconfigjson
  f=$fx/kubernetes/apps/ci/my-app/pull.sops.yaml
  [ "$(yq '.type' "$f")" = "kubernetes.io/dockerconfigjson" ]
  [ "$(yq '.stringData | keys | .[0]' "$f")" = ".dockerconfigjson" ]
}

@test "outside kubernetes/ the keys sit at the top level" {
  "$fx/scripts/secret-skeleton" tofu/clusters/ci/dns.sops.yaml access_key secret_key
  [ "$(yq 'keys | join(",")' "$fx/tofu/clusters/ci/dns.sops.yaml")" = "access_key,secret_key,sops" ]
}

@test "the sops-encrypted check fails on the file until its keys have values" {
  "$fx/scripts/secret-skeleton" --secret my-app/db kubernetes/apps/ci/my-app/db.sops.yaml password
  run "$repo/scripts/check" --root "$fx" --only sops-encrypted
  [ "$status" -eq 1 ]
  [[ "$output" == *"db.sops.yaml: stringData.password is not encrypted"* ]]
}

@test "refuses a file that exists, and leaves it as it is" {
  mkdir -p "$fx/tofu/clusters/ci"
  echo kept > "$fx/tofu/clusters/ci/dns.sops.yaml"
  run "$fx/scripts/secret-skeleton" tofu/clusters/ci/dns.sops.yaml access_key
  [ "$status" -eq 1 ]
  [[ "$output" == *"exists"* ]]
  [ "$(cat "$fx/tofu/clusters/ci/dns.sops.yaml")" = kept ]
}

@test "refuses a path under a base, where no cluster's key applies" {
  run "$fx/scripts/secret-skeleton" --secret my-app/db kubernetes/apps/base/my-app/db.sops.yaml password
  [ "$status" -eq 1 ]
  [[ "$output" == *"no cluster's key applies"* ]]
}

@test "refuses a path no rule in .sops.yaml matches, and writes nothing" {
  run "$fx/scripts/secret-skeleton" docs/x.sops.yaml password
  [ "$status" -eq 1 ]
  [[ "$output" == *"does a rule in .sops.yaml match"* ]]
  [ -z "$(find "$fx/docs" -type f)" ]
}

@test "under kubernetes/ it asks for --secret" {
  run "$fx/scripts/secret-skeleton" kubernetes/apps/ci/my-app/db.sops.yaml password
  [ "$status" -eq 1 ]
  [[ "$output" == *"--secret NAMESPACE/NAME"* ]]
}
