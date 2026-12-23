#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the trust_roots role, run by Ansible on this machine against a temporary anchors folder and bundle, with
# an update-ca-trust on PATH that records each call in $BATS_TEST_TMPDIR/rebuilds and writes the bundle, or records
# it in $BATS_TEST_TMPDIR/fail and fails when that file exists.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  anchors=$BATS_TEST_TMPDIR/anchors
  bundle=$BATS_TEST_TMPDIR/bundle.pem
  file=$anchors/autark8s-trust-roots.pem
  mkdir -p "$anchors" "$BATS_TEST_TMPDIR/bin"
  touch "$bundle"
  ANSIBLE_PYTHON_INTERPRETER=$(command -v python3)
  export ANSIBLE_CONFIG=$BATS_TEST_TMPDIR/ansible.cfg ANSIBLE_LOCAL_TEMP=$BATS_TEST_TMPDIR/tmp ANSIBLE_PYTHON_INTERPRETER
  export ANSIBLE_COLLECTIONS_PATH=$repo/ansible:$repo/ansible/collections
  : >"$ANSIBLE_CONFIG"
  cat >"$BATS_TEST_TMPDIR/bin/update-ca-trust" <<STUB
#!/bin/sh
[ ! -e $BATS_TEST_TMPDIR/fail ] || { echo "\$*" >$BATS_TEST_TMPDIR/fail; exit 1; }
echo "\$*" >>$BATS_TEST_TMPDIR/rebuilds
touch $bundle
STUB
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
  T=$text A=$anchors B=$bundle yq -n -o json '{"trust_roots_pem": strenv(T), "trust_roots_anchors_dir": strenv(A), "trust_roots_bundle": strenv(B)}' \
    >"$BATS_TEST_TMPDIR/vars.json"
  run ansible-playbook -i localhost, -c local "$BATS_TEST_TMPDIR/play.yml" -e "@$BATS_TEST_TMPDIR/vars.json" "$@"
}

# changed: the play's changed count.
changed() { sed -n 's/.*localhost *: ok=[0-9]* *changed=\([0-9]*\).*/\1/p' <<<"$output"; }

# rebuilds: how many times the store was rebuilt.
rebuilds() { if [[ -e $BATS_TEST_TMPDIR/rebuilds ]]; then wc -l <"$BATS_TEST_TMPDIR/rebuilds"; else echo 0; fi; }

@test "the trust_roots role refuses a host without trust_roots_pem, before any change" {
  run ansible-playbook -i localhost, -c local "$BATS_TEST_TMPDIR/play.yml" -e "trust_roots_anchors_dir=$anchors"
  [ "$status" -ne 0 ]
  [[ "$output" == *"trust_roots_pem isn't set: the inventory provides it"* ]]
  [ "$(rebuilds)" -eq 0 ]
}

@test "with roots, the role writes them byte for byte and rebuilds the store; a second run changes nothing" {
  play "$pem"
  [ "$status" -eq 0 ] || {
    echo "$output"
    false
  }
  diff "$file" "$repo/fixture-projects/forgejo/trust/fixture-root.pem"
  [ "$(cat "$BATS_TEST_TMPDIR/rebuilds")" = extract ]
  play "$pem"
  [ "$status" -eq 0 ]
  [ "$(changed)" = 0 ]
  [ "$(rebuilds)" -eq 1 ]
}

@test "a run after one whose rebuild failed rebuilds the store" {
  touch "$BATS_TEST_TMPDIR/fail"
  play "$pem"
  [ "$status" -ne 0 ]
  [ "$(cat "$BATS_TEST_TMPDIR/fail")" = extract ]
  rm "$BATS_TEST_TMPDIR/fail"
  play "$pem"
  [ "$status" -eq 0 ] || {
    echo "$output"
    false
  }
  [ "$(rebuilds)" -eq 1 ]
  play "$pem"
  [ "$(changed)" = 0 ]
}

@test "a dry run with roots changes nothing and does not fail" {
  play "$pem" --check
  [ "$status" -eq 0 ] || {
    echo "$output"
    false
  }
  [ ! -e "$file" ]
  [ "$(rebuilds)" -eq 0 ]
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
  [ "$(rebuilds)" -eq 2 ]
}

@test "a host with no root set reports no change and rebuilds nothing" {
  play ""
  [ "$status" -eq 0 ] || {
    echo "$output"
    false
  }
  [ "$(changed)" = 0 ]
  [ "$(rebuilds)" -eq 0 ]
}

@test "a store with no bundle yet is rebuilt" {
  rm "$bundle"
  play ""
  [ "$status" -eq 0 ]
  [ "$(rebuilds)" -eq 1 ]
}

@test "a run that changes the roots rebuilds a store dated after them, as after a clock stepped back" {
  python3 -c 'import os, sys, time; os.utime(sys.argv[1], (time.time() + 3600,) * 2)' "$bundle"
  play "$pem"
  [ "$status" -eq 0 ] || {
    echo "$output"
    false
  }
  [ "$(rebuilds)" -eq 1 ]
  play "$pem"
  [ "$(changed)" = 0 ]
}
