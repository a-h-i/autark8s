#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/pre-push. Each test runs a copy of the script in a small
# git checkout, with a stub `mise` that records the tree it is asked to check.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX
  co=$BATS_TEST_TMPDIR/checkout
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
  # The stub is called as: mise -C <tree> run pre-push
  cat >"$BATS_TEST_TMPDIR/bin/mise" <<STUB
#!/bin/sh
echo "project \$AUTARK8S_PROJECT" >> "$seen"
(cd "\$2" && find . -type f | sort) >> "$seen"
cat "\$2/a.txt" >> "$seen"
exit \${STUB_STATUS:-0}
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/mise"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH
}

push() { printf 'refs/heads/main %s refs/heads/main %s\n' "$1" "$2" | (cd "$co" && "$co/scripts/pre-push"); }
zero=0000000000000000000000000000000000000000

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

@test "the hook checks a commit outside \$HOME, as its own project" {
  mkdir -p "$BATS_TEST_TMPDIR/home"
  HOME=$BATS_TEST_TMPDIR/home run push "$head" "$zero"
  [ "$status" -eq 0 ]
  grep -qE "^project .*/$head\$" "$seen"
}

@test "fails when the checks fail on the pushed commit" {
  STUB_STATUS=1 run push "$head" "$zero"
  [ "$status" -eq 1 ]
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
