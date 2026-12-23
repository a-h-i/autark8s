#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/run-tests, which `mise run test` runs: in a small project of its own with a real mise, two
# file tasks and a stand-in for the test-bats task.

setup() {
  command -v mise >/dev/null || skip "mise is not installed"
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  unset MISE_TASK_SKIP MISE_TASK_CACHE
  cd -P "$BATS_TEST_TMPDIR" || return
  export MISE_TRUSTED_CONFIG_PATHS=$PWD MISE_OFFLINE=true MISE_AUTO_INSTALL=false MISE_NO_HOOKS=1
  mkdir -p scripts mise-tasks/tests/a
  cp "$repo/scripts/run-tests" "$repo/scripts/check-test-modes" scripts/
  cat >mise.toml <<'TOML'
[tasks.test-bats]
usage = 'arg "[file]" var=#true'
run = 'echo "bats ran ${usage_file:-everything}"'
TOML
  local name
  for name in first second; do
    printf '#!/bin/sh\necho %s ran\n' "$name" >"mise-tasks/tests/a/$name"
    chmod +x "mise-tasks/tests/a/$name"
  done
}

@test "without a file, every file task and every bats file runs" {
  run scripts/run-tests
  [ "$status" -eq 0 ]
  [[ $output == *"first ran"* && $output == *"second ran"* && $output == *"bats ran everything"* ]]
}

@test "a test file that isn't executable fails the run before anything runs" {
  chmod -x mise-tasks/tests/a/second
  run scripts/run-tests
  [ "$status" -ne 0 ]
  [[ $output == *"mise-tasks/tests/a/second: not executable"* && $output != *"first ran"* ]]
}

@test "a task's file runs that task alone, however the path is written" {
  local file
  for file in mise-tasks/tests/a/first ./mise-tasks/tests/a/first "$PWD/mise-tasks/tests/a/first"; do
    run scripts/run-tests "$file"
    [ "$status" -eq 0 ]
    [[ $output == *"first ran"* && $output != *"second ran"* && $output != *"bats ran"* ]]
  done
}

@test "a bats file runs alone, and files of both kinds run together" {
  run scripts/run-tests tests/scripts/lib.bats
  [ "$status" -eq 0 ]
  [[ $output == *"bats ran tests/scripts/lib.bats"* && $output != *"first ran"* ]]
  run scripts/run-tests mise-tasks/tests/a/second tests/scripts/lib.bats
  [ "$status" -eq 0 ]
  [[ $output == *"second ran"* && $output == *"bats ran tests/scripts/lib.bats"* && $output != *"first ran"* ]]
}

@test "one failing test fails the run, after the others have run" {
  printf '#!/bin/sh\nexit 1\n' >mise-tasks/tests/a/first
  run scripts/run-tests
  [ "$status" -ne 0 ]
  [[ $output == *"second ran"* && $output == *"bats ran everything"* ]]
}

@test "the list after a run holds nothing an earlier run left" {
  cp "$repo/scripts/list-skips" scripts/
  mkdir -p .cache/test-notes
  echo "tests:a:gone: skipped: old (left over)" >.cache/test-notes/a-gone
  run scripts/run-tests
  [[ $output == *"Skipped tests and notices of the test tasks:"* ]]
  [[ $output != *"left over"* ]]
}
