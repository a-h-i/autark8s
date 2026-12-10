#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-host-luks-init, in a fixture repo with hosts a and b and an
# admin age key made for the test, so that what it writes can be decrypted.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$(cd "$BATS_TEST_TMPDIR" && pwd -P)/repo
  mkdir -p "$fx/topology/hosts"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && export HOME=$BATS_TEST_TMPDIR && cd "$fx" || return
  printf 'name: a\n' >"$fx/topology/hosts/a.yaml"
  printf 'name: b\n' >"$fx/topology/hosts/b.yaml"
  age-keygen -o "$BATS_TEST_TMPDIR/admin.key" 2>/dev/null
  export SOPS_AGE_KEY_FILE=$BATS_TEST_TMPDIR/admin.key
  printf 'creation_rules:\n  - path_regex: ansible/.*\\.sops\\.ya?ml$\n    age: %s\n' \
    "$(age-keygen -y "$BATS_TEST_TMPDIR/admin.key")" >"$fx/.sops.yaml"
}

# passphrase <host>: the host's decrypted passphrase.
passphrase() {
  sops decrypt --extract '["luks_passphrase"]' "$fx/ansible/inventory/host_vars/$1.sops.yaml"
}

@test "gives every host a passphrase of its own: 128 hex characters, encrypted" {
  run "$repo/autark8s-tools/bin/autark8s-host-luks-init"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  a=$(passphrase a)
  [[ "$a" =~ ^[0-9a-f]{128}$ ]]
  [ "$a" != "$(passphrase b)" ]
  [[ "$(yq '.luks_passphrase' "$fx/ansible/inventory/host_vars/a.sops.yaml")" == "ENC["* ]]
}

@test "a second run keeps every passphrase, and a new host gets its own" {
  "$repo/autark8s-tools/bin/autark8s-host-luks-init"
  a=$(passphrase a)
  printf 'name: c\n' >"$fx/topology/hosts/c.yaml"
  run "$repo/autark8s-tools/bin/autark8s-host-luks-init"
  [ "$status" -eq 0 ]
  [[ "$output" == *"kept     ansible/inventory/host_vars/a.sops.yaml"* ]]
  [[ "$output" == *"created  ansible/inventory/host_vars/c.sops.yaml"* ]]
  [ "$(passphrase a)" = "$a" ]
}

@test "a host whose file holds other values gets a passphrase added, and keeps them" {
  mkdir -p "$fx/ansible/inventory/host_vars"
  printf 'other: kept\n' >"$fx/ansible/inventory/host_vars/a.sops.yaml"
  (cd "$fx" && sops encrypt --in-place ansible/inventory/host_vars/a.sops.yaml)
  run "$repo/autark8s-tools/bin/autark8s-host-luks-init"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [[ "$output" == *"added    ansible/inventory/host_vars/a.sops.yaml"* ]]
  [[ "$(passphrase a)" =~ ^[0-9a-f]{128}$ ]]
  [ "$(sops decrypt --extract '["other"]' "$fx/ansible/inventory/host_vars/a.sops.yaml")" = kept ]
}

@test "without openssl it stops with a message, before writing anything" {
  # A PATH with every tool the script uses except openssl.
  mkdir -p "$BATS_TEST_TMPDIR/bin"
  for tool in bash env yq sops dirname mktemp mkdir mv rm cat; do
    ln -s "$(command -v "$tool")" "$BATS_TEST_TMPDIR/bin/$tool"
  done
  PATH=$BATS_TEST_TMPDIR/bin run "$repo/autark8s-tools/bin/autark8s-host-luks-init"
  [ "$status" -eq 1 ]
  [[ "$output" == *"host-luks-init needs openssl"* ]]
  [ ! -e "$fx/ansible/inventory/host_vars" ]
}

@test "fails, and leaves no file behind, where no rule in .sops.yaml matches" {
  printf 'creation_rules:\n  - path_regex: nowhere/.*\n    age: %s\n' "$(age-keygen -y "$BATS_TEST_TMPDIR/admin.key")" >"$fx/.sops.yaml"
  run "$repo/autark8s-tools/bin/autark8s-host-luks-init"
  [ "$status" -eq 1 ]
  [[ "$output" == *"cannot encrypt ansible/inventory/host_vars/a.sops.yaml"* ]]
  [ -z "$(ls "$fx/ansible/inventory/host_vars")" ]
}

@test "what it writes passes the sops-encrypted check" {
  "$repo/autark8s-tools/bin/autark8s-host-luks-init"
  run "$repo/autark8s-tools/bin/autark8s-check" --root "$fx" --only sops-encrypted
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}
