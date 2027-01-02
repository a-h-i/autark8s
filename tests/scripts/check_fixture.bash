#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Loaded by the tests of the checks (`load check_fixture`).

# check_fixture: the set-up of each test: `repo`, the checkout, and `fx`, an empty tree to run a check on.
# shellcheck disable=SC2034 # the test files read repo
check_fixture() {
  repo=$(cd "$BATS_TEST_DIRNAME/../../.." && pwd -P)
  # What a tool looks for in the working folder is not looked for in the repository.
  cd "$BATS_TEST_TMPDIR" || return
  fx=$BATS_TEST_TMPDIR/fx
  mkdir -p "$fx"
  # The project folder must sit under HOME; mise keeps finding its own folders.
  export MISE_DATA_DIR=${MISE_DATA_DIR:-${XDG_DATA_HOME:-$HOME/.local/share}/mise}
  export MISE_CONFIG_DIR=${MISE_CONFIG_DIR:-${XDG_CONFIG_HOME:-$HOME/.config}/mise}
  export MISE_STATE_DIR=${MISE_STATE_DIR:-${XDG_STATE_HOME:-$HOME/.local/state}/mise}
  export MISE_CACHE_DIR=${MISE_CACHE_DIR:-${XDG_CACHE_HOME:-$HOME/.cache}/mise}
  export HOME=$BATS_TEST_TMPDIR
  # A git hook exports these for the real repo; tools would then read the real
  # repo instead of the fixture.
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX
}

# sed_file <expression> <file>: edit the file in place, as `sed -i` does, which
# BSD sed (macOS) spells differently. Writing through cat keeps the file's mode.
sed_file() {
  sed "$1" "$2" >"$BATS_TEST_TMPDIR/sed_file.out" && cat "$BATS_TEST_TMPDIR/sed_file.out" >"$2"
}

# stand_in <tool> <script>: a tool of that name, first on PATH, that runs the script with `real` set to the real one.
stand_in() {
  mkdir -p "$BATS_TEST_TMPDIR/stand-ins"
  printf '#!/usr/bin/env bash\nreal=%q\n%s\n' "$(type -P "$1")" "$2" >"$BATS_TEST_TMPDIR/stand-ins/$1"
  chmod +x "$BATS_TEST_TMPDIR/stand-ins/$1"
  PATH=$BATS_TEST_TMPDIR/stand-ins:$PATH
}
