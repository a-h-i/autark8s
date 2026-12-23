#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/prune-task-cache on what a real mise stored: a small project with a task that builds a large
# file and one that depends on it.

setup() {
  command -v mise >/dev/null || skip "mise is not installed"
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  unset MISE_TASK_CACHE MISE_TASK_SKIP
  co=$(cd "$BATS_TEST_TMPDIR" && pwd -P)/checkout
  mkdir -p "$co"
  cd "$co" || return
  export MISE_TRUSTED_CONFIG_PATHS=$co MISE_TASK_CACHE_DIR=$BATS_TEST_TMPDIR/cache MISE_STATE_DIR=$BATS_TEST_TMPDIR/state
  export MISE_OFFLINE=true MISE_AUTO_INSTALL=false MISE_NO_HOOKS=1
  cat >mise.toml <<'TOML'
[settings]
experimental = true

[tasks.build]
sources = ["version"]
outputs = ["built"]
cache = { enabled = true }
run = "{ cat version; head -c 3000000 /dev/urandom; } >built; echo built it"

[tasks.check]
depends = ["build"]
sources = ["version"]
outputs = []
cache = { enabled = true }
run = "head -1 built"
TOML
  git init -q
  marker=$BATS_TEST_TMPDIR/restored
}

# A fresh machine: no output and no memory of what ran.
fresh() { rm -rf built "$MISE_STATE_DIR"; }
prune() { "$repo/scripts/prune-task-cache" "$MISE_TASK_CACHE_DIR" "$marker"; }
archives() { find "$MISE_TASK_CACHE_DIR" -name '*.tar.zst' -size +1M | wc -l | tr -d ' '; }
records() { find "$MISE_TASK_CACHE_DIR" -name '*.json' | wc -l | tr -d ' '; }

@test "a large output the run neither used nor made goes, and every result stays" {
  echo one >version
  run mise run check
  [ "$status" -eq 0 ]
  sleep 1
  touch "$marker"
  sleep 1
  echo two >version
  run mise run check
  [ "$status" -eq 0 ]
  [ "$(archives)" -eq 2 ]
  local before
  before=$(records)
  prune
  [ "$(archives)" -eq 1 ]
  [ "$(records)" -eq $((before - 1)) ]
}

@test "a large output the run used stays" {
  echo one >version
  run mise run check
  sleep 1
  touch "$marker"
  sleep 1
  fresh
  run mise run check
  [ "$status" -eq 0 ]
  prune
  [ "$(archives)" -eq 1 ]
}

@test "a result whose dependency's output was dropped is replayed, and the dependency runs again" {
  echo one >version
  run mise run check
  sleep 1
  touch "$marker"
  prune
  [ "$(archives)" -eq 0 ]
  fresh
  run mise run check
  [ "$status" -eq 0 ]
  [[ $output == *"built it"* ]]
  [[ $output == *"[check] restored result from cache"* ]]
  [[ $output != *"corrupt"* ]]
  [ -f built ]
}

@test "without the marker nothing is removed and it fails" {
  echo one >version
  run mise run check
  run prune
  [ "$status" -eq 1 ]
  [ "$(archives)" -eq 1 ]
}
