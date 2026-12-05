#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-cluster-key-init, in a fixture repo with the scripts and
# .sops.yaml, so it never touches the real talos/ folder.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  [[ $(findmnt -no FSTYPE --target /dev/shm 2>/dev/null) == tmpfs ]] || skip "/dev/shm is not tmpfs"
  shm_dir=$(mktemp -d /dev/shm/autark8s-test.XXXXXX)
  export XDG_RUNTIME_DIR=$shm_dir
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && export HOME=$BATS_TEST_TMPDIR && cd "$fx"
  cp "$repo/.sops.yaml" "$fx/.sops.yaml"
  admins=$(yq '.["x-admins"] | length' "$repo/.sops.yaml")
}

teardown() {
  [[ -z ${shm_dir:-} ]] || rm -rf -- "$shm_dir"
}

@test "cluster-key-init encrypts a new key to admins and leaves nothing on tmpfs" {
  run "$repo/autark8s-tools/bin/autark8s-cluster-key-init" t
  [ "$status" -eq 0 ]
  [[ "$output" == *age1* ]]
  f=$fx/talos/t/bootstrap.sops.yaml
  yq -e '.sops.mac' "$f" >/dev/null
  [ "$(yq '.sops.age | length' "$f")" -eq "$admins" ]
  [ "$(yq '.cluster_age_recipient' "$f")" != "" ]
  [ -z "$(ls -A "$shm_dir/autark8s/t")" ]
}

@test "cluster-key-init refuses when the cluster already has a key" {
  mkdir -p "$fx/talos/t"
  printf 'keep: me\n' >"$fx/talos/t/bootstrap.sops.yaml"
  run "$repo/autark8s-tools/bin/autark8s-cluster-key-init" t
  [ "$status" -ne 0 ]
  [[ "$output" == *"exists"* ]]
  [ "$(cat "$fx/talos/t/bootstrap.sops.yaml")" = "keep: me" ]
}
