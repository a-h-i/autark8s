#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the autark8s_repo role's dry run, run by Ansible on this machine, which has no autark8s-host package.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  export ANSIBLE_CONFIG=$BATS_TEST_TMPDIR/ansible.cfg ANSIBLE_LOCAL_TEMP=$BATS_TEST_TMPDIR/tmp ANSIBLE_PYTHON_INTERPRETER=$(command -v python3)
  export ANSIBLE_COLLECTIONS_PATH=$repo/ansible:$repo/ansible/collections
  : >"$ANSIBLE_CONFIG"
  cat >"$BATS_TEST_TMPDIR/play.yml" <<'PLAY'
- name: A host and another
  hosts: all
  gather_facts: false
  roles:
    - autark8s.host.autark8s_repo
  tasks:
    - name: A later role's task
      ansible.builtin.debug:
        msg: a later task ran on {{ inventory_hostname }}
PLAY
}

@test "a dry run on a host without autark8s-host says so once, and runs nothing more of the play for it" {
  run ansible-playbook -i localhost, -c local --check "$BATS_TEST_TMPDIR/play.yml"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [[ "$output" == *"localhost lacks autark8s-host"* ]]
  [[ "$output" == *"a run with --apply installs it"* ]]
  [ "$(grep -c 'lacks autark8s-host' <<<"$output")" -eq 1 ]
  [[ "$output" != *"Install the autark8s package signing key"* ]]
  [[ "$output" != *"a later task ran"* ]]
  [[ "$output" == *"changed=0"* ]]
}
