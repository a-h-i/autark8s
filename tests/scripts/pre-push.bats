#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/pre-push. Each test runs a copy of the script in a small
# git checkout, with a stub `mise` that records the tree it is asked to check,
# and the hook's lock in the test's own folder.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX TF_PLUGIN_CACHE_DIR ANSIBLE_COLLECTIONS_PATH MISE_TASK_SKIP
  export AUTARK8S_PRE_PUSH_LOCK_DIR=$BATS_TEST_TMPDIR
  lock=$BATS_TEST_TMPDIR/autark8s-pre-push-hook.lock
  # Git reads only the checkout's config: an off switch on this machine doesn't reach the tests.
  export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
  co=$(cd "$BATS_TEST_TMPDIR" && pwd -P)/checkout
  seen=$BATS_TEST_TMPDIR/seen
  mkdir -p "$co/scripts" "$co/autark8s-tools/lib" "$BATS_TEST_TMPDIR/bin"
  cp "$repo/scripts/pre-push" "$co/scripts/"
  cp "$repo/autark8s-tools/lib/lib.sh" "$co/autark8s-tools/lib/"
  git -C "$co" init -q -b main
  git -C "$co" config user.name test
  git -C "$co" config user.email test@example.com
  echo committed >"$co/a.txt"
  git -C "$co" add -A
  git -C "$co" commit -q -m first
  head=$(git -C "$co" rev-parse HEAD)
  # The stub is called as: mise -C <tree> run --affected ... --affected-json ...,
  # or mise -C <tree> run <task> [::: <task>...].
  # With STUB_BLOCK, a FIFO, the check waits until the test writes to it.
  cat >"$BATS_TEST_TMPDIR/bin/mise" <<STUB
#!/bin/sh
case " \$* " in
  *" --affected-json "*)
    if [ -n "\${STUB_AFFECTED_LOG:-}" ]; then
      echo "affected \$*" >> "\$STUB_AFFECTED_LOG"
    fi
    if [ "\${STUB_AFFECTED_STATUS:-0}" -ne 0 ]; then
      exit "\$STUB_AFFECTED_STATUS"
    fi
    if [ -n "\${STUB_AFFECTED_JSON:-}" ]; then
      printf '%s\n' "\$STUB_AFFECTED_JSON"
    else
      printf '%s\n' '{"tasks":[{"name":"check-platform"},{"name":"check-fixture"},{"name":"schema-lint"},{"name":"lint-go"},{"name":"lint-shell"},{"name":"lint-workflows"},{"name":"test"},{"name":"test-go"},{"name":"test-python"}]}'
    fi
    exit 0
    ;;
esac
tree=\$2
echo "tree \$tree" >> "$seen"
(cd "\$tree" && find . -type f | sort) >> "$seen"
cat "\$tree/a.txt" >> "$seen"
[ -z "\${STUB_BLOCK:-}" ] || cat "\$STUB_BLOCK" >/dev/null
echo "providers \$TF_PLUGIN_CACHE_DIR" >> "$seen"
echo "collections \${ANSIBLE_COLLECTIONS_PATH:-its own}, skips \${MISE_TASK_SKIP:-nothing}" >> "$seen"
mkdir -p "\$tree/ansible/collections" && : > "\$tree/ansible/collections/installed-by-a-task"
git -C "\$tree" ls-files --others --exclude-standard | sed 's/^/lists /' >> "$seen"
: > "\$TMPDIR/left-by-a-task"
shift 3
echo "run \$*" >> "$seen"
exit \${STUB_STATUS:-0}
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/mise"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH
}

# A failed test leaves no hook running, nor a check waiting on its FIFO.
teardown() {
  local pid w
  for pid in ${first_pid:-} ${second_pid:-} ${hook_pid:-}; do
    kill "$pid" 2>/dev/null || true
  done
  if [ -p "$BATS_TEST_TMPDIR/block" ]; then
    exec {w}<>"$BATS_TEST_TMPDIR/block"
    exec {w}>&-
  fi
}

push() { printf 'refs/heads/main %s refs/heads/main %s\n' "$1" "$2" | (cd "$co" && "$co/scripts/pre-push"); }
zero=0000000000000000000000000000000000000000

# start_hook <name> [env...]: starts the hook on HEAD in the background, as git would; its pid in last_pid.
start_hook() {
  local name=$1
  shift
  printf 'refs/heads/main %s refs/heads/main %s\n' "$head" "$zero" >"$BATS_TEST_TMPDIR/$name.in"
  env "$@" bash -c 'cd "$1" && exec scripts/pre-push' _ "$co" <"$BATS_TEST_TMPDIR/$name.in" >"$BATS_TEST_TMPDIR/$name.out" 2>&1 3>&- &
  last_pid=$!
}

# wait_for <command...>: true once the command is, within 20 seconds.
wait_for() {
  local _
  for _ in $(seq 200); do
    "$@" && return
    sleep 0.1
  done
  return 1
}

running() { kill -0 "$1" 2>/dev/null; }
needs_flock() { command -v flock >/dev/null || skip "flock is not installed"; }

@test "checks the pushed commit's files, not an uncommitted change or an untracked file" {
  echo changed >"$co/a.txt"
  echo junk >"$co/untracked.txt"
  run push "$head" "$zero"
  [ "$status" -eq 0 ]
  grep -qx committed "$seen"
  grep -qx ./a.txt "$seen"
  if grep -q untracked "$seen"; then
    echo "checked the untracked file"; return 1
  fi
}

@test "the hook checks a commit outside \$HOME, in its own folder" {
  mkdir -p "$BATS_TEST_TMPDIR/home"
  HOME=$BATS_TEST_TMPDIR/home run push "$head" "$zero"
  [ "$status" -eq 0 ]
  grep -qE "^tree .*/$head\$" "$seen"
}

@test "a push from a worktree caches OpenTofu's providers in the main checkout" {
  git -C "$co" worktree add -q "$BATS_TEST_TMPDIR/wt"
  run bash -c 'printf "refs/heads/wt %s refs/heads/wt %s\n" "$1" "$2" | (cd "$3" && scripts/pre-push)' _ "$head" "$zero" "$BATS_TEST_TMPDIR/wt"
  [ "$status" -eq 0 ]
  grep -qx "providers $(cd "$co" && pwd -P)/.cache/tofu-providers" "$seen"
  [ -d "$co/.cache/tofu-providers" ]
}

@test "fails when the checks fail on the pushed commit, and removes what they left in TMPDIR" {
  mkdir "$BATS_TEST_TMPDIR/tmp"
  STUB_STATUS=1 TMPDIR=$BATS_TEST_TMPDIR/tmp run push "$head" "$zero"
  [ "$status" -eq 1 ]
  [ -z "$(ls -A "$BATS_TEST_TMPDIR/tmp")" ]
}

@test "checks nothing when the push only deletes a branch" {
  run push "$zero" "$head"
  [ "$status" -eq 0 ]
  [ ! -e "$seen" ]
}

@test "--install writes the hook, keeps it on a second run, and moves a different hook aside" {
  hook=$co/.git/hooks/pre-push
  echo other >"$hook"
  cd "$co" && "$co/scripts/pre-push" --install
  [ "$(cat "$hook.old")" = other ]
  [ -x "$hook" ]
  grep -q 'scripts/pre-push' "$hook"
  cd "$co" && "$co/scripts/pre-push" --install
  [ "$(cat "$hook.old")" = other ]
}

@test "the copy installs its own Ansible collections, which its checks don't list, and the checkout gets none" {
  echo 'ansible/collections/' >"$co/.gitignore"
  git -C "$co" add -A
  git -C "$co" commit -q -m ignore
  run push "$(git -C "$co" rev-parse HEAD)" "$zero"
  [ "$status" -eq 0 ]
  grep -qx "collections its own, skips nothing" "$seen"
  grep -qx "lists a.txt" "$seen"
  if grep -q "^lists ansible/" "$seen"; then
    echo "listed an ignored file"; return 1
  fi
  [ ! -e "$co/ansible" ]
}

@test "with ANSIBLE_COLLECTIONS_PATH set, the checks use those collections and install none" {
  ANSIBLE_COLLECTIONS_PATH=$BATS_TEST_TMPDIR/elsewhere run push "$head" "$zero"
  [ "$status" -eq 0 ]
  grep -qx "collections $BATS_TEST_TMPDIR/elsewhere, skips ansible-deps" "$seen"
}

@test "a push of three commits is checked once, on the tip's files" {
  for n in 2 3 4; do
    echo "commit $n" >"$co/a.txt"
    git -C "$co" commit -q -am "commit $n"
  done
  tip=$(git -C "$co" rev-parse HEAD)
  run push "$tip" "$head"
  [ "$status" -eq 0 ]
  [ "$(grep -c '^tree ' "$seen")" -eq 1 ]
  grep -qE "^tree .*/$tip\$" "$seen"
  grep -qx 'commit 4' "$seen"
}

@test "two refs with the same tip are checked once, two with different tips each once" {
  git -C "$co" commit -q --allow-empty -m second
  second=$(git -C "$co" rev-parse HEAD)
  printf 'refs/heads/a %s refs/heads/a %s\nrefs/heads/b %s refs/heads/b %s\n' "$head" "$zero" "$head" "$zero" >"$BATS_TEST_TMPDIR/same"
  run bash -c 'cd "$1" && scripts/pre-push <"$2"' _ "$co" "$BATS_TEST_TMPDIR/same"
  [ "$status" -eq 0 ]
  [ "$(grep -c '^tree ' "$seen")" -eq 1 ]
  rm "$seen"
  printf 'refs/heads/a %s refs/heads/a %s\nrefs/heads/b %s refs/heads/b %s\n' "$head" "$zero" "$second" "$zero" >"$BATS_TEST_TMPDIR/two"
  run bash -c 'cd "$1" && scripts/pre-push <"$2"' _ "$co" "$BATS_TEST_TMPDIR/two"
  [ "$status" -eq 0 ]
  [ "$(grep -c '^tree ' "$seen")" -eq 2 ]
  grep -qE "^tree .*/$head\$" "$seen"
  grep -qE "^tree .*/$second\$" "$seen"
}

@test "a second hook on the machine waits for the first, says so, then runs" {
  needs_flock
  mkfifo "$BATS_TEST_TMPDIR/block"
  start_hook first STUB_BLOCK="$BATS_TEST_TMPDIR/block"
  first_pid=$last_pid
  wait_for grep -qs '^tree ' "$seen"
  start_hook second
  second_pid=$last_pid
  wait_for grep -q 'waiting for another pre-push hook' "$BATS_TEST_TMPDIR/second.out"
  [ "$(grep -c '^tree ' "$seen")" -eq 1 ]
  echo go >"$BATS_TEST_TMPDIR/block"
  wait "$first_pid"
  wait "$second_pid"
  [ "$(grep -c '^tree ' "$seen")" -eq 2 ]
  [ "$(grep -c 'waiting for another pre-push hook' "$BATS_TEST_TMPDIR/second.out")" -eq 1 ]
}

@test "a hook started by a push that holds autark8s-pre-push.lock around git push runs" {
  needs_flock
  # As `flock -o /tmp/autark8s-pre-push.lock git push` does: the lock is held, its descriptor closed for git.
  exec {wrapper}<>"$BATS_TEST_TMPDIR/autark8s-pre-push.lock"
  flock -n "$wrapper"
  start_hook hook {wrapper}<&-
  hook_pid=$last_pid
  wait_for bash -c '! kill -0 "$1" 2>/dev/null' _ "$hook_pid" || {
    kill "$hook_pid"
    echo "the hook waited for the push's own lock"
    return 1
  }
  wait "$hook_pid"
  grep -qs '^tree ' "$seen"
}

@test "a killed hook leaves the lock free, also while the checks it started run on" {
  needs_flock
  mkfifo "$BATS_TEST_TMPDIR/block"
  start_hook first STUB_BLOCK="$BATS_TEST_TMPDIR/block"
  first_pid=$last_pid
  wait_for grep -qs '^tree ' "$seen"
  exec {probe}<"$lock"
  run flock -n "$probe"
  [ "$status" -ne 0 ]
  kill -KILL "$first_pid"
  wait "$first_pid" || true
  flock -n "$probe"
  echo go >"$BATS_TEST_TMPDIR/block"
}

@test "autark8s.prePush off skips the hook with one line and exit 0" {
  git -C "$co" config autark8s.prePush off
  run push "$head" "$zero"
  [ "$status" -eq 0 ]
  [ "$output" = "pre-push: skipped: autark8s.prePush is off in the local git config; CI checks the pull request" ]
  [ ! -e "$seen" ]
}

@test "autark8s.prePush on, or unset, runs the hook" {
  run push "$head" "$zero"
  [ "$status" -eq 0 ]
  [ "$(grep -c '^tree ' "$seen")" -eq 1 ]
  git -C "$co" config autark8s.prePush on
  run push "$head" "$zero"
  [ "$status" -eq 0 ]
  [ "$(grep -c '^tree ' "$seen")" -eq 2 ]
}

@test "runs only the affected tasks joined with :::, and names each skipped task" {
  echo changed >"$co/doc.md"
  git -C "$co" add -A
  git -C "$co" commit -q -m doc
  tip=$(git -C "$co" rev-parse HEAD)
  cat >"$BATS_TEST_TMPDIR/bin/mise" <<STUB
#!/bin/sh
case " \$* " in
  *" --affected-json format-* "*)
    echo "fmt \$*" >> "$BATS_TEST_TMPDIR/affected"
    printf '%s\n' '{"tasks":[{"name":"format-markdown"}]}'
    exit 0
    ;;
  *" --affected-json "*)
    echo "affected \$*" >> "$BATS_TEST_TMPDIR/affected"
    printf '%s\n' '{"tasks":[{"name":"check-platform"},{"name":"test"}]}'
    exit 0
    ;;
esac
echo "tree \$2" >> "$seen"
echo "env AUTARK8S_FORMAT_TASKS=\${AUTARK8S_FORMAT_TASKS:-<unset>}" >> "$seen"
shift 3
echo "run \$*" >> "$seen"
exit 0
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/mise"
  run push "$tip" "$head"
  [ "$status" -eq 0 ]
  grep -qx "run check-platform --skip tofu-test --skip ansible-lint --skip talos-validate ::: test" "$seen"
  grep -qx "env AUTARK8S_FORMAT_TASKS=format-markdown" "$seen"
  grep -q -- "--affected-committed --affected-base $head --affected-head $tip" "$BATS_TEST_TMPDIR/affected"
  for task in check-fixture schema-lint lint-go lint-shell lint-workflows test-go test-python; do
    [[ $output == *"pre-push: skipping $task (no source changed since ${head:0:12})"* ]]
  done
  for check in tofu-test ansible-lint talos-validate; do
    [[ $output == *"pre-push: skipping check-platform/$check (no source changed since ${head:0:12})"* ]]
  done
  [[ $output == *"pre-push: check-platform/format running: format-markdown"* ]]
}

@test "keeps slow check-platform checks when their inputs change and skips format when none match" {
  cat >"$BATS_TEST_TMPDIR/bin/mise" <<STUB
#!/bin/sh
case " \$* " in
  *" --affected-json format-* "*)
    printf '%s\n' '{"tasks":[]}'
    exit 0
    ;;
  *" --affected-json "*)
    printf '%s\n' '{"tasks":[{"name":"check-platform"}]}'
    exit 0
    ;;
esac
shift 3
echo "run \$*" >> "$seen"
exit 0
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/mise"

  mkdir -p "$co/tofu/modules/x"
  echo x >"$co/tofu/modules/x/main.tf"
  git -C "$co" add -A
  git -C "$co" commit -q -m tofu
  tip=$(git -C "$co" rev-parse HEAD)
  run push "$tip" "$head"
  [ "$status" -eq 0 ]
  grep -qx "run check-platform --skip ansible-lint --skip format" "$seen"
  [[ $output == *"pre-push: skipping check-platform/format (no formatter input changed since ${head:0:12})"* ]]

  rm -f "$seen"
  git -C "$co" checkout -q "$head"
  mkdir -p "$co/ansible/roles/x"
  echo x >"$co/ansible/roles/x/tasks.yml"
  git -C "$co" add -A
  git -C "$co" commit -q -m ansible
  tip=$(git -C "$co" rev-parse HEAD)
  run push "$tip" "$head"
  [ "$status" -eq 0 ]
  grep -qx "run check-platform --skip tofu-test --skip talos-validate --skip format" "$seen"

  rm -f "$seen"
  git -C "$co" checkout -q "$head"
  mkdir -p "$co/tests/talos"
  echo x >"$co/tests/talos/validate.sh"
  git -C "$co" add -A
  git -C "$co" commit -q -m talos
  tip=$(git -C "$co" rev-parse HEAD)
  run push "$tip" "$head"
  [ "$status" -eq 0 ]
  grep -qx "run check-platform --skip tofu-test --skip ansible-lint --skip format" "$seen"
}

@test "runs all formatters when a formatter config changes or format-* affected fails" {
  cat >"$BATS_TEST_TMPDIR/bin/mise" <<STUB
#!/bin/sh
case " \$* " in
  *" --affected-json format-* "*)
    exit \${STUB_FORMAT_STATUS:-0}
    ;;
  *" --affected-json "*)
    printf '%s\n' '{"tasks":[{"name":"check-platform"}]}'
    exit 0
    ;;
esac
echo "env AUTARK8S_FORMAT_TASKS=\${AUTARK8S_FORMAT_TASKS:-<unset>}" >> "$seen"
shift 3
echo "run \$*" >> "$seen"
exit 0
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/mise"

  echo x >"$co/.editorconfig"
  git -C "$co" add -A
  git -C "$co" commit -q -m editorconfig
  tip=$(git -C "$co" rev-parse HEAD)
  run push "$tip" "$head"
  [ "$status" -eq 0 ]
  grep -qx "env AUTARK8S_FORMAT_TASKS=<unset>" "$seen"
  grep -qx "run check-platform --skip tofu-test --skip ansible-lint --skip talos-validate" "$seen"

  rm -f "$seen"
  git -C "$co" checkout -q "$head"
  echo x >"$co/doc.md"
  git -C "$co" add -A
  git -C "$co" commit -q -m doc
  tip=$(git -C "$co" rev-parse HEAD)
  STUB_FORMAT_STATUS=1 run push "$tip" "$head"
  [ "$status" -eq 0 ]
  grep -qx "env AUTARK8S_FORMAT_TASKS=<unset>" "$seen"
  grep -qx "run check-platform --skip tofu-test --skip ansible-lint --skip talos-validate" "$seen"
}

@test "runs all tasks as pre-push when a global trigger file changed" {
  for file in mise.toml mise.lock autark8s-tools/mise.toml scripts/pre-push autark8s-tools/lib/lib.sh; do
    git -C "$co" checkout -q "$head"
    git -C "$co" branch -f main "$head"
    mkdir -p "$co/$(dirname "$file")"
    echo '# x' >>"$co/$file"
    git -C "$co" add -A
    git -C "$co" commit -q -m "touch $file"
    tip=$(git -C "$co" rev-parse HEAD)
    rm -f "$seen" "$BATS_TEST_TMPDIR/affected"
    STUB_AFFECTED_LOG="$BATS_TEST_TMPDIR/affected" \
      STUB_AFFECTED_JSON='{"tasks":[]}' \
      run push "$tip" "$head"
    [ "$status" -eq 0 ]
    grep -qx "run pre-push" "$seen"
    [ ! -e "$BATS_TEST_TMPDIR/affected" ]
    [[ $output == *"pre-push: running all checks ("* ]]
  done
}

@test "a new branch diffs from the merge base with main" {
  git -C "$co" checkout -q -b topic
  echo first >"$co/first.md"
  git -C "$co" add -A
  git -C "$co" commit -q -m first
  echo second >"$co/second.md"
  git -C "$co" add -A
  git -C "$co" commit -q -m second
  tip=$(git -C "$co" rev-parse HEAD)
  STUB_AFFECTED_LOG="$BATS_TEST_TMPDIR/affected" \
    STUB_AFFECTED_JSON='{"tasks":[{"name":"check-platform"}]}' \
    run bash -c 'printf "refs/heads/topic %s refs/heads/topic %s\n" "$1" "$2" | (cd "$3" && "$3/scripts/pre-push")' _ "$tip" "$zero" "$co"
  [ "$status" -eq 0 ]
  grep -q -- "--affected-base $head --affected-head $tip" "$BATS_TEST_TMPDIR/affected"
  grep -qx "run check-platform --skip tofu-test --skip ansible-lint --skip talos-validate --skip format" "$seen"
}

@test "falls back to all tasks when remote commit is not an ancestor, or when mise --affected fails" {
  git -C "$co" commit -q --allow-empty -m other
  other=$(git -C "$co" rev-parse HEAD)
  git -C "$co" checkout -q "$head"
  git -C "$co" commit -q --allow-empty -m tip
  tip=$(git -C "$co" rev-parse HEAD)
  STUB_AFFECTED_JSON='{"tasks":[]}' run push "$tip" "$other"
  [ "$status" -eq 0 ]
  grep -qx "run pre-push" "$seen"
  [[ $output == *"pre-push: running all checks (remote commit ${other:0:12} is not an ancestor"* ]]

  rm -f "$seen"
  STUB_AFFECTED_STATUS=1 run push "$tip" "$head"
  [ "$status" -eq 0 ]
  grep -qx "run pre-push" "$seen"
  [[ $output == *"pre-push: running all checks (mise --affected failed"* ]]

  rm -f "$seen"
  STUB_AFFECTED_JSON='not json' run push "$tip" "$head"
  [ "$status" -eq 0 ]
  grep -qx "run pre-push" "$seen"
  [[ $output == *"pre-push: running all checks (can't parse mise --affected output)"* ]]
}

@test "uncommitted edit to mise.toml in checkout forces all tasks" {
  git -C "$co" commit -q --allow-empty -m second
  tip=$(git -C "$co" rev-parse HEAD)
  echo '[tasks.x]' >"$co/mise.toml"
  STUB_AFFECTED_JSON='{"tasks":[]}' run push "$tip" "$head"
  [ "$status" -eq 0 ]
  grep -qx "run pre-push" "$seen"
  [[ $output == *"pre-push: running all checks (mise.toml in checkout differs from ${tip:0:12})"* ]]
}

@test "multiple refs with the same tip run the union of their affected tasks" {
  git -C "$co" commit -q --allow-empty -m second
  second=$(git -C "$co" rev-parse HEAD)
  git -C "$co" commit -q --allow-empty -m third
  third=$(git -C "$co" rev-parse HEAD)
  printf 'refs/heads/a %s refs/heads/a %s\nrefs/heads/b %s refs/heads/b %s\n' "$third" "$head" "$third" "$second" >"$BATS_TEST_TMPDIR/union"
  cat >"$BATS_TEST_TMPDIR/bin/mise" <<STUB
#!/bin/sh
case " \$* " in
  *" --affected-json "*)
    case " \$* " in
      *" $head "*) printf '%s\n' '{"tasks":[{"name":"test-go"}]}' ;;
      *" $second "*) printf '%s\n' '{"tasks":[{"name":"test-python"}]}' ;;
    esac
    exit 0
    ;;
esac
echo "tree \$2" >> "$seen"
shift 3
echo "run \$*" >> "$seen"
exit 0
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/mise"
  run bash -c 'cd "$1" && scripts/pre-push <"$2"' _ "$co" "$BATS_TEST_TMPDIR/union"
  [ "$status" -eq 0 ]
  [ "$(grep -c '^tree ' "$seen")" -eq 1 ]
  grep -qx "run test-go ::: test-python" "$seen"
}

@test "skips archiving and running mise when no task is affected" {
  STUB_AFFECTED_JSON='{"tasks":[]}' run push "$head" "$zero"
  [ "$status" -eq 0 ]
  [ ! -e "$seen" ]
  [[ $output == *"pre-push: nothing to check for commit ${head:0:12}"* ]]
}

@test "new branch with no origin/main or main runs all tasks" {
  git -C "$co" checkout -q -b orphan-base
  git -C "$co" branch -D main
  tip=$(git -C "$co" rev-parse HEAD)
  STUB_AFFECTED_JSON='{"tasks":[]}' run bash -c 'printf "refs/heads/orphan-base %s refs/heads/orphan-base %s\n" "$1" "$2" | (cd "$3" && "$3/scripts/pre-push")' _ "$tip" "$zero" "$co"
  [ "$status" -eq 0 ]
  grep -qx "run pre-push" "$seen"
  [[ $output == *"pre-push: running all checks (no base branch"* ]]
}
