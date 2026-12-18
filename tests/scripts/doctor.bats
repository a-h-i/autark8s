#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for `autark8s doctor`. Most checks depend on the machine, so these pin the
# groups, the output contract and the exit status; `autark8s doctor` itself is
# the live check.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  export SOPS_AGE_KEY_FILE=$BATS_TEST_TMPDIR/no-such-keys.txt
  cd "$repo/fixture-projects/forgejo" || return
  mkdir -p "$BATS_TEST_TMPDIR/bin"
}

@test "doctor without a group checks only the repo group" {
  run autark8s doctor
  [[ "${lines[0]}" == "repo: "* ]]
  if [[ "$output" == *"admin: "* ]]; then
    echo "ran more than repo"; return 1
  fi
  if [[ "$output" == *"age key"* ]]; then
    echo "checked the age key"; return 1
  fi
}

# A tool in the user's own mise config isn't the repo's: doctor neither checks
# it nor makes `mise install --locked` fail because mise.lock lacks it.
@test "doctor ignores tools from the user's own mise config" {
  printf '[tools]\nhyperfine = "1.19.0"\n' >"$BATS_TEST_TMPDIR/config.toml"
  MISE_CONFIG_DIR=$BATS_TEST_TMPDIR run autark8s doctor
  if [[ "$output" == *"hyperfine"* ]]; then
    echo "checked hyperfine"; return 1
  fi
}

# A project may pin a tool as its release is tagged, with a leading v, and mise resolves some without it.
@test "doctor accepts a tool pinned with a leading v" {
  run autark8s doctor
  if [[ "$output" == *"resolves to"* ]]; then
    echo "$output"; return 1
  fi
}

# A project includes the tree's mise.toml, so most of its pins sit in the included file.
@test "doctor checks the tools pinned in an included mise file" {
  mkdir -p "$BATS_TEST_TMPDIR/project"
  touch "$BATS_TEST_TMPDIR/project/autark8s.yaml"
  printf 'include = ["./tools.toml"]\n' >"$BATS_TEST_TMPDIR/project/mise.toml"
  printf '[tools]\njq = "0.0.1"\n' >"$BATS_TEST_TMPDIR/project/tools.toml"
  MISE_TRUSTED_CONFIG_PATHS=$BATS_TEST_TMPDIR \
    MISE_CONFIG_DIR=$BATS_TEST_TMPDIR/none run autark8s doctor --project "$BATS_TEST_TMPDIR/project"
  [[ "$output" == *"  FAIL  jq 0.0.1 is not installed"* ]]
}

# The scripts need bash 5 or later. A stub bash on PATH answers the
# version check as bash 4 would, and runs everything else with the real one.
@test "doctor reports a bash older than 5 on PATH, and says how to get bash 5" {
  printf '#!/bin/sh\ncase "$*" in *BASH_VERSINFO*) exit 1 ;; esac\nexec %s "$@"\n' "$(command -v bash)" >"$BATS_TEST_TMPDIR/bin/bash"
  chmod +x "$BATS_TEST_TMPDIR/bin/bash"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH run autark8s doctor
  [ "$status" -eq 1 ]
  [[ "$output" == *$'\n'"  FAIL  bash on PATH is 5 or later"* ]]
}

@test "doctor passes the bash that runs the tests" {
  run autark8s doctor
  [[ "$output" == *$'\n'"  OK    bash on PATH is 5 or later"* ]]
}

# On Linux, decrypted files go on tmpfs; the macOS RAM disk is the CLI's own tests'.
@test "doctor admin on Linux names a runtime folder that is not on tmpfs" {
  [[ $(uname -s) == Linux ]] || skip "Linux's"
  mkdir -p "$BATS_TEST_TMPDIR/run"
  printf '#!/bin/sh\necho ext4\n' >"$BATS_TEST_TMPDIR/bin/findmnt"
  chmod +x "$BATS_TEST_TMPDIR/bin/findmnt"
  XDG_RUNTIME_DIR=$BATS_TEST_TMPDIR/run PATH=$BATS_TEST_TMPDIR/bin:$PATH run autark8s doctor admin
  [[ "$output" == *$'\n'"  FAIL  decrypted files go in memory: XDG_RUNTIME_DIR ($BATS_TEST_TMPDIR/run) is not on tmpfs"* ]]
  printf '#!/bin/sh\necho tmpfs\n' >"$BATS_TEST_TMPDIR/bin/findmnt"
  XDG_RUNTIME_DIR=$BATS_TEST_TMPDIR/run PATH=$BATS_TEST_TMPDIR/bin:$PATH run autark8s doctor admin
  [[ "$output" == *$'\n'"  OK    decrypted files go to $BATS_TEST_TMPDIR/run"* ]]
}

@test "doctor exits 1 exactly when a check fails" {
  run autark8s doctor
  if [[ "$output" == *"  FAIL  "* ]]; then [ "$status" -eq 1 ]; else [ "$status" -eq 0 ]; fi
}

@test "doctor admin reports a missing admin age key, says how to make it, and exits 1" {
  run autark8s doctor admin
  [ "$status" -eq 1 ]
  [[ "$output" == *$'\n'"  FAIL  admin age key at $SOPS_AGE_KEY_FILE"$'\n'"        fix: make it as docs/runbooks/set-up-a-workstation.md says"* ]]
}

@test "doctor admin runs the repo and admin groups in that order" {
  run autark8s doctor admin
  headers=$(printf '%s\n' "${lines[@]}" | grep -E '^[a-z]+: ' | cut -d: -f1 | paste -sd ' ' -)
  [ "$headers" = "repo admin" ]
}

@test "doctor prints group headers flush left and every check indented" {
  run autark8s doctor admin
  [ "${#lines[@]}" -gt 3 ]
  for line in "${lines[@]}"; do
    [[ $line =~ ^[a-z]+:\  || $line == "  OK    "* || $line == "  FAIL  "* || $line == "        fix: "* || $line == "autark8s: "*" checks failed" ]] || {
      echo "bad line: $line"; return 1
    }
  done
}

@test "doctor with an unknown role fails, naming it" {
  run autark8s doctor nope
  [ "$status" -eq 1 ]
  [[ "$output" == *'invalid argument "nope"'* ]]
}

# The project's checks need no container runtime.
@test "doctor does not require a container runtime" {
  printf '#!/bin/sh\nexit 1\n' >"$BATS_TEST_TMPDIR/bin/podman"
  chmod +x "$BATS_TEST_TMPDIR/bin/podman"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH run autark8s doctor
  if [[ "$output" == *"podman"* || "$output" == *"docker"* ]]; then
    echo "checked a container runtime"; return 1
  fi
}

@test "doctor outside a project exits 1 with one error line" {
  mkdir -p "$BATS_TEST_TMPDIR/home/empty"
  cd "$BATS_TEST_TMPDIR/home/empty"
  HOME=$BATS_TEST_TMPDIR/home run autark8s doctor
  [ "$status" -eq 1 ]
  [ "${#lines[@]}" -eq 1 ]
}

# `repo set` and `repo host-keys` fetch a Git host's keys with ssh-keyscan.
@test "doctor admin checks for ssh-keyscan" {
  printf '#!/bin/sh\n' >"$BATS_TEST_TMPDIR/bin/ssh-keyscan"
  chmod +x "$BATS_TEST_TMPDIR/bin/ssh-keyscan"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH run autark8s doctor admin
  [[ "$output" == *$'\n'"  OK    ssh-keyscan is installed"* ]]
}
