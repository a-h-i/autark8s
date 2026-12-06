#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/last-release, with a stub `gh` that prints STUB_OUT and exits STUB_STATUS.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  mkdir -p "$BATS_TEST_TMPDIR/bin"
  cat >"$BATS_TEST_TMPDIR/bin/gh" <<'STUB'
#!/bin/sh
[ -z "$STUB_ERR" ] || echo "$STUB_ERR" >&2
[ -z "$STUB_OUT" ] || echo "$STUB_OUT"
exit "${STUB_STATUS:-0}"
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/gh"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH
}

@test "prints the tag of the newest full release" {
  STUB_OUT=v0.2.0 run "$repo/scripts/last-release"
  [ "$status" -eq 0 ]
  [ "$output" = v0.2.0 ]
}

@test "prints nothing and succeeds when there is no release" {
  run "$repo/scripts/last-release"
  [ "$status" -eq 0 ]
  [ -z "$output" ]
}

@test "fails with gh's message when gh fails" {
  STUB_ERR="gh: HTTP 401" STUB_STATUS=1 run "$repo/scripts/last-release"
  [ "$status" -eq 1 ]
  [[ $output == *"gh: HTTP 401"* ]]
}
