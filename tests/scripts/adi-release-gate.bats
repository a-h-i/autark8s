#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/adi-release-gate, in a git repo whose origin/main holds the bridge's and a driver's modules, and
# notes for the bridge's v0.1.0 and v0.1.2 and the driver's v0.1.0. A stub
# `gh` answers `gh run list` from the runs the test records with `run_of`, newest last, filtered and shaped as gh does.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX GITHUB_SHA GITHUB_ACTIONS
  mkdir -p "$BATS_TEST_TMPDIR/bin"
  export RUNS=$BATS_TEST_TMPDIR/runs.jsonl
  : >"$RUNS"
  cat >"$BATS_TEST_TMPDIR/bin/gh" <<'STUB'
#!/usr/bin/env bash
[[ $1 == run && $2 == list ]] || { echo "unknown command \"$1 $2\" for \"gh\"" >&2; exit 1; }
shift 2
filter='reverse' limit=20 fields= jq_expr=
while (($#)); do
  case $1 in
    --commit) filter+=" | map(select(.headSha == \"$2\"))" ;;
    --branch) filter+=" | map(select(.headBranch == \"$2\"))" ;;
    --workflow) filter+=" | map(select(.workflowName == \"${2%.yaml}\"))" ;;
    --limit) limit=$2 ;;
    --json) fields=$2 ;;
    --jq) jq_expr=$2 ;;
    *) echo "unknown flag: $1" >&2; exit 1 ;;
  esac
  shift 2
done
out=$(jq -s --arg fields "$fields" \
  "$filter | .[:$limit] | map(with_entries(select(.key as \$k | \$fields | split(\",\") | index(\$k))))" "$RUNS")
if [[ -n $jq_expr ]]; then jq -r "$jq_expr" <<<"$out"; else echo "$out"; fi
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/gh"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH

  git init --quiet --initial-branch=main "$BATS_TEST_TMPDIR/work"
  cd "$BATS_TEST_TMPDIR/work" || return 1
  git config user.email test@example.com
  git config user.name test
  mkdir -p adi/bridge adi/drivers/rfc2136
  touch adi/bridge/go.mod adi/drivers/rfc2136/go.mod
  mkdir -p docs/releases/adi/bridge docs/releases/adi/drivers/rfc2136
  touch docs/releases/adi/bridge/v0.1.0.md docs/releases/adi/bridge/v0.1.2.md docs/releases/adi/drivers/rfc2136/v0.1.0.md
  git add adi docs
  git commit --quiet -m base
  base=$(git rev-parse HEAD)
  git commit --quiet --allow-empty -m "main after the base"
  main_tip=$(git rev-parse HEAD)
  git switch --quiet -c other "$base"
  git commit --quiet --allow-empty -m "on no line"
  stray=$(git rev-parse HEAD)
  git update-ref refs/remotes/origin/main "$main_tip"
}

# run_of <workflow> <branch> <sha> <event> <conclusion> [status]: records a run, completed unless a status is given,
# newer than those before it.
run_of() {
  local id
  id=$(($(wc -l <"$RUNS") + 100))
  jq -nc --arg w "$1" --arg b "$2" --arg s "$3" --arg e "$4" --arg c "$5" --arg st "${6:-completed}" --argjson id "$id" \
    '{databaseId: $id, workflowName: $w, headBranch: $b, headSha: $s, event: $e, status: $st, conclusion: $c}' >>"$RUNS"
}

@test "a driver's tag whose live test passed on its push prints its part, version and image" {
  bats_require_minimum_version 1.5.0
  git tag adi/drivers/rfc2136/v0.1.0 "$main_tip"
  run_of adi-live-rfc2136 main "$main_tip" push success
  run --separate-stderr "$repo/scripts/adi-release-gate" adi/drivers/rfc2136/v0.1.0
  [ "$status" -eq 0 ]
  [ "$output" = "part=drivers/rfc2136
version=0.1.0
image=adi-driver-rfc2136
title=autark8s-dns-rfc2136 v0.1.0
notes=docs/releases/adi/drivers/rfc2136/v0.1.0.md" ]
}

@test "the bridge's tag counts a run of adi-live-bridge started by hand" {
  bats_require_minimum_version 1.5.0
  git tag adi/bridge/v0.1.2 "$main_tip"
  run_of adi-live-bridge main "$main_tip" workflow_dispatch success
  run --separate-stderr "$repo/scripts/adi-release-gate" adi/bridge/v0.1.2
  [ "$status" -eq 0 ]
  [ "$output" = "part=bridge
version=0.1.2
image=adi-bridge
title=adi-bridge v0.1.2
notes=docs/releases/adi/bridge/v0.1.2.md" ]
}

@test "the newest run on the commit decides" {
  git tag adi/bridge/v0.1.0 "$main_tip"
  run_of adi-live-bridge main "$main_tip" push success
  run_of adi-live-bridge main "$main_tip" workflow_dispatch failure
  run "$repo/scripts/adi-release-gate" adi/bridge/v0.1.0
  [ "$status" -eq 1 ]
  [[ $output == *"the newest run of adi-live-bridge on $main_tip is run 101 (workflow_dispatch): completed failure"* ]]
}

@test "another part's run, a pull request's run or a run on the parent does not count" {
  git tag adi/drivers/rfc2136/v0.1.0 "$main_tip"
  run_of adi-live-bridge main "$main_tip" push success
  run_of adi-live-rfc2136 a-branch "$main_tip" pull_request success
  run_of adi-live-rfc2136 main "$base" push success
  run "$repo/scripts/adi-release-gate" adi/drivers/rfc2136/v0.1.0
  [ "$status" -eq 1 ]
  [[ $output == *"no run of adi-live-rfc2136 on $main_tip; with main at $main_tip, start it: gh workflow run adi-live-rfc2136.yaml --ref main"* ]]
}

@test "a run in progress fails it" {
  git tag adi/drivers/rfc2136/v0.1.0 "$main_tip"
  run_of adi-live-rfc2136 main "$main_tip" push "" in_progress
  run "$repo/scripts/adi-release-gate" adi/drivers/rfc2136/v0.1.0
  [ "$status" -eq 1 ]
  [[ $output == *"run 100 (push): in_progress "* ]]
}

@test "a commit off main fails it" {
  git tag adi/bridge/v0.1.0 "$stray"
  run_of adi-live-bridge main "$stray" workflow_dispatch success
  run "$repo/scripts/adi-release-gate" adi/bridge/v0.1.0
  [ "$status" -eq 1 ]
  [[ $output == *"adi/bridge/v0.1.0 ($stray) is not on main"* ]]
}

@test "a tag that names no part, or no version, is refused" {
  for tag in adi/v1.0.0 adi/sdk/v1.0.0 adi/drivers/rfc2136/v1.0 adi/drivers/rfc2136/v1.0.0-rc.1 v1.0.0; do
    git tag "$tag" "$main_tip"
    run "$repo/scripts/adi-release-gate" "$tag"
    [ "$status" -eq 1 ]
    [[ $output == *"$tag is not adi/bridge/vX.Y.Z or adi/drivers/<driver>/vX.Y.Z"* ]]
  done
}

@test "a driver that the tag's commit does not hold is refused" {
  git tag adi/drivers/nope/v1.0.0 "$main_tip"
  run "$repo/scripts/adi-release-gate" adi/drivers/nope/v1.0.0
  [ "$status" -eq 1 ]
  [[ $output == *"has no adi/drivers/nope/go.mod"* ]]
}

@test "a run on another commit than the tag's is refused" {
  git tag adi/bridge/v0.1.0 "$main_tip"
  GITHUB_SHA=$base run "$repo/scripts/adi-release-gate" adi/bridge/v0.1.0
  [ "$status" -eq 1 ]
  [[ $output == *"this run is on $base, not on adi/bridge/v0.1.0"* ]]
}

@test "a tag whose part has no notes for its version is refused" {
  git tag adi/drivers/rfc2136/v0.2.0 "$main_tip"
  run_of adi-live-rfc2136 main "$main_tip" push success
  run "$repo/scripts/adi-release-gate" adi/drivers/rfc2136/v0.2.0
  [ "$status" -eq 1 ]
  [[ $output == *"has no docs/releases/adi/drivers/rfc2136/v0.2.0.md; write it with scripts/prepare-adi-release adi/drivers/rfc2136/v0.2.0"* ]]
}

@test "notes committed after the tag, not in the tag's commit, are refused" {
  git switch --quiet main
  git tag adi/drivers/rfc2136/v0.2.0 "$main_tip"
  touch docs/releases/adi/drivers/rfc2136/v0.2.0.md
  git add docs
  git commit --quiet -m "notes after the tag"
  run_of adi-live-rfc2136 main "$main_tip" push success
  run "$repo/scripts/adi-release-gate" adi/drivers/rfc2136/v0.2.0
  [ "$status" -eq 1 ]
  [[ $output == *"has no docs/releases/adi/drivers/rfc2136/v0.2.0.md"* ]]
}

@test "notes that are a link, not a plain file, are refused" {
  git switch --quiet main
  ln -s /proc/self/environ docs/releases/adi/drivers/rfc2136/v0.2.0.md
  git add docs
  git commit --quiet -m "a link for notes"
  git tag adi/drivers/rfc2136/v0.2.0
  run_of adi-live-rfc2136 main "$(git rev-parse HEAD)" push success
  git update-ref refs/remotes/origin/main HEAD
  run "$repo/scripts/adi-release-gate" adi/drivers/rfc2136/v0.2.0
  [ "$status" -eq 1 ]
  [[ $output == *"has docs/releases/adi/drivers/rfc2136/v0.2.0.md as mode 120000, not a plain file"* ]]
}
