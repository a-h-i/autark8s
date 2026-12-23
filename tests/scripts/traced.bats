#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/traced, scripts/test-capabilities and the pre-push hook on cached file tasks. Each test builds
# a small project of its own, with a real mise, a real strace and a task cache in the test's folder.

bats_require_minimum_version 1.5.0

setup() {
  command -v mise >/dev/null || skip "mise is not installed"
  command -v strace >/dev/null || skip "strace is not installed"
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  unset CI MISE_TASK_SKIP MISE_TASK_CACHE TRACED TRACED_WRITE GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX
  export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
  co=$(cd "$BATS_TEST_TMPDIR" && pwd -P)/checkout
  mkdir -p "$co/scripts/lib" "$co/mise-tasks/tests/a" "$co/data"
  cp "$repo/scripts/traced" "$repo/scripts/test-capabilities" "$repo/scripts/pre-push" "$co/scripts/"
  cp "$repo/scripts/check-test-modes" "$repo/scripts/check-stored" "$co/scripts/"
  cp "$repo/scripts/lib/lib.sh" "$co/scripts/lib/"
  cd "$co" || return
  export MISE_TRUSTED_CONFIG_PATHS=$co MISE_TASK_CACHE_DIR=$BATS_TEST_TMPDIR/cache
  export MISE_OFFLINE=true MISE_AUTO_INSTALL=false MISE_NO_HOOKS=1
  # As the nightly run; a test of an ordinary run unsets it.
  export TRACED=1
  export AUTARK8S_PRE_PUSH_LOCK_DIR=$BATS_TEST_TMPDIR
  cat >mise.toml <<'EOF'
[settings]
experimental = true

[tasks.pre-push]
depends = ["tests:a:one"]
EOF
  echo '.cache/' >.gitignore
  echo one >data/one
  git init -q -b work
}

# task <sources, as TOML strings> <body>: writes the task tests:a:one.
task() {
  cat >mise-tasks/tests/a/one <<EOF
#!/usr/bin/env -S scripts/traced bash
#MISE sources=["scripts/traced", $1]
#MISE outputs=[]
#MISE cache={enabled=true, command_inputs=["scripts/test-capabilities"]}
$2
EOF
  chmod +x mise-tasks/tests/a/one
}

one() { run mise run tests:a:one; }
ran() { [[ $output != *"skipping"* && $output != *"restored"* ]]; }
replayed() { [[ $output == *"skipping"* || $output == *"restored"* ]]; }

@test "a read the sources don't list fails, names the file, and stores no pass" {
  echo two >data/two
  task '"data/one"' 'cat data/one data/two'
  one
  [ "$status" -ne 0 ]
  [[ $output == *"opened: data/two"* ]]
  [[ $output == *"TRACED_WRITE=1 mise run -f tests:a:one"* ]]
  one
  [ "$status" -ne 0 ]
  ran
}

@test "TRACED_WRITE adds what is missing, and the next pass is replayed until a listed file changes" {
  echo two >data/two
  task '"data/one"' 'cat data/one data/two'
  TRACED_WRITE=1 one
  [ "$status" -ne 0 ]
  one
  [ "$status" -eq 0 ]
  one
  [ "$status" -eq 0 ]
  replayed
  echo changed >data/two
  one
  [ "$status" -eq 0 ]
  ran
  [[ $output == *changed* ]]
}

@test "a failing test keeps its exit status and runs again" {
  task '"data/one"' 'cat data/one; exit 3'
  one
  [ "$status" -eq 3 ]
  one
  [ "$status" -eq 3 ]
  ran
}

@test "a listed folder needs a glob that takes a new file at any depth" {
  task '"data/one", "data/*"' 'ls data >/dev/null'
  one
  [ "$status" -ne 0 ]
  [[ $output == *"listed: data"* ]]
  task '"data/**"' 'ls data >/dev/null'
  one
  [ "$status" -eq 0 ]
  echo new >data/new
  one
  [ "$status" -eq 0 ]
  ran
}

@test "a glob that takes some names of a listed folder doesn't cover it" {
  task '"data/one", "data/*-*", "data/*-*/**"' '[[ $(ls data) != *bad* ]]'
  one
  [ "$status" -ne 0 ]
  [[ $output == *"listed: data"* ]]
}

@test "a folder under a recursive glob's ancestor is covered" {
  mkdir data/sub
  echo two >data/sub/two
  task '"data/one", "data/*/**"' 'ls data/sub >/dev/null'
  one
  [ "$status" -eq 0 ]
}

@test "the listed root needs a source that takes any name at it" {
  task '"data/**", "t*"' 'ls . >/dev/null'
  one
  [ "$status" -ne 0 ]
  [[ $output == *"listed: ."* ]]
}

@test "a file looked for and absent is on the list, and its appearance runs the test again" {
  task '"data/one"' 'test ! -e go.work'
  one
  [ "$status" -ne 0 ]
  [[ $output == *"looked for: go.work"* ]]
  task '"go.work"' 'test ! -e go.work'
  one
  [ "$status" -eq 0 ]
  : >go.work
  one
  [ "$status" -ne 0 ]
  ran
}

@test "a read through a symlink from outside the repository is held" {
  echo two >data/two
  ln -s "$co/data/two" "$BATS_TEST_TMPDIR/link"
  task '"data/one"' "cat $BATS_TEST_TMPDIR/link"
  one
  [ "$status" -ne 0 ]
  [[ $output == *"opened: data/two"* ]]
}

@test "what git ignores is not held, and the index's state changes nothing" {
  mkdir .cache
  echo junk >.cache/junk
  task '"data/one"' 'cat data/one .cache/junk'
  one
  [ "$status" -eq 0 ]
  git add -A
  # A run with the cache off, as the nightly is, is traced all the same.
  MISE_TASK_CACHE=off one
  [ "$status" -eq 0 ]
}

@test "a git that can't say what is ignored fails the test" {
  task '"data/one"' 'cat data/one'
  # scripts/test-capabilities asks git too, and would fail the run before traced does.
  sed -i 's/, command_inputs=\[[^]]*\]//' mise-tasks/tests/a/one
  rm -rf .git
  GIT_CEILING_DIRECTORIES=$BATS_TEST_TMPDIR one
  [ "$status" -ne 0 ]
  [[ $output == *"git can't say what it ignores"* ]]
}

# fake_strace <body>: a strace of the test's, first on PATH.
fake_strace() {
  mkdir -p "$BATS_TEST_TMPDIR/fake"
  printf '#!/bin/sh\nwhile [ "$1" != -o ]; do shift; done\nlog=$2\n%s\n' "$1" >"$BATS_TEST_TMPDIR/fake/strace"
  chmod +x "$BATS_TEST_TMPDIR/fake/strace"
}

@test "a strace that fails to start, or writes no readable trace, never passes" {
  task '"data/one"' 'cat data/one'
  local body
  for body in 'exit 1' 'exit 0' 'echo garbage >"$log"; exit 0' ': >"$log"; exit 0'; do
    fake_strace "$body"
    PATH=$BATS_TEST_TMPDIR/fake:$PATH one
    [ "$status" -ne 0 ] || {
      echo "passed with a strace that does: $body"
      return 1
    }
    [[ $output == *"not proven"* ]]
  done
}

@test "a call of a thread that died before strace could read it doesn't fail the test" {
  task '"data/one"' 'cat data/one'
  fake_strace 'printf "1 execve(\"/bin/sh\", [], []) = 0\n2 ???()                           = ?\n3 ???( <unfinished ...>\n3 <... ??? resumed>)              = ?\n1 +++ exited with 0 +++\n" >"$log"'
  PATH=$BATS_TEST_TMPDIR/fake:$PATH one
  [ "$status" -eq 0 ]
}

# dying_strace <times>: a strace that dies that many times, its trace cut short, then traces a command that passes.
dying_strace() {
  fake_strace 'echo run >>"'"$BATS_TEST_TMPDIR"'/runs"
printf "1 execve(\"/bin/sh\", [], []) = 0\n" >"$log"
[ "$(wc -l <"'"$BATS_TEST_TMPDIR"'/runs")" -gt '"$1"' ] || exit 1
printf "1 +++ exited with 0 +++\n" >>"$log"'
}

runs() { wc -l <"$BATS_TEST_TMPDIR/runs" | tr -d ' '; }

@test "a path on the shared list needs no source, and its appearance and change run the test again" {
  task '"data/one"' 'cat setup_suite.bash 2>/dev/null; cat data/one'
  one
  [ "$status" -eq 0 ]
  one
  replayed
  echo first >setup_suite.bash
  one
  [ "$status" -eq 0 ]
  ran
  [[ $output == *first* ]]
  echo second >setup_suite.bash
  one
  [ "$status" -eq 0 ]
  ran
  [[ $output == *second* ]]
}

@test "a task whose key lacks the shared list lists its paths itself" {
  task '"data/one"' 'cat setup_suite.bash 2>/dev/null; cat data/one'
  sed -i 's/, command_inputs=\["scripts\/test-capabilities"\]//' mise-tasks/tests/a/one
  one
  [ "$status" -ne 0 ]
  [[ $output == *"looked for: setup_suite.bash"* ]]
}

@test "a test whose strace dies runs once more, says so, and the second result counts" {
  task '"data/one"' 'cat data/one'
  dying_strace 1
  PATH=$BATS_TEST_TMPDIR/fake:$PATH one
  [ "$status" -eq 0 ]
  [ "$(runs)" -eq 2 ]
  [ "$(grep -c 'strace died' <<<"$output")" -eq 1 ]
}

@test "a second death of strace fails the test" {
  task '"data/one"' 'cat data/one'
  dying_strace 2
  PATH=$BATS_TEST_TMPDIR/fake:$PATH one
  [ "$status" -ne 0 ]
  [ "$(runs)" -eq 2 ]
  [[ $output == *"not proven"* ]]
}

@test "a test that fails while strace works is not run again" {
  task '"data/one"' 'echo run >>"'"$BATS_TEST_TMPDIR"'/runs"; cat data/one; exit 3'
  one
  [ "$status" -eq 3 ]
  [ "$(runs)" -eq 1 ]
}

# tools_without <name...>: a PATH of the tools a task needs, the named ones left out.
tools_without() {
  local bin=$BATS_TEST_TMPDIR/bin tool name
  mkdir -p "$bin"
  for tool in bash cat dirname env git id mise python3 sh sort strace uname unshare; do
    for name; do
      [[ $tool != "$name" ]] || continue 2
    done
    ln -sf "$(command -v "$tool")" "$bin/"
  done
  echo "$bin"
}

@test "an ordinary run needs no strace, and traces nothing: a short list passes, and a traced run of it fails" {
  echo two >data/two
  task '"data/one"' 'cat data/one data/two'
  bin=$(tools_without strace)
  TRACED='' PATH=$bin one
  [ "$status" -eq 0 ]
  TRACED='' PATH=$bin one
  replayed
  PATH=$bin run mise run -f tests:a:one
  [ "$status" -ne 0 ]
  [[ $output == *"strace is missing"* ]]
  run mise run -f tests:a:one
  [ "$status" -ne 0 ]
  [[ $output == *"opened: data/two"* ]]
}

@test "a pass from a machine without something a test skips for is not replayed where it is there" {
  task '"data/one"' 'cat data/one'
  local bin
  bin=$(tools_without)
  PATH=$bin one
  [ "$status" -eq 0 ]
  printf '#!/bin/sh\n' >"$bin/xorriso"
  chmod +x "$bin/xorriso"
  PATH=$bin one
  [ "$status" -eq 0 ]
  ran
}

@test "a task that doesn't depend on build:cli finds no autark8s" {
  mkdir "$BATS_TEST_TMPDIR/installed"
  printf '#!/bin/sh\necho installed\n' >"$BATS_TEST_TMPDIR/installed/autark8s"
  chmod +x "$BATS_TEST_TMPDIR/installed/autark8s"
  task '"data/one"' 'autark8s'
  PATH=$BATS_TEST_TMPDIR/installed:$PATH run -127 mise run tests:a:one
  [[ $output == *'depends=["build:cli"]'* ]]
}

@test "a comment in mise.toml leaves a pass replayed" {
  task '"data/one"' 'cat data/one'
  one
  [ "$status" -eq 0 ]
  echo '# a comment' >>mise.toml
  one
  [ "$status" -eq 0 ]
  replayed
}

@test "a dependency whose list is short leaves no output, so a dependent that runs on can't pass" {
  mkdir -p mise-tasks/build
  cat >mise-tasks/build/cli <<'EOF'
#!/usr/bin/env -S scripts/traced bash
#MISE sources=["scripts/traced"]
#MISE outputs=[".cache/bin/autark8s"]
#MISE cache={enabled=true}
mkdir -p .cache/bin
printf '#!/bin/sh\necho built\n' >.cache/bin/autark8s
chmod +x .cache/bin/autark8s
cat data/one >/dev/null
EOF
  chmod +x mise-tasks/build/cli
  cat >mise-tasks/tests/a/one <<'EOF'
#!/usr/bin/env -S scripts/traced bash
#MISE depends=["build:cli"]
#MISE sources=["scripts/traced"]
#MISE outputs=[]
#MISE cache={enabled=true}
autark8s
EOF
  chmod +x mise-tasks/tests/a/one
  run mise run --continue-on-error tests:a:one
  [ "$status" -ne 0 ]
  [ ! -e .cache/bin/autark8s ]
  [[ $output == *"build:cli left no .cache/bin/autark8s"* ]]
}

# dependency: writes the file task dep, whose output the task tests:a:one reads, and makes that task depend on it.
dependency() {
  cat >mise-tasks/dep <<'EOF'
#!/usr/bin/env bash
#MISE sources=["data/one"]
#MISE outputs=["out"]
#MISE cache={enabled=true}
cp data/one out
EOF
  chmod +x mise-tasks/dep
  echo out >>.gitignore
  task '"data/one"' 'echo it-ran'
  sed -i '1a #MISE depends=["dep"]' mise-tasks/tests/a/one
}

@test "a dependency the caller skips leaves the test to run, and nothing is stored or replayed" {
  dependency
  MISE_TASK_SKIP=dep one
  [ "$status" -eq 0 ]
  [[ $output == *it-ran* ]]
  one
  [ "$status" -eq 0 ]
  ran
  one
  replayed
  # mise says it skips the dependency; a replayed test would say so of the test.
  MISE_TASK_SKIP=dep one
  [ "$status" -eq 0 ]
  [[ $output != *"[tests:a:one] sources up-to-date"* && $output != *"[tests:a:one] restored"* ]]
}

@test "a skipped build:cli leaves no autark8s, though the machine has one" {
  mkdir -p mise-tasks/build "$BATS_TEST_TMPDIR/installed"
  printf '#!/usr/bin/env bash\n#MISE outputs=[".cache/bin/autark8s"]\ntrue\n' >mise-tasks/build/cli
  printf '#!/bin/sh\necho installed\n' >"$BATS_TEST_TMPDIR/installed/autark8s"
  chmod +x mise-tasks/build/cli "$BATS_TEST_TMPDIR/installed/autark8s"
  task '"data/one"' 'autark8s'
  sed -i '1a #MISE depends=["build:cli"]' mise-tasks/tests/a/one
  MISE_TASK_SKIP=build:cli PATH=$BATS_TEST_TMPDIR/installed:$PATH run -127 mise run tests:a:one
  [[ $output == *"this task has no CLI"* ]]
}

# push: runs the pre-push hook on a commit of the checkout's files, as for a new branch with no base.
push() {
  git add -A
  git -c user.name=test -c user.email=test@example.com commit -qm commit
  printf 'refs/heads/work %s refs/heads/work %s\n' "$(git rev-parse HEAD)" 0000000000000000000000000000000000000000 \
    | scripts/pre-push
}

@test "the hook's copy, traced, whose index is empty, catches a short list and stores no pass" {
  echo two >data/two
  task '"data/one"' 'cat data/one data/two'
  run push
  [ "$status" -ne 0 ]
  [[ $output == *"opened: data/two"* ]]
  one
  [ "$status" -ne 0 ]
  ran
}

@test "the hook fails, before any task runs, on a test file that isn't executable" {
  task '"data/one"' 'echo it-ran'
  cp mise-tasks/tests/a/one mise-tasks/tests/a/two
  chmod -x mise-tasks/tests/a/two
  run push
  [ "$status" -ne 0 ]
  [[ $output == *"mise-tasks/tests/a/two: not executable"* && $output != *it-ran* ]]
}

@test "a script a test runs that loses its execute bit runs the test again" {
  printf '#!/bin/sh\necho from-the-script\n' >data/run.sh
  chmod +x data/run.sh
  git add data/run.sh
  task '"data/run.sh"' 'data/run.sh'
  one
  [ "$status" -eq 0 ]
  one
  replayed
  chmod -x data/run.sh
  one
  [ "$status" -ne 0 ]
  ran
}

# warned <task file body>: runs the task tests:a:one with that body into run.log, in colour as on CI.
warned() {
  printf '#!/usr/bin/env bash\n#MISE sources=["data/one"]\n#MISE outputs=[]\n#MISE cache={enabled=true}\n%s\n' "$1" >mise-tasks/tests/a/one
  chmod +x mise-tasks/tests/a/one
  FORCE_COLOR=1 CLICOLOR_FORCE=1 mise run tests:a:one >run.log 2>&1
}

@test "a pass mise did not store fails the check, by mise's own warnings" {
  warned 'sleep 1; echo more >>data/one'
  run scripts/check-stored run.log
  [ "$status" -eq 1 ]
  [[ $output == *"changed while the task ran; not caching"* ]]
  : >"$BATS_TEST_TMPDIR/not-a-folder"
  MISE_TASK_CACHE_DIR=$BATS_TEST_TMPDIR/not-a-folder warned true
  run scripts/check-stored run.log
  [ "$status" -eq 1 ]
  [[ $output == *"artifact cache write failed"* ]]
}

@test "a task that prints mise's words doesn't fail the check" {
  warned 'echo "mise WARN  task tests:a:one: x changed while the task ran; not caching"'
  # As CI runs them: beside another task, so that each line of a task's output starts with its name.
  cp mise-tasks/tests/a/one mise-tasks/tests/a/two
  FORCE_COLOR=1 CLICOLOR_FORCE=1 mise run -j 4 tests:a:one ::: tests:a:two >run.log 2>&1
  grep -q 'mise WARN' run.log
  run scripts/check-stored run.log
  [ "$status" -eq 0 ]
}

@test "the hook replays a pass stored in the checkout" {
  task '"data/one"' 'cat data/one'
  one
  [ "$status" -eq 0 ]
  run push
  [ "$status" -eq 0 ]
  replayed
}

@test "a dependency's output is found in the folder the dependency runs in" {
  printf '\n[tasks.packages]\ndir = "vendor"\noutputs = ["installed"]\nsources = ["list"]\nrun = "mkdir -p installed"\n' >>mise.toml
  mkdir vendor
  touch vendor/list
  task '"data/one"' 'cat data/one'
  sed -i '/MISE outputs/a #MISE depends=["packages"]' mise-tasks/tests/a/one
  one
  [ "$status" -eq 0 ]
}

# bats_task <sources> <bats file body>: writes the task tests:a:one as a file of bats tests.
bats_task() {
  # By its folder: on PATH bats may be a mise shim, which needs a tool config.
  cat >mise-tasks/tests/a/one <<EOF
#!/usr/bin/env -S scripts/traced $BATS_ROOT/bin/bats
#MISE sources=["scripts/traced", $1]
#MISE outputs=[".cache/test-notes/a-one"]
#MISE output="summary"
#MISE cache={enabled=true, command_inputs=["scripts/test-capabilities"]}
$2
EOF
  chmod +x mise-tasks/tests/a/one
}

@test "a bats task: what one test of several reads unlisted fails, and listed it is replayed" {
  echo two >data/two
  bats_task '"data/one"' $'@test "a" { cat data/one; }\n@test "b" { cat data/two; }'
  one
  [ "$status" -ne 0 ]
  [[ $output == *"opened: data/two"* ]]
  bats_task '"data/one", "data/two"' $'@test "a" { cat data/one; }\n@test "b" { cat data/two; }'
  one
  [ "$status" -eq 0 ]
  one
  replayed
}

@test "a bats task: what runs outside the tests is traced too" {
  local name
  for name in top setup_file teardown_file setup_suite; do echo "$name" >"data/$name"; done
  echo 'setup_suite() { cat data/setup_suite >/dev/null; }' >mise-tasks/tests/a/setup_suite.bash
  bats_task '"data/one"' 'cat data/top >/dev/null
setup_file() { cat data/setup_file >/dev/null; }
teardown_file() { cat data/teardown_file >/dev/null; }
@test "a" { true; }'
  one
  [ "$status" -ne 0 ]
  for name in top setup_file teardown_file setup_suite; do [[ $output == *"opened: data/$name"* ]]; done
}

@test "a program run by a relative path as a new process's first call is read" {
  printf '#!/bin/sh\ncat one\n' >data/run
  chmod +x data/run
  task '"data/**"' 'cd data && ./run; true'
  one
  [ "$status" -eq 0 ]
}

# A process that forbids dumps: strace can't name its descriptors, nor, without CAP_SYS_PTRACE, read its paths.
@test "a descriptor strace can't name lists every folder the process, or its parent, opened" {
  task '"data/one"' true
  fake_strace 'printf "%s\n" "1 execve(\"/bin/sh\", [], []) = 0" "1 openat(AT_FDCWD<'"$co"'>, \"data\", O_RDONLY|O_DIRECTORY) = 3" \
    "1 clone(child_stack=NULL, flags=SIGCHLD) = 2" "2 getdents64(3, 0x55d1 /* 3 entries */, 32768) = 72" \
    "2 +++ exited with 0 +++" "1 +++ exited with 0 +++" >"$log"'
  PATH=$BATS_TEST_TMPDIR/fake:$PATH one
  [ "$status" -ne 0 ]
  [[ $output == *"listed: data"* ]]
}

@test "a descriptor strace can't name, in a process that opened no folder, fails the run" {
  task '"data/**"' true
  local call
  for call in 'getdents64(3, 0x55d1 /* 3 entries */, 32768) = 72' 'openat(7, \"one\", O_RDONLY) = 3'; do
    fake_strace 'printf "%s\n" "1 execve(\"/bin/sh\", [], []) = 0" "1 '"$call"'" "1 +++ exited with 0 +++" >"$log"'
    PATH=$BATS_TEST_TMPDIR/fake:$PATH one
    [ "$status" -ne 0 ]
    [[ $output == *"can't read the trace"* ]]
  done
}

@test "a process that forbids dumps never passes on what it listed unseen" {
  command -v python3 >/dev/null || skip "python3 is not installed"
  local list='import ctypes, os; ctypes.CDLL(None).prctl(4, 0); os.listdir("data")'
  task '"data/one"' "python3 -c '$list'"
  one
  [ "$status" -ne 0 ]
  [[ $output == *"listed: data"* || $output == *"can't read the trace"* ]]
}

@test "a bats task's skipped tests are listed, on the run and again when its pass is replayed" {
  cp "$repo/scripts/list-skips" scripts/
  bats_task '"data/one"' '@test "ran" { cat data/one >/dev/null; }
@test "needs an engine" { skip "no container engine"; }'
  for round in cold replayed; do
    rm -rf .cache/test-notes
    GITHUB_STEP_SUMMARY=$BATS_TEST_TMPDIR/summary run mise run tests:a:one
    [ "$status" -eq 0 ]
    [[ $output != *"needs an engine"* ]]
    [[ $round == cold || $output == *"(cached)"* ]]
    run env -u GITHUB_STEP_SUMMARY scripts/list-skips
    [ "${lines[1]}" = "tests:a:one: skipped: needs an engine (no container engine)" ]
    [ "${#lines[@]}" -eq 2 ]
  done
}

@test "a failed bats task's skips and a rerun's notice are listed" {
  cp "$repo/scripts/list-skips" scripts/
  bats_task '"data/one"' '@test "fails" { false; }
@test "off" { skip; }'
  run mise run tests:a:one
  [ "$status" -ne 0 ]
  run scripts/list-skips
  [[ $output == *"tests:a:one: skipped: off (no reason given)"* ]]
}

@test "a bats task that does not declare its notes as an output fails" {
  bats_task '"data/one"' '@test "a" { true; }'
  sed -i 's/^#MISE outputs=.*/#MISE outputs=[]/' mise-tasks/tests/a/one
  run mise run tests:a:one
  [ "$status" -ne 0 ]
  [[ $output == *'add outputs=[".cache/test-notes/a-one"]'* ]]
}

@test "bytecode a test writes under a listed folder is no input: the pass is stored, and a fresh checkout replays it" {
  echo 'x = 1' >data/mod.py
  echo __pycache__/ >>.gitignore
  task '"data/**", "!**/__pycache__/**"' 'mkdir -p data/__pycache__; date +%s%N >data/__pycache__/mod.pyc'
  one
  [ "$status" -eq 0 ]
  [[ $output != *"not caching"* ]]
  # As on a fresh checkout: no bytecode, and no memory of what ran here.
  rm -r data/__pycache__
  MISE_STATE_DIR=$BATS_TEST_TMPDIR/fresh one
  [[ $output == *restored* ]]
}

@test "a glob that takes Python files without leaving out their bytecode fails, and TRACED_WRITE adds the line" {
  echo 'x = 1' >data/mod.py
  task '"data/**"' true
  one
  [ "$status" -ne 0 ]
  [[ $output == *'add "!**/__pycache__/**" to the sources'* ]]
  TRACED='' one
  [ "$status" -ne 0 ]
  [[ $output == *'add "!**/__pycache__/**" to the sources'* ]]
  TRACED_WRITE=1 run mise run tests:a:one
  one
  [ "$status" -eq 0 ]
}

@test "a task that declares no cache runs every time, and a traced run runs it plainly and says so" {
  cp "$repo/scripts/list-skips" scripts/
  echo two >data/two
  bats_task '"data/one"' '@test "a" { cat data/two; echo ran >>"'"$BATS_TEST_TMPDIR"'/runs"; }'
  sed -i '/^#MISE sources=/d; /^#MISE cache=/d' mise-tasks/tests/a/one
  TRACED='' one
  [ "$status" -eq 0 ]
  one
  [ "$status" -eq 0 ]
  [ "$(runs)" -eq 2 ]
  run scripts/list-skips
  [[ $output == *"tests:a:one: not traced: it declares no cache, and runs every time"* ]]
}
