#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the autark8s_repo role's dry run, run by Ansible on this machine with stubs of rpm and dnf:
# which hosts a dry run ends for, and that a real run ends for none.

load linux-only

setup() {
  linux_only "the role's tasks run on a host's Linux, and this test runs them here"
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  ANSIBLE_PYTHON_INTERPRETER=$(command -v python3)
  export ANSIBLE_CONFIG=$BATS_TEST_TMPDIR/ansible.cfg ANSIBLE_LOCAL_TEMP=$BATS_TEST_TMPDIR/tmp ANSIBLE_PYTHON_INTERPRETER
  export ANSIBLE_COLLECTIONS_PATH=$repo/ansible:$repo/ansible/collections
  : >"$ANSIBLE_CONFIG"
  stubs=$BATS_TEST_TMPDIR/stubs
  export STATE=$BATS_TEST_TMPDIR/state
  mkdir -p "$stubs" "$STATE"
  # $STATE/<host> lists the packages that host has, one a line. autark8s-host requires chrony, haproxy and tmux.
  cat >"$stubs/rpm" <<'STUB'
#!/usr/bin/env bash
echo "$HOST rpm $*" >>"$STATE/calls"
shift
[[ $1 != --whatprovides ]] || shift
rc=0
for name; do
  if grep -qxF "$name" "$STATE/$HOST"; then
    echo "$name-1.0-1.el10.x86_64"
  else
    echo "no package provides $name"
    rc=1
  fi
done
exit "$rc"
STUB
  cat >"$stubs/dnf" <<'STUB'
#!/usr/bin/env bash
echo "$HOST dnf $*" >>"$STATE/calls"
[[ ! -e $STATE/no-repository ]] || exit 0
printf '%s\n' chrony haproxy tmux
STUB
  chmod +x "$stubs"/*
  printf '%s\n' autark8s-host chrony haproxy tmux >"$STATE/set-up"
  printf '%s\n' chrony haproxy tmux >"$STATE/earlier-release"
  printf '%s\n' chrony tmux >"$STATE/lacks-one"
  : >"$STATE/calls"
  # The role's dry-run tasks alone: the tasks after them need root and dnf.
  cat >"$BATS_TEST_TMPDIR/play.yml" <<'PLAY'
- name: Three hosts
  hosts: all
  gather_facts: false
  environment:
    HOST: "{{ inventory_hostname }}"
  tasks:
    - name: The role's dry-run tasks
      ansible.builtin.include_role:
        name: autark8s.host.autark8s_repo
        tasks_from: dry_run
    - name: A later role's task
      ansible.builtin.debug:
        msg: a later task ran on {{ inventory_hostname }}
PLAY
}

play() {
  run env PATH="$stubs:$PATH" ansible-playbook -i set-up,earlier-release,lacks-one, -c local "$BATS_TEST_TMPDIR/play.yml" "$@"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

@test "a dry run ends only for the host that lacks a package autark8s-host requires, and names the package" {
  play --check
  [[ "$output" == *"a later task ran on set-up"* ]]
  [[ "$output" == *"a later task ran on earlier-release"* ]]
  [[ "$output" != *"a later task ran on lacks-one"* ]]
  [[ "$output" == *"lacks-one lacks haproxy. Nothing more is shown until a run with --apply installs them"* ]]
  [ "$(grep -c 'lacks-one lacks' <<<"$output")" -eq 1 ]
  [[ "$output" != *"set-up lacks"* && "$output" != *"earlier-release lacks"* ]]
}

@test "a dry run says once that a host with every required package gets only autark8s-host, and says nothing for a host that has it" {
  play --check
  [[ "$output" == *"earlier-release has every package autark8s-host requires: a run with --apply installs only autark8s-host itself."* ]]
  [ "$(grep -c 'installs only autark8s-host itself' <<<"$output")" -eq 1 ]
  if grep -q '^set-up dnf ' "$STATE/calls"; then
    echo "the requirements were read for a host that has the package"; return 1
  fi
}

@test "a dry run ends for a host whose repositories don't give autark8s-host, and says so" {
  touch "$STATE/no-repository"
  play --check
  [[ "$output" == *"a later task ran on set-up"* ]]
  [[ "$output" != *"a later task ran on earlier-release"* ]]
  [[ "$output" == *"earlier-release lacks autark8s-host, whose requirements its package repositories do not give yet"* ]]
}

@test "the storage playbook's setting: a dry run names the missing packages and goes on" {
  play --check -e autark8s_repo_dry_run_ends=false
  [[ "$output" == *"lacks-one lacks haproxy. A run with --apply installs them."* ]]
  [[ "$output" == *"a later task ran on lacks-one"* ]]
}

@test "a real run ends for no host, and asks rpm and dnf nothing" {
  play
  for host in set-up earlier-release lacks-one; do
    [[ "$output" == *"a later task ran on $host"* ]]
  done
  [ ! -s "$STATE/calls" ]
}
