#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the trust_roots role, run by Ansible on this machine against a temporary anchors folder, with an
# update-ca-trust on PATH that records each call in $BATS_TEST_TMPDIR/rebuilds.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  anchors=$BATS_TEST_TMPDIR/anchors
  file=$anchors/autark8s-trust-roots.pem
  mkdir -p "$anchors" "$BATS_TEST_TMPDIR/bin"
  ANSIBLE_PYTHON_INTERPRETER=$(command -v python3)
  export ANSIBLE_CONFIG=$BATS_TEST_TMPDIR/ansible.cfg ANSIBLE_LOCAL_TEMP=$BATS_TEST_TMPDIR/tmp ANSIBLE_PYTHON_INTERPRETER
  export ANSIBLE_COLLECTIONS_PATH=$repo/ansible:$repo/ansible/collections
  : >"$ANSIBLE_CONFIG"
  printf '#!/bin/sh\necho "$*" >>%s/rebuilds\n' "$BATS_TEST_TMPDIR" >"$BATS_TEST_TMPDIR/bin/update-ca-trust"
  chmod +x "$BATS_TEST_TMPDIR/bin/update-ca-trust"
  export PATH=$BATS_TEST_TMPDIR/bin:$PATH
  cat >"$BATS_TEST_TMPDIR/play.yml" <<'PLAY'
- name: Trusted roots
  hosts: localhost
  gather_facts: false
  roles:
    - autark8s.host.trust_roots
PLAY
  pem=$(cat "$repo/fixture-projects/forgejo/trust/fixture-root.pem")$'\n'
}

# play <trust_roots_pem> [ansible-playbook options]: runs the role with that text.
play() {
  local text=$1
  shift
  T=$text A=$anchors yq -n -o json '{"trust_roots_pem": strenv(T), "trust_roots_anchors_dir": strenv(A)}' >"$BATS_TEST_TMPDIR/vars.json"
  run ansible-playbook -i localhost, -c local "$BATS_TEST_TMPDIR/play.yml" -e "@$BATS_TEST_TMPDIR/vars.json" "$@"
}

# changed: the play's changed count.
changed() { sed -n 's/.*localhost *: ok=[0-9]* *changed=\([0-9]*\).*/\1/p' <<<"$output"; }

@test "the trust_roots role refuses a host without trust_roots_pem, before any change" {
  run ansible-playbook -i localhost, -c local "$BATS_TEST_TMPDIR/play.yml" -e "trust_roots_anchors_dir=$anchors"
  [ "$status" -ne 0 ]
  [[ "$output" == *"trust_roots_pem isn't set: the inventory provides it"* ]]
  [ ! -e "$BATS_TEST_TMPDIR/rebuilds" ]
}

@test "with roots, the role writes them byte for byte, rebuilds the store and notifies Alloy's restart; a second run changes nothing" {
  play "$pem"
  [ "$status" -eq 0 ] || {
    echo "$output"
    false
  }
  diff "$file" "$repo/fixture-projects/forgejo/trust/fixture-root.pem"
  [ "$(cat "$BATS_TEST_TMPDIR/rebuilds")" = extract ]
  [[ "$output" == *"RUNNING HANDLER [autark8s.host.trust_roots : Find whether Alloy is installed]"* ]]
  play "$pem"
  [ "$status" -eq 0 ]
  [ "$(changed)" = 0 ]
  [ "$(wc -l <"$BATS_TEST_TMPDIR/rebuilds")" -eq 1 ]
  [[ "$output" != *"RUNNING HANDLER"* ]]
}

@test "a dry run with roots changes nothing and does not fail" {
  play "$pem" --check
  [ "$status" -eq 0 ] || {
    echo "$output"
    false
  }
  [ ! -e "$file" ]
  [ ! -e "$BATS_TEST_TMPDIR/rebuilds" ]
}

@test "a root named, then dropped, leaves no file, and the store is rebuilt" {
  play "$pem"
  [ "$status" -eq 0 ]
  play ""
  [ "$status" -eq 0 ] || {
    echo "$output"
    false
  }
  [ ! -e "$file" ]
  [ "$(wc -l <"$BATS_TEST_TMPDIR/rebuilds")" -eq 2 ]
  [[ "$output" == *"RUNNING HANDLER [autark8s.host.trust_roots : Find whether Alloy is installed]"* ]]
}

@test "a host with no root set reports no change and rebuilds nothing" {
  play ""
  [ "$status" -eq 0 ] || {
    echo "$output"
    false
  }
  [ "$(changed)" = 0 ]
  [ ! -e "$BATS_TEST_TMPDIR/rebuilds" ]
  [[ "$output" != *"RUNNING HANDLER"* ]]
}
