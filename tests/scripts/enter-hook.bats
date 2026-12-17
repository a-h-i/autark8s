#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for what entering the repo runs (the `enter` hook of mise.toml). The real mise enters a folder that holds a
# copy of mise.toml; the hook's own calls reach stubs, a `mise` that records them and fails as STUB_MISSING says.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  real_mise=$(type -P mise) || skip "mise is not installed"
  co=$(cd "$BATS_TEST_TMPDIR" && pwd -P)/checkout
  calls=$BATS_TEST_TMPDIR/calls
  mkdir -p "$co/scripts" "$co/autark8s-tools/bin" "$co/ansible/collections/ansible_collections"
  cp "$repo/mise.toml" "$repo/mise.lock" "$co/"
  cp "$repo/autark8s-tools/mise.toml" "$co/autark8s-tools/"
  printf '#!/bin/sh\n' | tee "$co/scripts/pre-commit" >"$co/scripts/pre-push"
  # In autark8s-tools/bin, which mise.toml puts first on PATH.
  cat >"$co/autark8s-tools/bin/mise" <<STUB
#!/bin/sh
echo "\$*" >>"$calls"
[ "\$1" != install ] || exit \${STUB_MISSING:-0}
echo "setup ran"
STUB
  chmod +x "$co/scripts/pre-commit" "$co/scripts/pre-push" "$co/autark8s-tools/bin/mise"
  touch -t 202601010000 "$co/ansible/requirements.yml"
  touch -t 202601020000 "$co/ansible/collections/ansible_collections"
}

# enter: what a shell with mise activated runs at its first prompt in the checkout; prints only what the hook printed.
enter() {
  (cd "$co" && env -u MISE_NO_HOOKS -u __MISE_SESSION -u __MISE_DIFF MISE_TRUSTED_CONFIG_PATHS="$co" MISE_STATE_DIR="$BATS_TEST_TMPDIR/state" \
    MISE_CONFIG_DIR="$BATS_TEST_TMPDIR/config" MISE_STATUS_MESSAGE_MISSING_TOOLS=never "$real_mise" hook-env -s bash 2>&1 >/dev/null)
}

@test "entering with the collections newer than their pins starts no mise and prints nothing" {
  # The stub git hook shows that the hook ran.
  printf '#!/bin/sh\necho ran >"%s"\n' "$BATS_TEST_TMPDIR/ran" >"$co/scripts/pre-push"
  run enter
  [ "$status" -eq 0 ]
  [ -e "$BATS_TEST_TMPDIR/ran" ]
  [ -z "$output" ]
  [ ! -e "$calls" ]
}

@test "entering runs setup when the pins are newer than the collections" {
  touch -t 202601030000 "$co/ansible/requirements.yml"
  run enter
  [[ "$output" == *"setup ran"* ]]
  grep -qx 'run setup' "$calls"
}

@test "entering runs setup when there are no collections" {
  rm -r "$co/ansible/collections"
  run enter
  [[ "$output" == *"setup ran"* ]]
  grep -qx 'run setup' "$calls"
}

@test "entering with a tool missing runs no setup and prints nothing" {
  rm -r "$co/ansible/collections"
  STUB_MISSING=1 run enter
  [ -z "$output" ]
  grep -q '^install ' "$calls"
  if grep -q '^run' "$calls"; then
    echo "ran setup"; return 1
  fi
}
