#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/last-release, with a stub `gh` that lists the releases of $STUB_RELEASES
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
  # Listed newest first by date: v0.0.4 was published after v0.1.0.
  export STUB_RELEASES='v0.0.4
v0.1.1-rc.1 pre
v0.1.1 draft
v0.1.0
v0.0.3
v0.0.2'
}

@test "prints the highest release by version, not the newest by date" {
  run "$repo/scripts/last-release"
  [ "$status" -eq 0 ]
  [ "$output" = v0.1.0 ]
}

@test "compares versions as numbers" {
  STUB_RELEASES=$'v0.9.0\nv0.10.0\nv0.2.0' run "$repo/scripts/last-release"
  [ "$status" -eq 0 ]
  [ "$output" = v0.10.0 ]
}

@test "--before skips a later-dated release above the bound" {
  run "$repo/scripts/last-release" --before v0.1.1
  [ "$status" -eq 0 ]
  [ "$output" = v0.1.0 ]
}

@test "--before a release candidate means below its release" {
  run "$repo/scripts/last-release" --before v0.0.4-rc.1
  [ "$status" -eq 0 ]
  [ "$output" = v0.0.3 ]
}

@test "--before a published release leaves that release out" {
  run "$repo/scripts/last-release" --before v0.0.4
  [ "$status" -eq 0 ]
  [ "$output" = v0.0.3 ]
}

@test "--before the lowest release prints nothing" {
  run "$repo/scripts/last-release" --before v0.0.2
  [ "$status" -eq 0 ]
  [ -z "$output" ]
}

@test "drafts and pre-releases are left out" {
  STUB_RELEASES=$'v0.3.0 draft\nv0.2.0-rc.1 pre\nv0.1.0' run "$repo/scripts/last-release"
  [ "$output" = v0.1.0 ]
  STUB_RELEASES=$'v0.3.0 draft\nv0.2.0-rc.1 pre\nv0.1.0' run "$repo/scripts/last-release" --before v0.4.0
  [ "$output" = v0.1.0 ]
}

@test "refuses a bound with a suffix other than -rc.N" {
  run "$repo/scripts/last-release" --before v0.1.0-foo
  [ "$status" -eq 2 ]
  [[ $output == *"not of the form"* ]]
}

@test "refuses a bound that is not a version" {
  run "$repo/scripts/last-release" --before main
  [ "$status" -eq 2 ]
  [[ $output == *"not of the form"* ]]
}

@test "prints nothing and succeeds when there is no release" {
  STUB_RELEASES='' run "$repo/scripts/last-release"
  [ "$status" -eq 0 ]
  [ -z "$output" ]
}

@test "fails with gh's message when gh fails" {
  STUB_ERR="gh: HTTP 401" STUB_STATUS=1 run "$repo/scripts/last-release"
  [ "$status" -eq 1 ]
  [[ $output == *"gh: HTTP 401"* ]]
}
