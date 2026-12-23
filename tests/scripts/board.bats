#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/board, on a boards file of the test's own and a stub `gh` that logs each call in $GH/calls
# and answers from files in $GH: merged.json, open.json, authored.json, issues.json and also.json (the issues of
# the label area/docs) for the lists, branches for the branch names, and body.md for the dashboard issue's body,
# which `gh issue edit --body-file` replaces. With GH_FAIL set it fails with that text.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  export GH=$BATS_TEST_TMPDIR/gh BOARDS_FILE=$BATS_TEST_TMPDIR/boards.json
  mkdir -p "$GH" "$BATS_TEST_TMPDIR/bin"
  cat >"$BATS_TEST_TMPDIR/bin/gh" <<'STUB'
#!/bin/sh
echo "$*" >>"$GH/calls"
[ -z "$GH_FAIL" ] || { echo "$GH_FAIL" >&2; exit 1; }
case "$1 $2 $*" in
"pr list"*"--state merged"*) cat "$GH/merged.json" ;;
"pr list"*"--author app/bot"*) cat "$GH/authored.json" ;;
"pr list"*) cat "$GH/open.json" ;;
"issue list"*"--label area/docs"*) cat "$GH/also.json" ;;
"issue list"*) cat "$GH/issues.json" ;;
"api repos/{owner}/{repo}/branches"*) cat "$GH/branches" ;;
"issue view"*) python3 -c 'import json, sys; print(json.dumps({"body": open(sys.argv[1]).read()}))' "$GH/body.md" ;;
"issue edit"*) while [ "$1" != --body-file ]; do shift; done; cp "$2" "$GH/body.md" ;;
esac
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/gh"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH
  echo '[]' >"$GH/merged.json"
  echo '[]' >"$GH/open.json"
  echo '[]' >"$GH/issues.json"
  echo '[]' >"$GH/also.json"
  echo '[]' >"$GH/authored.json"
  echo 'An older body.' >"$GH/body.md"
  cat >"$BOARDS_FILE" <<'BOARDS'
{
  "test-board": {
    "title": "Test board",
    "dashboard": 7,
    "label": "agent/test-board",
    "seen": "seen/test-board",
    "open_pull_requests": 3,
    "scopes": {
      "merged": {"since": "2026-01-01", "limit": 2, "skip_authors": ["app/bot"], "skip_paths": ["*.md", "docs/*"]},
      "rotate": {"parts": [{"name": "first", "paths": ["a"]}, {"name": "second", "paths": ["b"]}]},
      "open": {"issues": 3, "also": "area/docs"},
      "bumps": {"kind": "authored", "author": "app/bot", "without": ["DO NOT MERGE"]},
      "lines": {"kind": "branches", "pattern": "release/*"}
    }
  }
}
BOARDS
}

# merged <number> <merged at> <author> <path>...: one merged pull request, as `gh pr list --json` gives it.
merged() {
  local number=$1 at=$2 author=$3 files
  shift 3
  files=$(printf '{"path":"%s"},' "$@")
  printf '{"number":%s,"title":"change %s","mergedAt":"%s","mergeCommit":{"oid":"c%s"},"author":{"login":"%s"},"files":[%s]}' \
    "$number" "$number" "$at" "$number" "$author" "${files%,}"
}

board() { run "$repo/scripts/board" "$@"; }

field() { python3 -c 'import json, sys; print(json.dumps(json.load(sys.stdin)[sys.argv[1]]))' "$1" <<<"$output"; }

@test "merged takes the oldest unread pull requests up to the limit, and counts the rest" {
  echo "[$(merged 4 2026-01-04 ann a.go),$(merged 2 2026-01-02 ann a.go),$(merged 3 2026-01-03 ann a.go),$(merged 5 2026-01-05 ann a.go)]" >"$GH/merged.json"
  board work test-board merged
  [ "$status" -eq 0 ]
  [ "$(field take)" = '[{"number": 2, "title": "change 2", "commit": "c2", "files": ["a.go"]}, {"number": 3, "title": "change 3", "commit": "c3", "files": ["a.go"]}]' ]
  [ "$(field queued)" = 2 ]
}

@test "merged skips a pull request of a skipped author, and one that only changes left-out files" {
  echo "[$(merged 1 2026-01-01 app/bot a.go),$(merged 2 2026-01-02 ann README.md docs/a/b.md),$(merged 3 2026-01-03 ann a.go README.md)]" >"$GH/merged.json"
  board work test-board merged
  [ "$(field skip)" = '[1, 2]' ]
  [[ "$(field take)" == '[{"number": 3,'* ]]
}

@test "merged leaves a skipped pull request after the last taken one for a later run" {
  echo "[$(merged 1 2026-01-01 ann a.go),$(merged 2 2026-01-02 ann a.go),$(merged 3 2026-01-03 ann README.md),$(merged 4 2026-01-04 ann a.go)]" >"$GH/merged.json"
  board work test-board merged
  [ "$(field skip)" = '[]' ]
  [ "$(field queued)" = 1 ]
}

@test "merged asks only for pull requests without the board's two labels, merged since the scope began" {
  board work test-board merged
  grep -q -- '--search merged:>=2026-01-01 -label:seen/test-board -label:agent/test-board' "$GH/calls"
}

@test "work writes nothing" {
  for scope in merged rotate open; do
    board work test-board "$scope"
    [ "$status" -eq 0 ]
  done
  run grep -q ' edit ' "$GH/calls"
  [ "$status" -ne 0 ]
}

@test "every scope says how many pull requests the board may still open" {
  echo '[{"number":11,"title":"a"},{"number":12,"title":"b"}]' >"$GH/open.json"
  board work test-board rotate
  [ "$(field may_open)" = 1 ]
  echo '[{"number":11,"title":"a"},{"number":12,"title":"b"},{"number":13,"title":"c"},{"number":14,"title":"d"}]' >"$GH/open.json"
  board work test-board rotate
  [ "$(field may_open)" = 0 ]
}

@test "open gives the board's pull requests and its oldest issues, without the dashboard" {
  echo '[{"number":12,"title":"b"},{"number":11,"title":"a"}]' >"$GH/open.json"
  echo '[{"number":9,"title":"i9"},{"number":7,"title":"the dashboard"},{"number":8,"title":"i8"},{"number":10,"title":"i10"},{"number":6,"title":"i6"}]' >"$GH/issues.json"
  board work test-board open
  [ "$(field pull_requests)" = '[{"number": 11, "title": "a"}, {"number": 12, "title": "b"}]' ]
  [ "$(field issues)" = '[{"number": 6, "title": "i6"}, {"number": 8, "title": "i8"}, {"number": 9, "title": "i9"}]' ]
}

@test "open takes the issues of the scope's other label after the board's own, each once" {
  echo '[{"number":9,"title":"i9"}]' >"$GH/issues.json"
  echo '[{"number":9,"title":"i9"},{"number":3,"title":"i3"}]' >"$GH/also.json"
  board work test-board open
  [ "$(field issues)" = '[{"number": 9, "title": "i9"}, {"number": 3, "title": "i3"}]' ]
}

@test "an authored scope gives the author's open pull requests without the held ones, and records what was read" {
  echo '[{"number":22,"title":"b","labels":[{"name":"DO NOT MERGE"}]},{"number":21,"title":"a","labels":[{"name":"area/ci"}]}]' >"$GH/authored.json"
  board work test-board bumps
  [ "$(field pull_requests)" = '[{"number": 21, "title": "a", "labels": [{"name": "area/ci"}]}]' ]
  board record test-board bumps --run https://example.test/1 --read '#21'
  grep -q '^| `bumps` | \[.*\](https://example.test/1) | #21 | 1 pull requests |$' "$GH/body.md"
}

@test "a branches scope gives the branches that match its pattern" {
  printf '%s\n' main release/v0.2 feat/x release/v0.1 >"$GH/branches"
  board work test-board lines
  [ "$(field branches)" = '["release/v0.1", "release/v0.2"]' ]
}

@test "rotate starts at the first part, moves on after each run, and comes round again" {
  board work test-board rotate
  [ "$(field part)" = '{"name": "first", "paths": ["a"]}' ]
  board record test-board rotate --run https://example.test/1 --part first
  [ "$status" -eq 0 ]
  board work test-board rotate
  [ "$(field part)" = '{"name": "second", "paths": ["b"]}' ]
  board record test-board rotate --run https://example.test/2 --part second
  board work test-board rotate
  [ "$(field part)" = '{"name": "first", "paths": ["a"]}' ]
}

@test "rotate refuses a part that is not the next one, and writes nothing" {
  board record test-board rotate --run https://example.test/1 --part second
  [ "$status" -ne 0 ]
  [[ "$output" == *"the next part is 'first', not 'second'"* ]]
  [ "$(cat "$GH/body.md")" = 'An older body.' ]
}

@test "record merged labels each pull request seen, and the dashboard says what was read and what is queued" {
  echo "[$(merged 1 2026-01-01 ann a.go),$(merged 2 2026-01-02 ann a.go),$(merged 3 2026-01-03 ann a.go)]" >"$GH/merged.json"
  board record test-board merged --run https://example.test/1 --seen 1 2
  [ "$status" -eq 0 ]
  grep -qx 'pr edit 1 --add-label seen/test-board' "$GH/calls"
  grep -qx 'pr edit 2 --add-label seen/test-board' "$GH/calls"
  grep -Eq '^\| `merged` \| \[[0-9]{4}-[0-9]{2}-[0-9]{2}\]\(https://example.test/1\) \| #1, #2 \| 1 pull requests \|$' "$GH/body.md"
}

@test "a run of one scope keeps what the other scopes recorded" {
  board record test-board rotate --run https://example.test/1 --part first
  board record test-board open --run https://example.test/2
  grep -q '^| `rotate` | \[.*\](https://example.test/1) | first | next: second |$' "$GH/body.md"
  grep -q '^| `open` | \[.*\](https://example.test/2) | its open work | 0 pull requests, 0 issues |$' "$GH/body.md"
  grep -qx '| `merged` | never | | |' "$GH/body.md"
  grep -qx '| `lines` | never | | |' "$GH/body.md"
}

@test "what waits stays on the dashboard while it is open, and leaves when it closes" {
  echo '[{"number":11,"title":"a fix"}]' >"$GH/open.json"
  board record test-board open --run https://example.test/1 --waiting '11=the maintainer: it changes behaviour'
  grep -qx '| #11 a fix | the maintainer: it changes behaviour |' "$GH/body.md"
  board record test-board rotate --run https://example.test/2 --part first
  grep -qx '| #11 a fix | the maintainer: it changes behaviour |' "$GH/body.md"
  echo '[]' >"$GH/open.json"
  board record test-board rotate --run https://example.test/3 --part second
  run grep -q '#11' "$GH/body.md"
  [ "$status" -ne 0 ]
  grep -qx 'Nothing.' "$GH/body.md"
}

@test "what stopped a run is on the dashboard until that scope runs again, whatever it holds" {
  board record test-board open --run https://example.test/1 --stopped 'the hook failed --> twice'
  grep -qx -- '- `open`: the hook failed --> twice' "$GH/body.md"
  [ "$(grep -c -- '-->' "$GH/body.md")" -eq 2 ]
  board record test-board rotate --run https://example.test/2 --part first
  grep -qx -- '- `open`: the hook failed --> twice' "$GH/body.md"
  board record test-board open --run https://example.test/3
  grep -qx 'No run.' "$GH/body.md"
}

@test "refuses a board or a scope it does not know, and a record with no run" {
  board work no-board merged
  [ "$status" -ne 0 ]
  [[ "$output" == *"no board 'no-board': test-board"* ]]
  board work test-board weekly
  [ "$status" -ne 0 ]
  [[ "$output" == *"test-board has no scope 'weekly': merged, rotate, open, bumps, lines"* ]]
  board record test-board open
  [ "$status" -ne 0 ]
  [[ "$output" == *"record needs --run"* ]]
  [ ! -e "$GH/calls" ]
}

@test "says what gh answered when it fails" {
  GH_FAIL='HTTP 401: Bad credentials' board work test-board merged
  [ "$status" -ne 0 ]
  [[ "$output" == *"gh pr list failed: HTTP 401: Bad credentials"* ]]
}
