#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/prepare-release. Each test runs a copy of the script in a git
# repo whose `outdated` and `last-release` are fixtures: outdated prints the
# pins.txt of the tree it is asked about, last-release prints the tag in $LAST_BELOW_<version> (dots as underscores) for the version
# --before names, else $LAST_TAG. Notes are changie files in docs/releases/unreleased/; changie and prettier are the real ones.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX
  co=$BATS_TEST_TMPDIR/checkout
  mkdir -p "$co/scripts" "$co/autark8s-tools/lib" "$co/docs/releases/unreleased"
  cp "$repo/scripts/prepare-release" "$co/scripts/"
  cp "$repo/autark8s-tools/lib/lib.sh" "$co/autark8s-tools/lib/"
  cp "$repo/.changie.yaml" "$repo/.prettierrc.yaml" "$repo/.editorconfig" "$co/"
  cat >"$co/scripts/outdated" <<'STUB'
#!/usr/bin/env bash
[[ $1 == --pins ]] || exit 2
cat "$AUTARK8S_PROJECT/pins.txt"
STUB
  cat >"$co/scripts/last-release" <<'STUB'
#!/usr/bin/env bash
[[ -z ${LAST_FAIL:-} ]] || { echo "gh: HTTP 401" >&2; exit 1; }
[[ $1 == --before ]] || exit 2
var=LAST_BELOW_${2//./_}
echo "${!var-${LAST_TAG:-}}"
STUB
  chmod +x "$co"/scripts/*
  git -C "$co" init -q -b main
  git -C "$co" config user.name test
  git -C "$co" config user.email test@example.com
  printf 'chart-a\t1.0.0\nchart-b\t2.0.0\nchart-c\t3.0.0\ntalos\tv1.0.0\ntalos\tv1.1.0\n' >"$co/pins.txt"
  git -C "$co" add -A
  git -C "$co" commit -q -m first
  git -C "$co" tag v0.1.0
  printf 'chart-a\t1.1.0\nchart-b\t2.0.0\nchart-d\tsha256:abc\ntalos\tv1.0.0\ntalos\tv1.2.0\n' >"$co/pins.txt"
  note fixed-thing Fixed host "A fix."
  note new-thing Added cli "A feature."
  git -C "$co" add -A
  git -C "$co" commit -q -m second
  export LAST_TAG=v0.1.0
}

# note <file> <heading> <area> <title> [<body> [<action>]]: write a note file.
note() {
  {
    printf 'component: %s\nkind: %s\n' "$2" "$3"
    [[ -z ${5:-} ]] || printf 'body: |-\n  %s\n' "$5"
    printf 'time: 2026-12-01T12:00:00.000000000+00:00\ncustom:\n  Title: |-\n    %s\n' "$4"
    [[ -z ${6:-} ]] || printf '  Action: |-\n    %s\n' "$6"
  } >"$co/docs/releases/unreleased/$1.yaml"
}

prepare() { (cd "$co" && scripts/prepare-release "$@"); }

# refused <args...>: the run fails with the message in $want and changes no file.
refused() {
  before=$(cd "$co" && find . -path ./.git -prune -o -type f -print | sort | xargs sha256sum)
  run prepare "$@"
  [ "$status" -eq 1 ]
  # shellcheck disable=SC2154 # the caller sets want
  [[ $output == *"$want"* ]] || {
    echo "$output"; return 1
  }
  after=$(cd "$co" && find . -path ./.git -prune -o -type f -print | sort | xargs sha256sum)
  [ "$before" = "$after" ]
}

@test "writes the notes by heading and area, then a table of exactly the pins that changed since the last release" {
  run prepare v0.2.0
  [ "$status" -eq 0 ]
  [ "$(cat "$co/docs/releases/v0.2.0.md")" = "$(cat <<'MD'
# v0.2.0

## Added

### CLI

- **A feature.**

## Fixed

### Hosts

- **A fix.**

## Dependencies

| Pin     | From           | To             |
| ------- | -------------- | -------------- |
| chart-a | 1.0.0          | 1.1.0          |
| chart-c | 3.0.0          | -              |
| chart-d | -              | sha256:abc     |
| talos   | v1.0.0, v1.1.0 | v1.0.0, v1.2.0 |
MD
  )" ]
}

@test "a note shows its title, its detail and the action the adopter must take" {
  rm "$co"/docs/releases/unreleased/*
  note renamed Breaking cli "Commands are renamed." "The old names are gone." "rename them in your scripts."
  git -C "$co" add -A && git -C "$co" commit -q -m breaking
  run prepare v0.2.0
  [ "$status" -eq 0 ]
  [ "$(sed -n '1,/^## Dependencies/p' "$co/docs/releases/v0.2.0.md")" = "$(cat <<'MD'
# v0.2.0

## Breaking

### CLI

- **Commands are renamed.** The old names are gone.

  **What to do:** rename them in your scripts.

## Dependencies
MD
  )" ]
}

@test "formats a note's table and a multi-line detail" {
  rm "$co"/docs/releases/unreleased/*
  cat >"$co/docs/releases/unreleased/table.yaml" <<'YAML'
component: Changed
kind: cluster
body: |-
  Names, before and now:

  | Before | Now |
  | --- | --- |
  | `a` | `bb` |
time: 2026-12-01T12:00:00.000000000+00:00
custom:
  Title: |-
    A table.
YAML
  git -C "$co" add -A && git -C "$co" commit -q -m table
  run prepare v0.2.0
  [ "$status" -eq 0 ]
  [ "$(sed -n '/^### Clusters/,/^## Dependencies/p' "$co/docs/releases/v0.2.0.md")" = "$(cat <<'MD'
### Clusters

- **A table.** Names, before and now:

  | Before | Now  |
  | ------ | ---- |
  | `a`    | `bb` |

## Dependencies
MD
  )" ]
  if grep -q ' $' "$co/docs/releases/v0.2.0.md"; then return 1; fi
}

@test "leaves out of the table the pins under examples/ and fixture-projects/, a project's pins" {
  printf 'cluster\tv0.1.0\texamples/reference/tofu/clusters/ci/main.tf\ntalos\tv1.3.0\tfixture-projects/forgejo/topology/clusters/x.yaml\n' >>"$co/pins.txt"
  git -C "$co" add -A && git -C "$co" commit -q -m projects
  run prepare v0.2.0
  [ "$status" -eq 0 ]
  [ "$(sed -n '/^## Dependencies/,$p' "$co/docs/releases/v0.2.0.md")" = "$(cat <<'MD'
## Dependencies

| Pin     | From           | To             |
| ------- | -------------- | -------------- |
| chart-a | 1.0.0          | 1.1.0          |
| chart-c | 3.0.0          | -              |
| chart-d | -              | sha256:abc     |
| talos   | v1.0.0, v1.1.0 | v1.0.0, v1.2.0 |
MD
  )" ]
}

@test "moves the note files into the version's folder and commits nothing" {
  head=$(git -C "$co" rev-parse HEAD)
  run prepare v0.2.0
  [ "$status" -eq 0 ]
  [ -f "$co/docs/releases/v0.2.0/new-thing.yaml" ]
  [ -f "$co/docs/releases/v0.2.0/fixed-thing.yaml" ]
  [ -z "$(ls -A "$co/docs/releases/unreleased")" ]
  [ "$(git -C "$co" rev-parse HEAD)" = "$head" ]
}

@test "prints the commands that commit and tag" {
  run prepare v0.2.0
  [[ $output == *"git add -A docs/releases ':!docs/releases/adi'"* ]]
  [[ $output == *'git commit -m "docs: prepare v0.2.0 release notes"'* ]]
  [[ $output == *"git tag -s v0.2.0-rc.1 -m v0.2.0-rc.1"* ]]
}

@test "says so when no pin changed" {
  git -C "$co" tag v0.1.1
  LAST_TAG=v0.1.1 run prepare v0.2.0
  [ "$status" -eq 0 ]
  grep -qx 'No pin changed.' "$co/docs/releases/v0.2.0.md"
  if grep -q '| Pin' "$co/docs/releases/v0.2.0.md"; then
    echo "unexpected match in $co/docs/releases/v0.2.0.md"; return 1
  fi
}

@test "compares the dependencies against the release --before names" {
  printf 'chart-a\t1.0.5\nchart-b\t2.0.0\nchart-c\t3.0.0\ntalos\tv1.0.0\ntalos\tv1.1.0\n' >"$co/pins.txt"
  git -C "$co" add -A && git -C "$co" commit -q -m patch && git -C "$co" tag v0.1.1
  printf 'chart-a\t1.1.0\nchart-b\t2.0.0\nchart-c\t3.0.0\ntalos\tv1.0.0\ntalos\tv1.1.0\n' >"$co/pins.txt"
  git -C "$co" add -A && git -C "$co" commit -q -m third
  LAST_BELOW_v0_1_2=v0.1.1 run prepare v0.1.2
  [ "$status" -eq 0 ]
  grep -qx '| chart-a | 1.0.5 | 1.1.0 |' "$co/docs/releases/v0.1.2.md"
  if grep -q 'chart-c' "$co/docs/releases/v0.1.2.md"; then
    echo "unexpected match in $co/docs/releases/v0.1.2.md"; return 1
  fi
}

@test "with no last release, the dependencies section is First release." {
  LAST_TAG='' run prepare v0.2.0
  [ "$status" -eq 0 ]
  [ "$(sed -n '/^## Dependencies/,$p' "$co/docs/releases/v0.2.0.md")" = "$(printf '## Dependencies\n\nFirst release.')" ]
}

@test "leaves no worktree behind" {
  run prepare v0.2.0
  [ "$status" -eq 0 ]
  [ "$(git -C "$co" worktree list | wc -l)" -eq 1 ]
}

@test "refuses a version that is not vX.Y.Z" {
  want="vX.Y.Z" refused 0.2.0
  want="vX.Y.Z" refused v0.2.0-rc.1
}

@test "refuses when the release is already tagged" {
  git -C "$co" tag v0.2.0
  want="v0.2.0 is already tagged" refused v0.2.0
}

@test "a candidate tag does not stop it" {
  git -C "$co" tag v0.2.0-rc.1
  run prepare v0.2.0
  [ "$status" -eq 0 ]
}

@test "a release with no notes still gets its file, with the dependencies" {
  rm "$co"/docs/releases/unreleased/*
  git -C "$co" add -A && git -C "$co" commit -q -m empty
  run prepare v0.2.0
  [ "$status" -eq 0 ]
  [ "$(head -5 "$co/docs/releases/v0.2.0.md")" = "$(printf '# v0.2.0\n\n## Dependencies\n\n| Pin     | From           | To             |')" ]
}

@test "a second run for a candidate rebuilds the file with the notes added since" {
  prepare v0.2.0 >/dev/null
  git -C "$co" add -A && git -C "$co" commit -q -m rc1
  note later Changed host "A later change."
  printf 'chart-a\t1.2.0\nchart-b\t2.0.0\nchart-d\tsha256:abc\ntalos\tv1.0.0\ntalos\tv1.2.0\n' >"$co/pins.txt"
  git -C "$co" add -A && git -C "$co" commit -q -m rc2
  run prepare v0.2.0
  [ "$status" -eq 0 ]
  [ "$(cat "$co/docs/releases/v0.2.0.md")" = "$(cat <<'MD'
# v0.2.0

## Added

### CLI

- **A feature.**

## Changed

### Hosts

- **A later change.**

## Fixed

### Hosts

- **A fix.**

## Dependencies

| Pin     | From           | To             |
| ------- | -------------- | -------------- |
| chart-a | 1.0.0          | 1.2.0          |
| chart-c | 3.0.0          | -              |
| chart-d | -              | sha256:abc     |
| talos   | v1.0.0, v1.1.0 | v1.0.0, v1.2.0 |
MD
  )" ]
}

# tree: every file of the checkout but .git, dotfiles included.
tree() { (cd "$co" && find . -path ./.git -prune -o -type f -print | sort); }

@test "a candidate, another candidate and the release each have every note, and unreleased stays empty" {
  prepare v0.2.0 >/dev/null
  git -C "$co" add -A && git -C "$co" commit -q -m rc1
  note second Added host "A second feature."
  prepare v0.2.0 >/dev/null
  git -C "$co" add -A && git -C "$co" commit -q -m rc2
  [ "$(grep -c '^- \*\*' "$co/docs/releases/v0.2.0.md")" -eq 3 ]
  note third Fixed cli "A third fix."
  run prepare v0.2.0
  [ "$status" -eq 0 ]
  [ "$(grep -c '^- \*\*' "$co/docs/releases/v0.2.0.md")" -eq 4 ]
  [ -z "$(ls -A "$co/docs/releases/unreleased")" ]
  [ "$(find "$co/docs/releases/v0.2.0" -type f | wc -l)" -eq 4 ]
}

@test "a run with nothing new changes nothing" {
  prepare v0.2.0 >/dev/null
  git -C "$co" add -A && git -C "$co" commit -q -m rc1
  run prepare v0.2.0
  [ "$status" -eq 0 ]
  [ -z "$(git -C "$co" status --porcelain)" ]
}

@test "leaves only the notes file and the version's folder behind" {
  before=$(tree)
  run prepare v0.2.0
  [ "$status" -eq 0 ]
  [ "$(tree)" = "$( (
    echo "${before//\/unreleased\///v0.2.0/}"
    echo ./docs/releases/v0.2.0.md
  ) | sort)" ]
}

@test "an edit to a note in the version's folder reaches the file on the next run" {
  prepare v0.2.0 >/dev/null
  git -C "$co" add -A && git -C "$co" commit -q -m rc1
  sed -i.bak 's/A feature\./A better feature./' "$co/docs/releases/v0.2.0/new-thing.yaml"
  rm "$co/docs/releases/v0.2.0/new-thing.yaml.bak"
  run prepare v0.2.0
  [ "$status" -eq 0 ]
  grep -qx -- '- \*\*A better feature.\*\*' "$co/docs/releases/v0.2.0.md"
}

@test "a patch on a release branch builds the same shape from its own note files" {
  git -C "$co" tag v0.1.1
  rm "$co"/docs/releases/unreleased/*
  note patch-fix Fixed cluster "A patch fix."
  git -C "$co" add -A && git -C "$co" commit -q -m patch
  LAST_TAG=v0.1.1 run prepare v0.1.2
  [ "$status" -eq 0 ]
  [ "$(sed -n '1,/^## Dependencies/p' "$co/docs/releases/v0.1.2.md")" = "$(printf '# v0.1.2\n\n## Fixed\n\n### Clusters\n\n- **A patch fix.**\n\n## Dependencies')" ]
}

@test "prints the next candidate tag after the highest existing one" {
  git -C "$co" tag v0.2.0-rc.1
  run prepare v0.2.0
  [[ $output == *"git tag -s v0.2.0-rc.2 -m v0.2.0-rc.2"* ]]
}

@test "refuses uncommitted changes outside docs/releases" {
  echo x >>"$co/pins.txt"
  want="uncommitted changes" refused v0.2.0
}

@test "an uncommitted note does not stop it" {
  note fresh Added cli "A fresh note."
  run prepare v0.2.0
  [ "$status" -eq 0 ]
  grep -qx -- '- \*\*A fresh note.\*\*' "$co/docs/releases/v0.2.0.md"
}

@test "an uncommitted ADI note neither stops it nor is in the git add it prints" {
  mkdir -p "$co/docs/releases/adi/bridge/unreleased"
  echo "component: Added" >"$co/docs/releases/adi/bridge/unreleased/adi.yaml"
  run prepare v0.2.0
  [ "$status" -eq 0 ]
  add=$(sed -n 's/^  \(git add .*\)$/\1/p' <<<"$output")
  (cd "$co" && eval "$add")
  [ "$(git -C "$co" diff --cached --name-only -- docs/releases/adi)" = "" ]
  git -C "$co" diff --cached --name-only | grep -qx docs/releases/v0.2.0.md
}

@test "refuses an untracked file" {
  echo x >"$co/stray"
  want="uncommitted changes" refused v0.2.0
}

@test "fails with gh's message when the last release cannot be found" {
  LAST_FAIL=1 want="gh: HTTP 401" refused v0.2.0
}
