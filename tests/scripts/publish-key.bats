#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for which targets packaging/publish and packaging/publish-deb take PUBLISH_KEY for. A distribution packaging/distributions.yaml does not list
# stops a run that gets past the check, before it reaches a target.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  cd "$repo"
}

@test "PUBLISH_KEY is refused for the default target" {
  run env -u PUBLISH_TARGET PUBLISH_KEY=other.pub packaging/publish nodist 1
  [ "$status" -eq 2 ]
  [[ "$output" == *"PUBLISH_KEY is only for an existing local folder as PUBLISH_TARGET, not s3://rpm"* ]]
}

@test "PUBLISH_KEY is refused for an s3 target" {
  run env PUBLISH_TARGET=s3://other PUBLISH_KEY=other.pub packaging/publish nodist 1
  [ "$status" -eq 2 ]
  [[ "$output" == *"not s3://other"* ]]
}

@test "PUBLISH_KEY is refused for another URL" {
  run env PUBLISH_TARGET=gs://other PUBLISH_KEY=other.pub packaging/publish nodist 1
  [ "$status" -eq 2 ]
  [[ "$output" == *"not gs://other"* ]]
}

@test "PUBLISH_KEY is refused for a folder that does not exist" {
  run env PUBLISH_TARGET="$BATS_TEST_TMPDIR/missing" PUBLISH_KEY=other.pub packaging/publish nodist 1
  [ "$status" -eq 2 ]
  [[ "$output" == *"not $BATS_TEST_TMPDIR/missing"* ]]
}

@test "PUBLISH_KEY is taken for an existing folder" {
  run env PUBLISH_TARGET="$BATS_TEST_TMPDIR" PUBLISH_KEY=other.pub packaging/publish nodist 1
  [ "$status" -ne 2 ]
  [[ "$output" != *"PUBLISH_KEY is only for"* ]]
}

@test "publish-deb takes PUBLISH_KEY for an existing folder alone" {
  for target in s3://deb gs://other "$BATS_TEST_TMPDIR/missing"; do
    run env PUBLISH_TARGET="$target" PUBLISH_KEY=other.pub packaging/publish-deb nodist 1
    [ "$status" -eq 2 ]
    [[ "$output" == *"PUBLISH_KEY is only for an existing local folder as PUBLISH_TARGET, not $target"* ]]
  done
  run env -u PUBLISH_TARGET PUBLISH_KEY=other.pub packaging/publish-deb nodist 1
  [ "$status" -eq 2 ]
  [[ "$output" == *"not s3://deb"* ]]
  run env PUBLISH_TARGET="$BATS_TEST_TMPDIR" PUBLISH_KEY=other.pub packaging/publish-deb nodist 1
  [ "$status" -eq 1 ]
  [[ "$output" == *"lists no release 1 of nodist"* ]]
}
