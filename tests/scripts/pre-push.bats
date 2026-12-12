#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/pre-push. Each test runs a copy of the script in a small
# git checkout, with a stub `mise` that records the tree it is asked to check.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX TF_PLUGIN_CACHE_DIR ANSIBLE_COLLECTIONS_PATH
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
  # The stub is called as: mise -C <tree> run pre-push, or mise -C <checkout> run ansible-deps
  cat >"$BATS_TEST_TMPDIR/bin/mise" <<STUB
#!/bin/sh
if [ "\$4" = ansible-deps ]; then
  echo "deps \$2" >> "$seen"
  exit \${STUB_DEPS_STATUS:-0}
fi
echo "tree \$2" >> "$seen"
(cd "\$2" && find . -type f | sort) >> "$seen"
cat "\$2/a.txt" >> "$seen"
echo "providers \$TF_PLUGIN_CACHE_DIR" >> "$seen"
: > "\$TMPDIR/left-by-a-task"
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

@test "installs the Ansible collections in the checkout before the checks, once" {
  mkdir -p "$co/ansible"
  echo 'collections: []' >"$co/ansible/requirements.yml"
  run push "$head" "$zero"
  [ "$status" -eq 0 ]
  [ "$(grep -c '^deps ' "$seen")" -eq 1 ]
  [ "$(sed -n 1p "$seen")" = "deps $co" ]
  run push "$head" "$zero"
  [ "$status" -eq 0 ]
  [ "$(grep -c '^deps ' "$seen")" -eq 1 ]
}

@test "installing the Ansible collections leaves the checkout clean" {
  mkdir -p "$co/ansible"
  echo 'collections: []' >"$co/ansible/requirements.yml"
  cp "$repo/.gitignore" "$co/"
  git -C "$co" add -A
  git -C "$co" commit -q -m deps
  run push "$(git -C "$co" rev-parse HEAD)" "$zero"
  [ "$status" -eq 0 ]
  [ -e "$co/ansible/collections/.installed" ]
  [ -z "$(git -C "$co" status --porcelain)" ]
}

@test "installs the Ansible collections again when ansible/requirements.yml changes" {
  mkdir -p "$co/ansible"
  echo 'collections: []' >"$co/ansible/requirements.yml"
  run push "$head" "$zero"
  touch -t 200001010000 "$co/ansible/collections/.installed"
  run push "$head" "$zero"
  [ "$status" -eq 0 ]
  [ "$(grep -c '^deps ' "$seen")" -eq 2 ]
}

@test "leaves the collections alone when ANSIBLE_COLLECTIONS_PATH names others" {
  mkdir -p "$co/ansible"
  echo 'collections: []' >"$co/ansible/requirements.yml"
  ANSIBLE_COLLECTIONS_PATH=$BATS_TEST_TMPDIR/elsewhere run push "$head" "$zero"
  [ "$status" -eq 0 ]
  if grep -q '^deps ' "$seen"; then
    echo "installed the collections"; return 1
  fi
}

@test "fails and checks nothing when installing the collections fails" {
  mkdir -p "$co/ansible"
  echo 'collections: []' >"$co/ansible/requirements.yml"
  STUB_DEPS_STATUS=1 run push "$head" "$zero"
  [ "$status" -ne 0 ]
  [[ "$output" == *"mise run ansible-deps failed"* ]]
  if grep -q '^tree ' "$seen"; then
    echo "checked a commit"; return 1
  fi
}
