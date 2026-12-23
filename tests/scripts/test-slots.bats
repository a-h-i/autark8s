#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/test-slots, the limit on the tests running at once, with real bats runs.

setup() {
  command -v flock >/dev/null || skip "flock is not installed"
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  # The bats running this file: the one on PATH may be a mise shim, which needs a tool config.
  PATH=$BATS_ROOT/bin:$PATH
  export BASH_ENV=$repo/scripts/test-slots TMPDIR=$BATS_TEST_TMPDIR AUTARK8S_TEST_SLOTS=2
  unset AUTARK8S_TEST_SLOT
  mkdir "$BATS_TEST_TMPDIR/running"
  export RUNNING=$BATS_TEST_TMPDIR/running COUNTS=$BATS_TEST_TMPDIR/counts
  # Each test notes how many run beside it, itself included.
  {
    echo 'count() {'
    echo '  mkdir "$RUNNING/$$"'
    echo '  sleep 0.5'
    echo '  ls "$RUNNING" | wc -l >>"$COUNTS"'
    echo '  rmdir "$RUNNING/$$"'
    echo '}'
    echo '@test "one" { count; }'
    echo '@test "two" { count; }'
    echo '@test "three" { count; }'
  } >"$BATS_TEST_TMPDIR/inner.bats"
}

inner() { bats --jobs 3 --parallel-binary-name rush "$BATS_TEST_TMPDIR/inner.bats"; }

@test "two bats runs at once keep to one limit between them" {
  inner >"$BATS_TEST_TMPDIR/first" 3>&- &
  local first=$!
  run inner
  [ "$status" -eq 0 ]
  wait "$first"
  [ "$(wc -l <"$COUNTS")" -eq 6 ]
  [ "$(sort -n "$COUNTS" | tail -1)" -eq 2 ]
}

@test "a bats run inside a test takes no slot of its own, so one slot is enough" {
  export AUTARK8S_TEST_SLOTS=1
  printf '@test "outer" { bats "%s"; }\n' "$BATS_TEST_TMPDIR/inner.bats" >"$BATS_TEST_TMPDIR/outer.bats"
  run timeout 30 bats "$BATS_TEST_TMPDIR/outer.bats"
  [ "$status" -eq 0 ]
}

@test "a failing test fails its run, and its slot is free for the next" {
  export AUTARK8S_TEST_SLOTS=1
  printf '@test "fails" { false; }\n' >"$BATS_TEST_TMPDIR/fails.bats"
  run timeout 30 bats "$BATS_TEST_TMPDIR/fails.bats"
  [ "$status" -eq 1 ]
  run timeout 30 bats "$BATS_TEST_TMPDIR/inner.bats"
  [ "$status" -eq 0 ]
}
