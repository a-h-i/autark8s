#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-kubernetes-ca, with a throwaway bundle and age key.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx/talos/t"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && export HOME=$BATS_TEST_TMPDIR && cd "$fx" || return
  talosctl gen secrets --talos-version v1.14 -o "$BATS_TEST_TMPDIR/bundle.yaml" >/dev/null
  age-keygen -o "$BATS_TEST_TMPDIR/age.key" 2>/dev/null
  export SOPS_AGE_KEY_FILE=$BATS_TEST_TMPDIR/age.key
}

@test "kubernetes-ca writes the bundle's Kubernetes CA certificate" {
  printf 'creation_rules:\n  - age: %s\n' "$(age-keygen -y "$BATS_TEST_TMPDIR/age.key")" >"$BATS_TEST_TMPDIR/sops.yaml"
  sops --config "$BATS_TEST_TMPDIR/sops.yaml" -e "$BATS_TEST_TMPDIR/bundle.yaml" >"$fx/talos/t/secrets.sops.yaml"
  run "$repo/autark8s-tools/bin/autark8s-kubernetes-ca" t
  [ "$status" -eq 0 ]
  [ "$(cat "$fx/talos/t/kubernetes-ca.crt")" = "$(yq '.certs.k8s.crt' "$BATS_TEST_TMPDIR/bundle.yaml" | base64 --decode)" ]
}

@test "kubernetes-ca fails for a cluster with no Talos secrets" {
  run "$repo/autark8s-tools/bin/autark8s-kubernetes-ca" nosuch
  [ "$status" -eq 1 ]
  [[ "$output" == *"talos/nosuch/secrets.sops.yaml"* ]]
}
