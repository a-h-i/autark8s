#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-tofu-state-init, in a fixture repo with the root c and an
# admin age key made for the test, so that what it writes can be decrypted.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$(cd "$BATS_TEST_TMPDIR" && pwd -P)/repo
  mkdir -p "$fx/tofu/clusters/c"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && export HOME=$BATS_TEST_TMPDIR && cd "$fx" || return
  age-keygen -o "$BATS_TEST_TMPDIR/admin.key" 2>/dev/null
  export SOPS_AGE_KEY_FILE=$BATS_TEST_TMPDIR/admin.key
  printf 'creation_rules:\n  - path_regex: tofu/.*\\.sops\\.ya?ml$\n    age: %s\n' \
    "$(age-keygen -y "$BATS_TEST_TMPDIR/admin.key")" >"$fx/.sops.yaml"
  state=$fx/tofu/clusters/c/state.sops.yaml
}

@test "writes a random passphrase of 32 characters, encrypted" {
  run "$repo/autark8s-tools/bin/autark8s-tofu-state-init" c
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [[ "$output" == *"created  tofu/clusters/c/state.sops.yaml"* ]]
  [[ "$(sops decrypt --extract '["passphrase"]' "$state")" =~ ^[A-Za-z0-9+/]{32}$ ]]
  [[ "$(yq '.passphrase' "$state")" == "ENC["* ]]
  [ "$(yq 'del(.sops) | keys | join(",")' "$state")" = passphrase ]
}

@test "refuses to replace the file, and leaves it unchanged" {
  "$repo/autark8s-tools/bin/autark8s-tofu-state-init" c
  before=$(cat "$state")
  run "$repo/autark8s-tools/bin/autark8s-tofu-state-init" c
  [ "$status" -eq 1 ]
  [[ "$output" == *"refusing to replace"* ]]
  [[ "$output" == *"lost passphrase loses the state"* ]]
  [ "$(cat "$state")" = "$before" ]
}

@test "without openssl it stops with a message, before writing anything" {
  # A PATH with every tool the script uses except openssl.
  mkdir -p "$BATS_TEST_TMPDIR/bin"
  for tool in bash env yq sops dirname mktemp mkdir mv rm cat; do
    ln -s "$(command -v "$tool")" "$BATS_TEST_TMPDIR/bin/$tool"
  done
  PATH=$BATS_TEST_TMPDIR/bin run "$repo/autark8s-tools/bin/autark8s-tofu-state-init" c
  [ "$status" -eq 1 ]
  [[ "$output" == *"tofu-state-init needs openssl"* ]]
  [ -z "$(ls "$fx/tofu/clusters/c")" ]
}

@test "fails naming the root when it does not exist" {
  run "$repo/autark8s-tools/bin/autark8s-tofu-state-init" nowhere
  [ "$status" -eq 1 ]
  [[ "$output" == *"tofu/clusters/nowhere does not exist"* ]]
  [ ! -e "$fx/tofu/clusters/nowhere" ]
}

@test "takes exactly one argument" {
  run "$repo/autark8s-tools/bin/autark8s-tofu-state-init"
  [ "$status" -eq 1 ]
  [[ "$output" == *"usage: autark8s-tofu-state-init <cluster>"* ]]
  run "$repo/autark8s-tools/bin/autark8s-tofu-state-init" c d
  [ "$status" -eq 1 ]
  [[ "$output" == *"usage: autark8s-tofu-state-init <cluster>"* ]]
}

@test "fails, and leaves no file behind, where no rule in .sops.yaml matches" {
  printf 'creation_rules:\n  - path_regex: nowhere/.*\n    age: %s\n' "$(age-keygen -y "$BATS_TEST_TMPDIR/admin.key")" >"$fx/.sops.yaml"
  run "$repo/autark8s-tools/bin/autark8s-tofu-state-init" c
  [ "$status" -eq 1 ]
  [[ "$output" == *"cannot encrypt tofu/clusters/c/state.sops.yaml"* ]]
  [ -z "$(ls "$fx/tofu/clusters/c")" ]
}

@test "what it writes passes the sops-encrypted check" {
  "$repo/autark8s-tools/bin/autark8s-tofu-state-init" c
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only sops-encrypted
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}
