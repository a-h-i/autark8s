#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/deploy-key-init, in a fixture repo with its own admin key
# and a cluster key made by scripts/cluster-key-init.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  [[ $(findmnt -no FSTYPE --target /dev/shm 2>/dev/null) == tmpfs ]] || skip "/dev/shm is not tmpfs"
  shm_dir=$(mktemp -d /dev/shm/autark8s-test.XXXXXX)
  export XDG_RUNTIME_DIR=$shm_dir
  age-keygen -o "$BATS_TEST_TMPDIR/admin.key" 2>/dev/null
  export SOPS_AGE_KEY_FILE=$BATS_TEST_TMPDIR/admin.key
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx"
  cp -r "$repo/scripts" "$fx/"
  printf 'creation_rules:\n  - path_regex: talos/.*\\.sops\\.ya?ml$\n    age: %s\n' "$(age-keygen -y "$SOPS_AGE_KEY_FILE")" > "$fx/.sops.yaml"
  "$fx/scripts/cluster-key-init" t >/dev/null
}

teardown() {
  [[ -z ${shm_dir:-} ]] || rm -rf -- "$shm_dir"
}

@test "deploy-key-init stores flux_deploy_key and prints its public key" {
  run "$fx/scripts/deploy-key-init" t
  [ "$status" -eq 0 ]
  pub=$(grep '^ssh-ed25519 ' <<<"$output")
  [ -n "$pub" ]
  f=$fx/talos/t/bootstrap.sops.yaml
  yq -e '.flux_deploy_key' "$f" >/dev/null
  yq -e '.cluster_age_key' "$f" >/dev/null
  key=$BATS_TEST_TMPDIR/key
  (cd "$fx" && sops -d --extract '["flux_deploy_key"]' "$f") > "$key"
  chmod 0600 "$key"
  [ "$(ssh-keygen -y -f "$key" | cut -d' ' -f1,2)" = "$(cut -d' ' -f1,2 <<<"$pub")" ]
  [ -z "$(ls -A "$shm_dir/autark8s/t")" ]
}

@test "deploy-key-init keeps the public key in plain text, under the file's MAC" {
  run "$fx/scripts/deploy-key-init" t
  [ "$status" -eq 0 ]
  pub=$(grep '^ssh-ed25519 ' <<<"$output")
  f=$fx/talos/t/bootstrap.sops.yaml
  [ "$(yq '.flux_deploy_key_pub_unencrypted' "$f")" = "$pub" ]
  (cd "$fx" && sops -d "$f" >/dev/null)
  (cd "$fx" && scripts/check --only sops-encrypted)
  yq -i '.flux_deploy_key_pub_unencrypted = "ssh-ed25519 AAAAtampered"' "$f"
  run bash -c "cd '$fx' && sops -d '$f'"
  [ "$status" -ne 0 ]
  [[ "$output" == *"MAC mismatch"* ]]
}

@test "deploy-key-init refuses when the cluster already has a deploy key" {
  "$fx/scripts/deploy-key-init" t >/dev/null
  before=$(yq '.flux_deploy_key' "$fx/talos/t/bootstrap.sops.yaml")
  run "$fx/scripts/deploy-key-init" t
  [ "$status" -ne 0 ]
  [[ "$output" == *"already"* ]]
  [ "$(yq '.flux_deploy_key' "$fx/talos/t/bootstrap.sops.yaml")" = "$before" ]
}

@test "deploy-key-init refuses a cluster that has no cluster key yet" {
  run "$fx/scripts/deploy-key-init" nope
  [ "$status" -ne 0 ]
  [[ "$output" == *"scripts/cluster-key-init nope"* ]]
}
