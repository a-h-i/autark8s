#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/check and the checks in scripts/check.d/.
# Each test builds a fixture tree and runs one check against it with --root.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$BATS_TEST_TMPDIR/fx
  mkdir -p "$fx"
  # A git hook exports these for the real repo; tools would then read the real
  # repo instead of the fixture.
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX
}

@test "gitleaks fails on a private key" {
  ssh-keygen -q -t ed25519 -N '' -C '' -f "$fx/leak"
  run "$repo/scripts/check" --root "$fx" --only gitleaks
  [ "$status" -eq 1 ]
  [[ "$output" == *"FAIL gitleaks"* ]]
  [[ "$output" == *"private-key"* ]]
}

@test "gitleaks passes on a tree with no secret" {
  printf 'a: 1\n' > "$fx/ok.yaml"
  run "$repo/scripts/check" --root "$fx" --only gitleaks
  [ "$status" -eq 0 ]
  [ "$output" = "PASS gitleaks" ]
}

@test "editorconfig passes for files that follow .editorconfig" {
  cp "$repo/.editorconfig" "$fx/"
  printf 'a:\n  b: 1\n' > "$fx/ok.yaml"
  # A list item's text sits under its marker, three spaces in: indent size isn't checked.
  printf '1. Step:\n\n   ```\n   run\n   ```\n' > "$fx/ok.md"
  run "$repo/scripts/check" --root "$fx" --only editorconfig
  [ "$status" -eq 0 ]
  [[ "$output" == *"PASS editorconfig"* ]]
}

@test "editorconfig fails on a tab indent, a missing final newline and trailing whitespace" {
  cp "$repo/.editorconfig" "$fx/"
  printf 'a:\n\tb: 1\n' > "$fx/tab.yaml"
  printf 'echo x' > "$fx/no-newline.sh"
  printf 'text  \n' > "$fx/spaces.md"
  run "$repo/scripts/check" --root "$fx" --only editorconfig
  [ "$status" -eq 1 ]
  [[ "$output" == *"tab.yaml"*"tabs instead of spaces"* ]]
  [[ "$output" == *"no-newline.sh"*"no final newline"* ]]
  [[ "$output" == *"spaces.md"*"trailing whitespace"* ]]
}

@test "checks find the pinned tools when PATH has none of them" {
  # mise shims pick a version from the current directory, and a fixture lies
  # outside the repo. Leave only mise, bash and the base system on PATH: a
  # Mac's /bin/bash is 3.2, which the scripts refuse.
  ssh-keygen -q -t ed25519 -N '' -C '' -f "$fx/leak"
  PATH="$(dirname "$(command -v mise)"):$(dirname "$(command -v bash)"):/usr/bin:/bin" run "$repo/scripts/check" --root "$fx" --only gitleaks
  [ "$status" -eq 1 ]
  [[ "$output" == *"private-key"* ]]
}

@test "--only with an unknown check fails" {
  run "$repo/scripts/check" --root "$fx" --only no-such-check
  [ "$status" -ne 0 ]
  [[ "$output" == *"no-such-check"* ]]
}

# check_home: a copy of scripts/check and lib.sh with two checks of its own,
# alpha and beta, which always pass, so a test sees which ones ran.
check_home() {
  home=$BATS_TEST_TMPDIR/home
  mkdir -p "$home/scripts/check.d"
  cp "$repo/scripts/check" "$repo/scripts/lib.sh" "$home/scripts/"
  for n in alpha beta; do
    printf 'check_%s() { return 0; }\n' "$n" > "$home/scripts/check.d/$n.sh"
  done
}

@test "--skip leaves out the named check and runs the others" {
  check_home
  run "$home/scripts/check" --root "$fx" --skip alpha
  [ "$status" -eq 0 ]
  [ "$output" = "PASS beta" ]
}

@test "--skip applies after --only" {
  check_home
  run "$home/scripts/check" --root "$fx" --only alpha --only beta --skip beta
  [ "$status" -eq 0 ]
  [ "$output" = "PASS alpha" ]
}

@test "--skip names any check, not only one --only chose" {
  check_home
  run "$home/scripts/check" --root "$fx" --only alpha --skip beta
  [ "$status" -eq 0 ]
  [ "$output" = "PASS alpha" ]
}

@test "--skip of every check fails rather than run nothing" {
  check_home
  run "$home/scripts/check" --root "$fx" --skip alpha --skip beta
  [ "$status" -eq 1 ]
  [[ "$output" == *"--skip leaves no check to run"* ]]
}

@test "--skip with an unknown check fails, and names the checks" {
  check_home
  run "$home/scripts/check" --root "$fx" --skip no-such-check
  [ "$status" -eq 1 ]
  [[ "$output" == *"unknown check: no-such-check (checks: alpha beta)"* ]]
}

@test "a failing check prints FAIL with its output, and the run exits 1" {
  check_home
  printf 'check_beta() { echo bad/file; return 1; }\n' > "$home/scripts/check.d/beta.sh"
  run "$home/scripts/check" --root "$fx"
  [ "$status" -eq 1 ]
  [ "$output" = $'PASS alpha\nFAIL beta\n  bad/file' ]
}
