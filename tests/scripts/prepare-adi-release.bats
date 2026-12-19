#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/prepare-adi-release, run as a copy in a git repo that holds the bridge's and a driver's modules,
# with a note in each part's unreleased folder and one in the platform's. changie and prettier are the real ones.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX
  co=$BATS_TEST_TMPDIR/checkout
  mkdir -p "$co/scripts" "$co/autark8s-tools/lib" "$co/docs/releases/adi" "$co/adi/bridge" "$co/adi/drivers/rfc2136"
  cp "$repo/scripts/prepare-adi-release" "$co/scripts/"
  cp "$repo/autark8s-tools/lib/lib.sh" "$co/autark8s-tools/lib/"
  cp "$repo/docs/releases/adi/changie.yaml" "$co/docs/releases/adi/"
  cp "$repo/.prettierrc.yaml" "$repo/.editorconfig" "$co/"
  touch "$co/adi/bridge/go.mod" "$co/adi/drivers/rfc2136/go.mod"
  note drivers/rfc2136 renamed Breaking "A setting has a new name." "rename it in your provider's settings."
  note drivers/rfc2136 fixed Fixed "A fix."
  note bridge added Added "The bridge's change."
  mkdir -p "$co/docs/releases/unreleased"
  echo "component: Added" >"$co/docs/releases/unreleased/platform.yaml"
  git -C "$co" init -q -b main
  git -C "$co" config user.name test
  git -C "$co" config user.email test@example.com
  git -C "$co" add -A
  git -C "$co" commit -q -m first
}

# note <part> <file> <heading> <title> [<action>]: write a note file in the part's unreleased folder.
note() {
  mkdir -p "$co/docs/releases/adi/$1/unreleased"
  {
    printf 'component: %s\ntime: 2026-12-01T12:00:00.000000000+00:00\ncustom:\n  Title: |-\n    %s\n' "$3" "$4"
    [[ -z ${5:-} ]] || printf '  Action: |-\n    %s\n' "$5"
  } >"$co/docs/releases/adi/$1/unreleased/$2.yaml"
}

prepare() { (cd "$co" && scripts/prepare-adi-release "$@"); }

@test "batches only the driver's notes into its version file and folder" {
  run prepare adi/drivers/rfc2136/v0.2.0
  [ "$status" -eq 0 ]
  [ "$(cat "$co/docs/releases/adi/drivers/rfc2136/v0.2.0.md")" = "$(cat <<'MD'
# v0.2.0

## Breaking

- **A setting has a new name.**

  **What to do:** rename it in your provider's settings.

## Fixed

- **A fix.**
MD
  )" ]
  [ -f "$co/docs/releases/adi/drivers/rfc2136/v0.2.0/renamed.yaml" ]
  [ -z "$(ls -A "$co/docs/releases/adi/drivers/rfc2136/unreleased")" ]
  [ -f "$co/docs/releases/adi/bridge/unreleased/added.yaml" ]
  [ -f "$co/docs/releases/unreleased/platform.yaml" ]
  [[ $output == *"git add -A docs/releases/adi/drivers/rfc2136"* ]]
}

@test "a run again for the same version takes the notes written since" {
  prepare adi/bridge/v0.2.0
  note bridge later Changed "A later change."
  run prepare adi/bridge/v0.2.0
  [ "$status" -eq 0 ]
  grep -qF -- '- **The bridge'"'"'s change.**' "$co/docs/releases/adi/bridge/v0.2.0.md"
  grep -qF -- '- **A later change.**' "$co/docs/releases/adi/bridge/v0.2.0.md"
}

@test "a part with no notes gets a version file with its title only" {
  rm -r "$co/docs/releases/adi/bridge/unreleased"
  run prepare adi/bridge/v0.1.1
  [ "$status" -eq 0 ]
  [ "$(cat "$co/docs/releases/adi/bridge/v0.1.1.md")" = "# v0.1.1" ]
}

# refused <tag> <message>: the run fails with the message, and writes no version file.
refused() {
  run prepare "$1"
  [ "$status" -eq 1 ]
  [[ $output == *"$2"* ]] || {
    echo "$output"
    return 1
  }
  [ -z "$(cd "$co" && find docs/releases/adi -name 'v*.md')" ]
}

@test "refuses a tag that names no part" {
  refused adi/sdk/v0.2.0 "adi/sdk/v0.2.0 is not adi/bridge/vX.Y.Z or adi/drivers/<driver>/vX.Y.Z"
}

@test "refuses a part with no module" {
  refused adi/drivers/nope/v0.2.0 "there is no adi/drivers/nope/go.mod"
}

@test "refuses a tag that exists" {
  git -C "$co" tag adi/bridge/v0.2.0
  refused adi/bridge/v0.2.0 "adi/bridge/v0.2.0 is already tagged"
}

@test "refuses an uncommitted change to the platform's notes" {
  echo x >"$co/docs/releases/unreleased/platform.yaml"
  refused adi/drivers/rfc2136/v0.2.0 "uncommitted changes"
}

@test "refuses an uncommitted change to the part's code" {
  echo x >"$co/adi/drivers/rfc2136/go.mod"
  refused adi/drivers/rfc2136/v0.2.0 "uncommitted changes"
}

@test "refuses an uncommitted change to another part's notes" {
  note bridge fresh Added "A fresh bridge note."
  refused adi/drivers/rfc2136/v0.2.0 "uncommitted changes"
}

@test "takes an uncommitted note in the part's own folder" {
  note drivers/rfc2136 fresh Added "A fresh note."
  run prepare adi/drivers/rfc2136/v0.2.0
  [ "$status" -eq 0 ]
  grep -qxF -- '- **A fresh note.**' "$co/docs/releases/adi/drivers/rfc2136/v0.2.0.md"
}
