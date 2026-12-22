#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

@test "installed tools expose the auction watcher outside the repo" {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  cp -R "$repo/autark8s-tools" "$BATS_TEST_TMPDIR/install"
  cd "$BATS_TEST_TMPDIR"
  PATH=$PWD/install/bin:$PATH
  run autark8s-hetzner-auction-watch --help
  [ "$status" -eq 0 ]
  [[ "$output" == *usage* ]]
}
