#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Unit tests for scripts/lib.sh.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  # A fixture repo: a copy of lib.sh under scripts/.
  fx=$(cd "$BATS_TEST_TMPDIR" && pwd -P)/repo
  mkdir -p "$fx/scripts"
  cp "$repo/scripts/lib.sh" "$fx/scripts/lib.sh"
  source "$fx/scripts/lib.sh"
}

@test "repo_root prints the directory above scripts/" {
  run repo_root
  [ "$status" -eq 0 ]
  [ "$output" = "$fx" ]
}

# macOS's /bin/bash is 3.2; the scripts need bash 5 or later.
@test "lib.sh refuses a bash older than 5, saying how to get it" {
  local old='' b
  for b in /bin/bash /usr/bin/bash; do
    [ -x "$b" ] && [ "$("$b" -c 'echo "${BASH_VERSINFO[0]}"')" -lt 5 ] && old=$b
  done
  [ -n "$old" ] || skip "no bash older than 5 here"
  run "$old" -c 'set -euo pipefail; source "$1"; echo sourced' _ "$fx/scripts/lib.sh"
  [ "$status" -eq 1 ]
  [[ "$output" == *"need bash 5 or later"*"install bash 5: brew install bash"* ]]
  [[ "$output" != *sourced* ]]
}

@test "die prints its message and exits 1" {
  run die "something broke"
  [ "$status" -eq 1 ]
  [ "$output" = "something broke" ]
}
