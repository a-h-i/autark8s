#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/pre-commit. Each test runs a copy of the script in a small
# git checkout, with a stub `mise` whose formatter turns "LOUD" into "quiet" in every .txt file, and, when the
# checkout has a gen/ folder, writes a copy of each top-level .txt file there and a cache folder beside it.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX
  co=$(cd "$BATS_TEST_TMPDIR" && pwd -P)/checkout
  seen=$BATS_TEST_TMPDIR/seen
  jq=$(command -v jq)
  mkdir -p "$co/scripts" "$co/autark8s-tools/lib" "$BATS_TEST_TMPDIR/bin"
  cp "$repo/scripts/pre-commit" "$co/scripts/"
  cp "$repo/autark8s-tools/lib/lib.sh" "$co/autark8s-tools/lib/"
  git -C "$co" init -q -b main
  git -C "$co" config user.name test
  git -C "$co" config user.email test@example.com
  echo quiet >"$co/a.txt"
  git -C "$co" add -A
  git -C "$co" commit -q -m first
  # The stub is called as: mise run --affected ... --affected-json 'format-*', mise -C <checkout> run ansible-deps,
  # then mise -C <tree> run --force --skip-deps <tasks>
  cat >"$BATS_TEST_TMPDIR/bin/mise" <<STUB
#!/bin/sh
if [ "\$1" = run ]; then
  printf '{"tasks": ['
  sep=
  for task in \${STUB_TASKS-format-text}; do
    printf '%s{"name": "%s"}' "\$sep" "\$task"
    sep=,
  done
  echo ']}'
  exit 0
fi
echo "\$*" >> "$seen"
[ "\$4" != ansible-deps ] || exit \${STUB_ANSIBLE_STATUS:-0}
find "\$2" -name '*.txt' -not -path '*/.git/*' -exec sed -i.bak 's/LOUD/quiet/' {} +
find "\$2" -name '*.bak' -exec rm {} +
if [ -d "\$2/gen" ]; then
  for f in "\$2"/*.txt; do cp "\$f" "\$2/gen/\$(basename "\$f").out"; done
  mkdir -p "\$2/.cache" && echo junk >"\$2/.cache/junk"
fi
exit \${STUB_STATUS:-0}
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/mise"
  ln -s "$jq" "$BATS_TEST_TMPDIR/bin/jq"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH
}

hook() { (cd "$co" && "$co/scripts/pre-commit" "$@"); }

@test "refuses a staged file the formatter would change, formats it in place and names it" {
  echo LOUD >"$co/b.txt"
  git -C "$co" add b.txt
  run hook
  [ "$status" -eq 1 ]
  [[ "$output" == *"git add b.txt"* ]]
  [ "$(cat "$co/b.txt")" = quiet ]
  [ "$(git -C "$co" show :b.txt)" = LOUD ]
}

@test "passes once the formatted file is staged" {
  echo LOUD >"$co/b.txt"
  git -C "$co" add b.txt
  run hook
  git -C "$co" add b.txt
  run hook
  [ "$status" -eq 0 ]
  [ -z "$output" ]
}

@test "an unformatted file that is not staged neither refuses the commit nor is touched" {
  echo LOUD >"$co/stray.txt"
  echo quiet >"$co/b.txt"
  git -C "$co" add b.txt
  run hook
  [ "$status" -eq 0 ]
  [ "$(cat "$co/stray.txt")" = LOUD ]
}

@test "judges what is staged, not the file on disk, and leaves a file with an unstaged change alone" {
  echo LOUD >"$co/b.txt"
  git -C "$co" add b.txt
  printf 'quiet\nmore\n' >"$co/b.txt"
  run hook
  [ "$status" -eq 1 ]
  [[ "$output" == *"Left alone"*"b.txt"* ]]
  [[ "$output" != *"git add b.txt"* ]]
  [ "$(cat "$co/b.txt")" = "$(printf 'quiet\nmore')" ]
}

@test "refuses a commit that lacks what the formatter generates from it, writes it and names it, and takes no new folder" {
  mkdir "$co/gen"
  echo quiet >"$co/gen/a.txt.out"
  git -C "$co" add gen
  git -C "$co" commit -q -m gen
  echo quiet >"$co/b.txt"
  git -C "$co" add b.txt
  run hook
  [ "$status" -eq 1 ]
  [[ "$output" == *"git add gen/b.txt.out"* ]]
  [ "$(cat "$co/gen/b.txt.out")" = quiet ]
  [ ! -e "$co/.cache" ]
  git -C "$co" add gen/b.txt.out
  run hook
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

@test "runs no formatter when no kind of file with one changed" {
  echo LOUD >"$co/b.txt"
  git -C "$co" add b.txt
  STUB_TASKS='' run hook
  [ "$status" -eq 0 ]
  [ ! -e "$seen" ]
}

@test "runs every affected formatter, each as a task of its own" {
  echo quiet >"$co/b.txt"
  git -C "$co" add b.txt
  STUB_TASKS='format-one format-two' run hook
  [ "$status" -eq 0 ]
  grep -q -- 'run --force --skip-deps format-one ::: format-two$' "$seen"
}

@test "refuses the commit and shows the output when a formatter fails" {
  echo quiet >"$co/b.txt"
  git -C "$co" add b.txt
  STUB_STATUS=1 run hook
  [ "$status" -eq 1 ]
  [[ "$output" == *"the formatters failed"* ]]
}

@test "--install writes the hook once, and moves a different hook aside" {
  printf '#!/bin/sh\necho mine\n' >"$co/.git/hooks/pre-commit"
  run hook --install
  [ "$status" -eq 0 ]
  grep -qx 'echo mine' "$co/.git/hooks/pre-commit.old"
  grep -qxF 'exec mise exec -- scripts/pre-commit "$@"' "$co/.git/hooks/pre-commit"
  [ -x "$co/.git/hooks/pre-commit" ]
  run hook --install
  [ "$status" -eq 0 ]
  grep -qx 'echo mine' "$co/.git/hooks/pre-commit.old"
}

@test "a staged Ansible file has the checkout's collections installed before the formatters run" {
  echo quiet >"$co/b.txt"
  git -C "$co" add b.txt
  STUB_TASKS="format-text format-ansible" run hook
  [ "$status" -eq 0 ]
  [ "$(sed -n 1p "$seen")" = "-C $co run ansible-deps" ]
  [[ "$(sed -n 2p "$seen")" == *"run --force --skip-deps format-text ::: format-ansible" ]]
}

@test "refuses the commit, and says why, when the collections can't be installed" {
  echo quiet >"$co/b.txt"
  git -C "$co" add b.txt
  STUB_TASKS=format-ansible STUB_ANSIBLE_STATUS=1 run hook
  [ "$status" -ne 0 ]
  [[ "$output" == *"pre-commit: mise run ansible-deps failed"* ]]
  [ "$(wc -l <"$seen")" -eq 1 ]
}
