#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-tools as an installed copy: its scripts find their lib and
# data from where they sit, from any project, and autark8s-check takes more checks.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  HOME=$(cd "$BATS_TEST_TMPDIR" && pwd -P)/home
  export HOME
  fx=$HOME/project
  mkdir -p "$fx/topology/hosts"
  cp "$repo/fixture-projects/forgejo/autark8s.yaml" "$fx/"
  cp "$repo/fixture-projects/forgejo/topology/hosts/xeon-w2145.yaml" "$repo/fixture-projects/forgejo/topology/hosts/ryzen-8700.yaml" "$fx/topology/hosts/"
  install=$BATS_TEST_TMPDIR/install
  cp -R "$repo/autark8s-tools" "$install"
  PATH=$install/bin:$PATH
  cd "$fx"
}

@test "the tree runs from outside the repo" {
  run autark8s-host-capacity
  [ "$status" -eq 0 ]
  [[ "$output" == *xeon-w2145* ]]
  [[ "$output" == *ryzen-8700* ]]
  run autark8s-check --only topology-schema
  [ "$status" -eq 0 ]
  [ "$output" = "PASS topology-schema" ]
}

@test "a script started through a symlink finds its lib" {
  run autark8s-host-capacity
  [ "$status" -eq 0 ]
  expected=$output
  mkdir "$BATS_TEST_TMPDIR/link"
  ln -s "$install/bin/autark8s-host-capacity" "$BATS_TEST_TMPDIR/link/hc"
  run "$BATS_TEST_TMPDIR/link/hc"
  [ "$status" -eq 0 ]
  [ "$output" = "$expected" ]
}

@test "a script started through a relative symlink finds its lib" {
  run autark8s-host-capacity
  expected=$output
  mkdir -p "$BATS_TEST_TMPDIR/link/deeper"
  ln -s ../../install/bin/autark8s-host-capacity "$BATS_TEST_TMPDIR/link/deeper/hc"
  run "$BATS_TEST_TMPDIR/link/deeper/hc"
  [ "$status" -eq 0 ]
  [ "$output" = "$expected" ]
}

@test "autark8s-check runs the checks of a --checks folder" {
  mkdir "$BATS_TEST_TMPDIR/extra"
  printf 'check_extra() {\n  echo "extra found a fault"\n  return 1\n}\n' >"$BATS_TEST_TMPDIR/extra/extra.sh"
  run autark8s-check --checks "$BATS_TEST_TMPDIR/extra" --only extra
  [ "$status" -eq 1 ]
  [[ "$output" == *"FAIL extra"* ]]
  [[ "$output" == *"extra found a fault"* ]]
}

@test "autark8s-check names both files when a check is in two folders" {
  mkdir "$BATS_TEST_TMPDIR/one" "$BATS_TEST_TMPDIR/two"
  printf 'check_extra() { :; }\n' >"$BATS_TEST_TMPDIR/one/extra.sh"
  printf 'check_extra() { :; }\n' >"$BATS_TEST_TMPDIR/two/extra.sh"
  run autark8s-check --checks "$BATS_TEST_TMPDIR/one" --checks "$BATS_TEST_TMPDIR/two" --only extra
  [ "$status" -eq 1 ]
  [[ "$output" == *"$BATS_TEST_TMPDIR/one/extra.sh"* ]]
  [[ "$output" == *"$BATS_TEST_TMPDIR/two/extra.sh"* ]]
}

@test "autark8s-check refuses a --checks check that has the name of a shipped one" {
  mkdir "$BATS_TEST_TMPDIR/one"
  printf 'check_conflict_markers() { :; }\n' >"$BATS_TEST_TMPDIR/one/conflict-markers.sh"
  run autark8s-check --checks "$BATS_TEST_TMPDIR/one" --only conflict-markers
  [ "$status" -eq 1 ]
  [[ "$output" == *"$install/lib/check.d/conflict-markers.sh"* ]]
  [[ "$output" == *"$BATS_TEST_TMPDIR/one/conflict-markers.sh"* ]]
}
