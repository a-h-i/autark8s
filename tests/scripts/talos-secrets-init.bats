#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-talos-secrets-init, in a fixture repo with the scripts,
# .sops.yaml and topology.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  [[ $(findmnt -no FSTYPE --target /dev/shm 2>/dev/null) == tmpfs ]] || skip "/dev/shm is not tmpfs"
  shm_dir=$(mktemp -d /dev/shm/autark8s-test.XXXXXX)
  export XDG_RUNTIME_DIR=$shm_dir
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx"
  cp -R "$repo/fixture-projects/forgejo/topology" "$fx/"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && export HOME=$BATS_TEST_TMPDIR && cd "$fx" || return
  cp "$repo/fixture-projects/forgejo/.sops.yaml" "$fx/.sops.yaml"
}

teardown() {
  [[ -z ${shm_dir:-} ]] || rm -rf -- "$shm_dir"
}

@test "talos-secrets-init encrypts a bundle to admins and leaves nothing on tmpfs" {
  run "$repo/autark8s-tools/bin/autark8s-talos-secrets-init" ci
  [ "$status" -eq 0 ]
  f=$fx/talos/ci/secrets.sops.yaml
  yq -e '.sops.mac' "$f" >/dev/null
  [ "$(yq '.sops.age | length' "$f")" -eq "$(yq '.["x-admins"] | length' "$fx/.sops.yaml")" ]
  yq -e '.certs.os.crt' "$f" >/dev/null
  [ -z "$(ls -A "$shm_dir/autark8s/ci")" ]
}

@test "talos-secrets-init refuses when the cluster already has secrets" {
  mkdir -p "$fx/talos/ci"
  printf 'keep: me\n' >"$fx/talos/ci/secrets.sops.yaml"
  run "$repo/autark8s-tools/bin/autark8s-talos-secrets-init" ci
  [ "$status" -ne 0 ]
  [[ "$output" == *"exists"* ]]
  [ "$(cat "$fx/talos/ci/secrets.sops.yaml")" = "keep: me" ]
}

@test "talos-secrets-init writes the bundle's Kubernetes CA certificate" {
  # talosctl gen secrets prints a known bundle, so the CA is known.
  mkdir "$BATS_TEST_TMPDIR/bin"
  talosctl gen secrets --talos-version v1.14 -o "$BATS_TEST_TMPDIR/bundle.yaml" >/dev/null
  printf '#!/bin/sh\ncat "%s"\n' "$BATS_TEST_TMPDIR/bundle.yaml" >"$BATS_TEST_TMPDIR/bin/talosctl"
  chmod +x "$BATS_TEST_TMPDIR/bin/talosctl"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH run "$repo/autark8s-tools/bin/autark8s-talos-secrets-init" ci
  [ "$status" -eq 0 ]
  [ "$(cat "$fx/talos/ci/kubernetes-ca.crt")" = "$(yq '.certs.k8s.crt' "$BATS_TEST_TMPDIR/bundle.yaml" | base64 --decode)" ]
  grep -q 'BEGIN CERTIFICATE' "$fx/talos/ci/kubernetes-ca.crt"
}
