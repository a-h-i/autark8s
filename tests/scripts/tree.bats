#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-tools as an installed copy: its scripts find their lib and
# data from where they sit, from any project.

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
  run autark8s-robot
  [[ "${lines[0]}" == "usage: autark8s-robot"* ]]
}

@test "a script started through a symlink finds its lib" {
  run autark8s-robot
  expected=$output
  mkdir "$BATS_TEST_TMPDIR/link"
  ln -s "$install/bin/autark8s-robot" "$BATS_TEST_TMPDIR/link/robot"
  run "$BATS_TEST_TMPDIR/link/robot"
  [ "$output" = "$expected" ]
}

@test "a script started through a relative symlink finds its lib" {
  run autark8s-robot
  expected=$output
  mkdir -p "$BATS_TEST_TMPDIR/link/deeper"
  ln -s ../../install/bin/autark8s-robot "$BATS_TEST_TMPDIR/link/deeper/robot"
  run "$BATS_TEST_TMPDIR/link/deeper/robot"
  [ "$output" = "$expected" ]
}
