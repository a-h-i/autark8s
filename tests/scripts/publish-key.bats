#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for which targets selinux/publish takes PUBLISH_KEY for.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  cd "$repo"
}

@test "PUBLISH_KEY is refused for the default target" {
  run env -u PUBLISH_TARGET PUBLISH_KEY=other.pub selinux/publish alma
  [ "$status" -eq 2 ]
  [[ "$output" == *"PUBLISH_KEY is only for a local PUBLISH_TARGET, not s3://rpm"* ]]
}

@test "PUBLISH_KEY is refused for an s3 target" {
  run env PUBLISH_TARGET=s3://other PUBLISH_KEY=other.pub selinux/publish alma
  [ "$status" -eq 2 ]
  [[ "$output" == *"not s3://other"* ]]
}
