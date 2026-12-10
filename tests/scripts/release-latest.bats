#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/release-latest, with a stub `gh` that lists the releases of $STUB_RELEASES
# (lines of "<tag> [draft|pre]", newest first) as `gh release list` does, honouring its
# --exclude-drafts, --exclude-pre-releases and --limit, and exits STUB_STATUS.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  mkdir -p "$BATS_TEST_TMPDIR/bin"
  cat >"$BATS_TEST_TMPDIR/bin/gh" <<'STUB'
#!/bin/sh
[ -z "$STUB_ERR" ] || echo "$STUB_ERR" >&2
[ "${STUB_STATUS:-0}" -eq 0 ] || exit "$STUB_STATUS"
limit=30
while [ $# -gt 0 ]; do
  case $1 in --limit) limit=$2 ;; --exclude-drafts) nodraft=1 ;; --exclude-pre-releases) nopre=1 ;; esac
  shift
done
printf '%s\n' "$STUB_RELEASES" | while read -r tag kind; do
  [ -n "$tag" ] || continue
  [ -z "$nodraft" ] || [ "$kind" != draft ] || continue
  [ -z "$nopre" ] || [ "$kind" != pre ] || continue
  echo "$tag"
done | head -n "$limit"
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/gh"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH
  export STUB_RELEASES='v0.2.0 draft
v0.1.1-rc.1 pre
v0.1.0
v0.0.3
v0.0.2'
}

@test "a patch below the highest release is not marked Latest" {
  run "$repo/scripts/release-latest" v0.0.4
  [ "$status" -eq 0 ]
  [ "$output" = --latest=false ]
}

@test "a candidate of a patch below the highest release is not marked Latest" {
  run "$repo/scripts/release-latest" v0.0.4-rc.1
  [ "$status" -eq 0 ]
  [ "$output" = --latest=false ]
}

@test "a release above the highest one keeps GitHub's default" {
  run "$repo/scripts/release-latest" v0.1.1
  [ "$status" -eq 0 ]
  [ -z "$output" ]
}

@test "drafts and pre-releases above the tag don't count as the highest release" {
  run "$repo/scripts/release-latest" v0.1.1-rc.2
  [ "$status" -eq 0 ]
  [ -z "$output" ]
}

@test "the highest release, run again, keeps GitHub's default" {
  run "$repo/scripts/release-latest" v0.1.0
  [ "$status" -eq 0 ]
  [ -z "$output" ]
}

@test "compares versions as numbers" {
  STUB_RELEASES=$'v0.10.0\nv0.9.0' run "$repo/scripts/release-latest" v0.9.1
  [ "$output" = --latest=false ]
  STUB_RELEASES=$'v0.9.0' run "$repo/scripts/release-latest" v0.10.0
  [ -z "$output" ]
}

@test "the first release keeps GitHub's default" {
  STUB_RELEASES='' run "$repo/scripts/release-latest" v0.0.1
  [ "$status" -eq 0 ]
  [ -z "$output" ]
}

@test "fails with gh's message when gh fails" {
  STUB_ERR="gh: HTTP 401" STUB_STATUS=1 run "$repo/scripts/release-latest" v0.0.4
  [ "$status" -eq 1 ]
  [[ $output == *"gh: HTTP 401"* ]]
  [[ $output != *--latest* ]]
}

@test "refuses a tag that is not a version" {
  run "$repo/scripts/release-latest" v0.0.4-foo
  [ "$status" -eq 2 ]
  [[ $output == *"not vX.Y.Z or vX.Y.Z-rc.N"* ]]
}
