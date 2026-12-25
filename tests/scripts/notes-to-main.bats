#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/notes-to-main, in a clone of a bare origin with a main and a release/v0.0
# whose tags v0.0.4 and v0.0.5-rc.1 carry their notes. Patch v0.0.4 moved the note files fix-a and fix-c into docs/releases/v0.0.4/; fix-d was backported and
# reverted before the release. main has fix-a, fix-d and other, but not fix-c. A stub `gh` answers `gh pr list` with
# the JSON of $GH_PRS (none by default), and for `gh pr create` records its arguments in $GH_LOG
# and prints a pull request's URL, or fails as gh does when GH_FAIL is set.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX GITHUB_ACTIONS
  mkdir -p "$BATS_TEST_TMPDIR/bin"
  export GH_LOG=$BATS_TEST_TMPDIR/gh.log
  cat >"$BATS_TEST_TMPDIR/bin/gh" <<'STUB'
#!/usr/bin/env bash
if [[ $1 == pr && $2 == list ]]; then
  jq_expr=.
  while (($#)); do [[ $1 == --jq ]] && jq_expr=$2; shift; done
  jq -r "$jq_expr" <<<"${GH_PRS:-[]}"
  exit 0
fi
[[ $1 == pr && $2 == create ]] || { echo "unknown command \"$1 $2\" for \"gh\"" >&2; exit 1; }
if [[ -n ${GH_FAIL:-} ]]; then
  echo "HTTP 422: Validation Failed (https://api.github.com/repos/a-h-i/autark8s/pulls)" >&2
  exit 1
fi
printf '%s\n' "${@:3}" >"$GH_LOG"
echo https://github.com/a-h-i/autark8s/pull/300
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/gh"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH
  export GIT_AUTHOR_NAME=test GIT_AUTHOR_EMAIL=test@example.com GIT_COMMITTER_NAME=test GIT_COMMITTER_EMAIL=test@example.com

  git init --quiet --bare --initial-branch=main "$BATS_TEST_TMPDIR/origin.git"
  git clone --quiet "$BATS_TEST_TMPDIR/origin.git" "$BATS_TEST_TMPDIR/seed" 2>/dev/null
  cd "$BATS_TEST_TMPDIR/seed" || return 1
  mkdir -p docs/releases
  echo "# v0.0.3" >docs/releases/v0.0.3.md
  git add docs
  git commit --quiet -m base
  git tag v0.0.3
  git switch --quiet -c release/v0.0
  mkdir -p docs/releases/unreleased
  echo "component: Fixed" >docs/releases/unreleased/fix-a.yaml
  git add docs
  git commit --quiet -m "A fix"
  echo "component: Fixed" >docs/releases/unreleased/fix-c.yaml
  git add docs
  git commit --quiet -m "Another fix"
  echo "component: Fixed" >docs/releases/unreleased/fix-d.yaml
  git add docs
  git commit --quiet -m "A fix to be reverted"
  git rm --quiet docs/releases/unreleased/fix-d.yaml
  git commit --quiet -m "Revert it"
  mkdir -p docs/releases/v0.0.4
  git mv docs/releases/unreleased/fix-a.yaml docs/releases/unreleased/fix-c.yaml docs/releases/v0.0.4/
  printf '# v0.0.4\n\n## Fixed\n\n- the patch\n' >docs/releases/v0.0.4.md
  git add docs
  git commit --quiet -m "Prepare v0.0.4"
  git tag v0.0.4
  mkdir -p docs/releases/unreleased
  echo "component: Fixed" >docs/releases/unreleased/fix-b.yaml
  printf '# v0.0.5\n' >docs/releases/v0.0.5.md
  git add docs
  git commit --quiet -m "Prepare v0.0.5"
  git tag v0.0.5-rc.1
  git switch --quiet main
  echo "a feature" >feature
  mkdir -p docs/releases/unreleased
  echo "component: Fixed" >docs/releases/unreleased/fix-a.yaml
  echo "component: Fixed" >docs/releases/unreleased/fix-d.yaml
  echo "component: Added" >docs/releases/unreleased/other.yaml
  git add feature docs
  git commit --quiet -m "main after the base"
  git push --quiet origin main release/v0.0 --tags

  git clone --quiet "$BATS_TEST_TMPDIR/origin.git" "$BATS_TEST_TMPDIR/work" 2>/dev/null
  cd "$BATS_TEST_TMPDIR/work" || return 1
  git checkout --quiet v0.0.4
}

# origin <git args>: runs git in the bare origin.
origin() { git -C "$BATS_TEST_TMPDIR/origin.git" "$@"; }

@test "pushes one commit on main's tip that adds the tag's notes and its note files, deletes exactly those from unreleased, and opens a pull request into main" {
  run "$repo/scripts/notes-to-main" v0.0.4
  [ "$status" -eq 0 ]
  [ "$output" = https://github.com/a-h-i/autark8s/pull/300 ]
  [ "$(origin rev-parse release-notes/v0.0.4^)" = "$(origin rev-parse main)" ]
  [ "$(origin diff --no-renames --name-status main release-notes/v0.0.4)" = "$(printf 'D\tdocs/releases/unreleased/fix-a.yaml\nA\tdocs/releases/v0.0.4.md\nA\tdocs/releases/v0.0.4/fix-a.yaml\nA\tdocs/releases/v0.0.4/fix-c.yaml')" ]
  origin cat-file -e release-notes/v0.0.4:docs/releases/unreleased/fix-d.yaml
  origin cat-file -e release-notes/v0.0.4:docs/releases/unreleased/other.yaml
  [ "$(origin show release-notes/v0.0.4:docs/releases/v0.0.4.md)" = "$(git show v0.0.4:docs/releases/v0.0.4.md)" ]
  [ "$(sed -n 1,6p "$GH_LOG" | paste -sd' ' -)" = "--base main --head release-notes/v0.0.4 --title docs(release): add the notes of v0.0.4" ]
  grep -qF 'deletes from `docs/releases/unreleased` the note files v0.0.4 moved into `docs/releases/v0.0.4/`' "$GH_LOG"
  grep -qF 'released from `release/v0.0`' "$GH_LOG"
}

@test "leaves unreleased as it is when a newer line has a release branch" {
  origin branch release/v0.10 main
  run "$repo/scripts/notes-to-main" v0.0.4
  [ "$status" -eq 0 ]
  [ "$(origin diff --no-renames --name-status main release-notes/v0.0.4)" = "$(printf 'A\tdocs/releases/v0.0.4.md\nA\tdocs/releases/v0.0.4/fix-a.yaml\nA\tdocs/releases/v0.0.4/fix-c.yaml')" ]
  grep -qF 'leaves `docs/releases/unreleased` as it is: `release/v0.10` is a newer line' "$GH_LOG"
}

@test "deletes the released notes from unreleased on the newest line, its minor compared as a number" {
  origin branch release/v0.9 main
  git checkout --quiet -b prepare v0.0.4
  mkdir -p docs/releases/v0.10.1
  git mv docs/releases/v0.0.4/fix-a.yaml docs/releases/v0.10.1/
  echo "# v0.10.1" >docs/releases/v0.10.1.md
  git add docs
  git commit --quiet -m "Prepare v0.10.1"
  git tag v0.10.1
  git push --quiet origin prepare:release/v0.10
  run "$repo/scripts/notes-to-main" v0.10.1
  [ "$status" -eq 0 ]
  [ "$(origin diff --no-renames --name-status main release-notes/v0.10.1)" = "$(printf 'D\tdocs/releases/unreleased/fix-a.yaml\nA\tdocs/releases/v0.10.1.md\nA\tdocs/releases/v0.10.1/fix-a.yaml')" ]
}

@test "starts from main as origin has it now, not as it was fetched" {
  git clone --quiet "$BATS_TEST_TMPDIR/origin.git" "$BATS_TEST_TMPDIR/other" 2>/dev/null
  git -C "$BATS_TEST_TMPDIR/other" commit --quiet --allow-empty -m "merged since"
  git -C "$BATS_TEST_TMPDIR/other" push --quiet origin main
  run "$repo/scripts/notes-to-main" v0.0.4
  [ "$status" -eq 0 ]
  [ "$(origin log -1 --format=%s release-notes/v0.0.4^)" = "merged since" ]
}

@test "leaves the checkout as it is" {
  run "$repo/scripts/notes-to-main" v0.0.4
  [ "$status" -eq 0 ]
  [ "$(git rev-parse HEAD)" = "$(git rev-parse v0.0.4)" ]
  [ -z "$(git status --porcelain)" ]
}

@test "a candidate opens none" {
  run "$repo/scripts/notes-to-main" v0.0.5-rc.1
  [ "$status" -eq 0 ]
  [[ $output == *"v0.0.5-rc.1 is a candidate"* ]]
  [ -z "$(origin branch --list 'release-notes/*')" ]
  [ ! -e "$GH_LOG" ]
}

@test "opens none when main already has the notes" {
  git -C "$BATS_TEST_TMPDIR/seed" show v0.0.4:docs/releases/v0.0.4.md >"$BATS_TEST_TMPDIR/seed/docs/releases/v0.0.4.md"
  git -C "$BATS_TEST_TMPDIR/seed" add docs
  git -C "$BATS_TEST_TMPDIR/seed" commit --quiet -m "the notes"
  git -C "$BATS_TEST_TMPDIR/seed" push --quiet origin main
  run "$repo/scripts/notes-to-main" v0.0.4
  [ "$status" -eq 0 ]
  [[ $output == *"main already has docs/releases/v0.0.4.md"* ]]
  [ -z "$(origin branch --list 'release-notes/*')" ]
  [ ! -e "$GH_LOG" ]
}

@test "a rerun opens the pull request for a branch pushed without one" {
  GH_FAIL=1 run "$repo/scripts/notes-to-main" v0.0.4
  [ "$status" -eq 1 ]
  pushed=$(origin rev-parse release-notes/v0.0.4)
  run "$repo/scripts/notes-to-main" v0.0.4
  [ "$status" -eq 0 ]
  [ "${lines[-1]}" = https://github.com/a-h-i/autark8s/pull/300 ]
  [ "$(origin rev-parse release-notes/v0.0.4)" = "$pushed" ]
  [ "$(sed -n 1,4p "$GH_LOG" | paste -sd' ' -)" = "--base main --head release-notes/v0.0.4" ]
}

@test "opens none again when the branch has a pull request, and prints it" {
  origin branch release-notes/v0.0.4 main
  GH_PRS='[{"url": "https://github.com/a-h-i/autark8s/pull/299"}]' run "$repo/scripts/notes-to-main" v0.0.4
  [ "$status" -eq 0 ]
  [ "${lines[-1]}" = https://github.com/a-h-i/autark8s/pull/299 ]
  [ "$(origin rev-parse release-notes/v0.0.4)" = "$(origin rev-parse main)" ]
  [ ! -e "$GH_LOG" ]
}

@test "adds the tag's notes when run from a checkout of main" {
  git checkout --quiet main
  echo "# not the tag's" >docs/releases/v0.0.4.md
  run "$repo/scripts/notes-to-main" v0.0.4
  [ "$status" -eq 0 ]
  [ "$(origin show release-notes/v0.0.4:docs/releases/v0.0.4.md)" = "$(git show v0.0.4:docs/releases/v0.0.4.md)" ]
}

@test "fails when the tag has no notes" {
  git tag v0.0.6 v0.0.3
  run "$repo/scripts/notes-to-main" v0.0.6
  [ "$status" -eq 1 ]
  [[ $output == *"v0.0.6 has no docs/releases/v0.0.6.md"* ]]
}

@test "fails when the tag is not in the repo" {
  run "$repo/scripts/notes-to-main" v0.0.9
  [ "$status" -eq 1 ]
  [[ $output == *"no tag v0.0.9"* ]]
}

@test "fails with gh's message when the pull request can't be opened, naming the command to open it" {
  GH_FAIL=1 run "$repo/scripts/notes-to-main" v0.0.4
  [ "$status" -eq 1 ]
  [[ $output == *"HTTP 422"* ]]
  [[ $output == *"open it by hand: gh pr create --base main --head release-notes/v0.0.4"* ]]
}

@test "refuses a tag that is not a version" {
  run "$repo/scripts/notes-to-main" main
  [ "$status" -eq 2 ]
  [[ $output == *"not vX.Y.Z or vX.Y.Z-rc.N"* ]]
}
