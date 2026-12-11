#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the network role's preflight (tasks/preflight.yml), run by Ansible on this machine with the probe's
# raw outputs rendered from a scenario in fixtures/network/ and injected as network_probe. Nothing touches the
# machine's network. The filters' rules are unit-tested in the collection's tests/unit/plugins/filter/test_network.py;
# these tests cover the role's tasks around them.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$repo/tests/scripts/fixtures/network
  ANSIBLE_PYTHON_INTERPRETER=$(command -v python3)
  export ANSIBLE_CONFIG=$BATS_TEST_TMPDIR/ansible.cfg ANSIBLE_LOCAL_TEMP=$BATS_TEST_TMPDIR/tmp ANSIBLE_PYTHON_INTERPRETER
  export ANSIBLE_COLLECTIONS_PATH=$repo/ansible:$repo/ansible/collections
  : >"$ANSIBLE_CONFIG"
  conn=$BATS_TEST_TMPDIR/conn
  mkdir -p "$conn"
  cp "$fx/host.vars.json" "$BATS_TEST_TMPDIR/vars.json"
  cat >"$BATS_TEST_TMPDIR/play.yml" <<'EOF'
- name: Preflight
  hosts: localhost
  gather_facts: false
  tasks:
    - name: Run the preflight
      ansible.builtin.include_role:
        name: autark8s.host.network
        tasks_from: preflight
    - name: Save the result
      ansible.builtin.copy:
        content: "{{ network_preflight | to_nice_json }}"
        dest: "{{ result }}"
        mode: "0600"
EOF
}

# use <scenario>: copies a scenario from fixtures/network/.
use() { cp "$fx/$1.json" "$BATS_TEST_TMPDIR/sc.json"; }

# sc <expression>, vars <expression>: edit the scenario or the role's variables with yq.
sc() { yq -i -p json -o json "$1" "$BATS_TEST_TMPDIR/sc.json"; }
vars() { yq -i -p json -o json "$1" "$BATS_TEST_TMPDIR/vars.json"; }

# preflight: renders the scenario's probe and runs the preflight; $output is Ansible's, result.json its result.
preflight() {
  python3 -I "$fx/render.py" "$BATS_TEST_TMPDIR/sc.json" "$conn" >"$BATS_TEST_TMPDIR/probe.json"
  yq -p json -o json '{"network_probe": .}' "$BATS_TEST_TMPDIR/probe.json" >"$BATS_TEST_TMPDIR/probe-vars.json"
  run ansible-playbook -i localhost, -c local "$BATS_TEST_TMPDIR/play.yml" \
    -e "@$BATS_TEST_TMPDIR/vars.json" -e "@$BATS_TEST_TMPDIR/probe-vars.json" \
    -e "network_connections_dir=$conn" -e "result=$BATS_TEST_TMPDIR/result.json"
}

# passes: the preflight passed; result <expression> reads its result.
passes() { [ "$status" -eq 0 ] || {
  echo "$output"; return 1
}; }
result() { yq -p json "$1" "$BATS_TEST_TMPDIR/result.json"; }

# refused <text>: the preflight failed with a message containing text, and said nothing was changed.
refused() {
  if [ "$status" -eq 0 ]; then
    echo "expected a refusal containing: $1"
    return 1
  fi
  if [[ $output != *"$1"* || $output != *"The network role changed nothing."* ]]; then
    echo "expected a refusal containing: $1"
    echo "$output"
    return 1
  fi
}

@test "first-run facts pass: the uplink is the physical NIC with the permanent MAC, and its profile's UUID is the parent" {
  use host-first-run
  preflight
  passes
  [ "$(result '.uplink')" = enp0s31f6 ]
  [ "$(result '.uplink_uuid')" = 2b7e1f1c-6a4b-4d6e-9a51-0c6a3f5e7d10 ]
  [ "$(result '.problems | length')" = 0 ]
}

@test "second-run facts pass: the VLAN port shares the uplink's MAC, the bridge has its own" {
  use host-second-run
  preflight
  passes
  [ "$(result '.uplink')" = enp0s31f6 ]
  [ "$(result '.kept | length')" = 0 ]
}

@test "an uplink that doesn't hold ansible_host is refused" {
  use host-first-run
  vars '.ansible_host = "192.0.2.99"'
  preflight
  refused "the uplink enp0s31f6 does not hold ansible_host 192.0.2.99"
}

@test "a host in no cluster passes with an empty desired set, and needs no uplink MAC" {
  use host-first-run
  vars '.clusters = [] | del(.uplink_mac)'
  preflight
  passes
  [ "$(result '.uplink')" = enp0s31f6 ]
}
