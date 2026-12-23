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
  unset CI MISE_TASK_SKIP MISE_TASK_CACHE TRACED_WRITE GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX
  export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
  co=$(cd "$BATS_TEST_TMPDIR" && pwd -P)/checkout
  mkdir -p "$co/scripts/lib" "$co/mise-tasks/test/a" "$co/data"
  cp "$repo/scripts/traced" "$repo/scripts/test-capabilities" "$repo/scripts/pre-push" "$co/scripts/"
  cp "$repo/scripts/lib/lib.sh" "$co/scripts/lib/"
  cd "$co" || return
  export MISE_TRUSTED_CONFIG_PATHS=$co MISE_TASK_CACHE_DIR=$BATS_TEST_TMPDIR/cache
  export MISE_OFFLINE=true MISE_AUTO_INSTALL=false MISE_NO_HOOKS=1
  export AUTARK8S_PRE_PUSH_LOCK_DIR=$BATS_TEST_TMPDIR
  cat >mise.toml <<'EOF'
[settings]
experimental = true

[tasks.pre-push]
depends = ["test:a:one"]
EOF
  echo '.cache/' >.gitignore
  echo one >data/one
  git init -q -b work
}

# task <sources, as TOML strings> <body>: writes the task test:a:one.
task() {
  cat >mise-tasks/test/a/one <<EOF
#!/usr/bin/env -S scripts/traced bash
#MISE sources=["scripts/traced", $1]
#MISE outputs=[]
#MISE cache={enabled=true, command_inputs=["scripts/test-capabilities"]}
$2
EOF
  chmod +x mise-tasks/test/a/one
}

one() { run mise run test:a:one; }
ran() { [[ $output != *"skipping"* && $output != *"restored"* ]]; }
replayed() { [[ $output == *"skipping"* || $output == *"restored"* ]]; }

@test "a read the sources don't list fails, names the file, and stores no pass" {
  echo two >data/two
  task '"data/one"' 'cat data/one data/two'
  one
  [ "$status" -ne 0 ]
  [[ $output == *"opened: data/two"* ]]
  [[ $output == *"TRACED_WRITE=1 mise run test:a:one"* ]]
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
  sed -i 's/, command_inputs=\["scripts\/test-capabilities"\]//' mise-tasks/test/a/one
  one
  [ "$status" -ne 0 ]
  [[ $output == *"looked for: setup_suite.bash"* ]]
}

@test "a task's bats tests keep to the machine's limit" {
  cp "$repo/scripts/test-slots" scripts/
  unset AUTARK8S_TEST_SLOT BASH_ENV
  export AUTARK8S_TEST_SLOTS=1 TMPDIR=$BATS_TEST_TMPDIR COUNTS=$BATS_TEST_TMPDIR/counts
  {
    echo 'count() { mkdir -p "$TMPDIR/running/$$"; sleep 0.5; ls "$TMPDIR/running" | wc -l >>"$COUNTS"; rmdir "$TMPDIR/running/$$"; }'
    echo '@test "one" { count; }'
    echo '@test "two" { count; }'
  } >data/inner
  # By its folder: on PATH bats may be a mise shim, which needs a tool config.
  task '"data/**"' "$BATS_ROOT/bin/bats --jobs 2 --no-parallelize-across-files data/inner"
  one
  echo "$output"
  [ "$status" -eq 0 ]
  [ "$(sort -n "$COUNTS" | tail -1)" -eq 1 ]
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
  for tool in bash cat env git id mise python3 sh strace uname unshare; do
    for name; do
      [[ $tool != "$name" ]] || continue 2
    done
    ln -sf "$(command -v "$tool")" "$bin/"
  done
  echo "$bin"
}

@test "without strace a test runs untraced and says so, and in CI on Linux it fails" {
  [ "$(uname -s)" = Linux ] || skip "Linux's"
  task '"data/one"' 'echo it-ran; cat data/one'
  local bin
  bin=$(tools_without strace)
  PATH=$bin one
  [ "$status" -eq 0 ]
  [[ $output == *"strace is not installed"* ]]
  [[ $output == *it-ran* ]]
  CI=1 PATH=$bin one
  [ "$status" -ne 0 ]
  [[ $output == *"strace is missing"* ]]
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
  PATH=$BATS_TEST_TMPDIR/installed:$PATH run -127 mise run test:a:one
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
  cat >mise-tasks/test/a/one <<'EOF'
#!/usr/bin/env -S scripts/traced bash
#MISE depends=["build:cli"]
#MISE sources=["scripts/traced"]
#MISE outputs=[]
#MISE cache={enabled=true}
autark8s
EOF
  chmod +x mise-tasks/test/a/one
  run mise run --continue-on-error test:a:one
  [ "$status" -ne 0 ]
  [ ! -e .cache/bin/autark8s ]
  [[ $output == *"build:cli left no .cache/bin/autark8s"* ]]
}

# dependency: writes the file task dep, whose output the task test:a:one reads, and makes that task depend on it.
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
  sed -i '1a #MISE depends=["dep"]' mise-tasks/test/a/one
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
  [[ $output != *"[test:a:one] sources up-to-date"* && $output != *"[test:a:one] restored"* ]]
}

@test "a skipped build:cli leaves no autark8s, though the machine has one" {
  mkdir -p mise-tasks/build "$BATS_TEST_TMPDIR/installed"
  printf '#!/usr/bin/env bash\n#MISE outputs=[".cache/bin/autark8s"]\ntrue\n' >mise-tasks/build/cli
  printf '#!/bin/sh\necho installed\n' >"$BATS_TEST_TMPDIR/installed/autark8s"
  chmod +x mise-tasks/build/cli "$BATS_TEST_TMPDIR/installed/autark8s"
  task '"data/one"' 'autark8s'
  sed -i '1a #MISE depends=["build:cli"]' mise-tasks/test/a/one
  MISE_TASK_SKIP=build:cli PATH=$BATS_TEST_TMPDIR/installed:$PATH run -127 mise run test:a:one
  [[ $output == *"this task has no CLI"* ]]
}

# push: runs the pre-push hook on a commit of the checkout's files, as for a new branch with no base.
push() {
  git add -A
  git -c user.name=test -c user.email=test@example.com commit -qm commit
  printf 'refs/heads/work %s refs/heads/work %s\n' "$(git rev-parse HEAD)" 0000000000000000000000000000000000000000 \
    | scripts/pre-push
}

@test "the hook's copy, whose index is empty, catches a short list and stores no pass" {
  echo two >data/two
  task '"data/one"' 'cat data/one data/two'
  run push
  [ "$status" -ne 0 ]
  [[ $output == *"opened: data/two"* ]]
  one
  [ "$status" -ne 0 ]
  ran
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
  sed -i '/MISE outputs/a #MISE depends=["packages"]' mise-tasks/test/a/one
  one
  [ "$status" -eq 0 ]
}

# bats_task <sources> <bats file body>: writes the task test:a:one as a file of bats tests.
bats_task() {
  unset BASH_ENV AUTARK8S_TEST_SLOT AUTARK8S_TRACED_TEST
  # By its folder: on PATH bats may be a mise shim, which needs a tool config.
  cat >mise-tasks/test/a/one <<EOF
#!/usr/bin/env -S scripts/traced $BATS_ROOT/bin/bats --no-parallelize-across-files
#MISE sources=["scripts/traced", $1]
#MISE outputs=[]
#MISE cache={enabled=true, command_inputs=["scripts/test-capabilities"]}
$2
EOF
  chmod +x mise-tasks/test/a/one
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
  echo 'setup_suite() { cat data/setup_suite >/dev/null; }' >mise-tasks/test/a/setup_suite.bash
  bats_task '"data/one"' 'cat data/top >/dev/null
setup_file() { cat data/setup_file >/dev/null; }
teardown_file() { cat data/teardown_file >/dev/null; }
@test "a" { true; }'
  one
  [ "$status" -ne 0 ]
  for name in top setup_file teardown_file setup_suite; do [[ $output == *"opened: data/$name"* ]]; done
}

@test "a bats task: a test that ran without a trace fails it" {
  bats_task '"data/one"' 'setup_file() { unset BASH_ENV; }
@test "a" { true; }'
  one
  [ "$status" -ne 0 ]
  [[ $output == *"1 tests ran without a trace"* ]]
}

# cutting_strace <times>: a strace that loses the end of a test's trace that many times.
cutting_strace() {
  rm -rf "$BATS_TEST_TMPDIR/cut" "$BATS_TEST_TMPDIR/cuts"
  mkdir "$BATS_TEST_TMPDIR/cut"
  cat >"$BATS_TEST_TMPDIR/cut/strace" <<EOF
#!/usr/bin/env bash
"$(command -v strace)" "\$@"
status=\$?
log= previous=
for word; do [[ \$previous != -o ]] || { log=\$word; break; }; previous=\$word; done
if [[ \$log == */tests/* && \$(cat "$BATS_TEST_TMPDIR/cuts" 2>/dev/null | wc -l) -lt $1 ]]; then
  echo cut >>"$BATS_TEST_TMPDIR/cuts"
  sed -i '/+++ /d' "\$log"
fi
exit \$status
EOF
  chmod +x "$BATS_TEST_TMPDIR/cut/strace"
}

@test "a bats task: a test's cut trace runs everything once more, and a second one fails" {
  bats_task '"data/one"' '@test "a" { cat data/one; }'
  cutting_strace 1
  PATH=$BATS_TEST_TMPDIR/cut:$PATH one
  [ "$status" -eq 0 ]
  [[ $output == *"strace died, running test:a:one once more"* ]]
  echo two >data/one
  cutting_strace 2
  PATH=$BATS_TEST_TMPDIR/cut:$PATH one
  [ "$status" -ne 0 ]
  [[ $output == *"strace died twice"* ]]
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

@test "a bats task's tests keep to the machine's limit" {
  cp "$repo/scripts/test-slots" scripts/
  export AUTARK8S_TEST_SLOTS=1 TMPDIR=$BATS_TEST_TMPDIR COUNTS=$BATS_TEST_TMPDIR/counts
  bats_task '"data/one"' 'count() { mkdir -p "$TMPDIR/running/$$"; sleep 0.5; ls "$TMPDIR/running" | wc -l >>"$COUNTS"; rmdir "$TMPDIR/running/$$"; }
@test "one" { count; }
@test "two" { count; }'
  sed -i '1s/--no-parallelize-across-files/--no-parallelize-across-files --jobs 2/' mise-tasks/test/a/one
  one
  [ "$status" -eq 0 ]
  [ "$(sort -n "$COUNTS" | tail -1)" -eq 1 ]
}
