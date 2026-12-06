#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the network role's preflight (tasks/preflight.yml), run by Ansible on this machine with the probe's
# raw outputs rendered from a scenario in fixtures/network/ and injected as network_probe. Nothing touches the
# machine's network.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$repo/tests/scripts/fixtures/network
  export ANSIBLE_CONFIG=$BATS_TEST_TMPDIR/ansible.cfg ANSIBLE_LOCAL_TEMP=$BATS_TEST_TMPDIR/tmp ANSIBLE_PYTHON_INTERPRETER=$(command -v python3)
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

# filters: runs the role's filters on the scenario and vars.json directly, without Ansible. $output is
# {"problems": [...], "steps": ["<action> <target>", ...]}, steps only when there is no problem.
filters() {
  python3 -I "$fx/render.py" "$BATS_TEST_TMPDIR/sc.json" "$conn" >"$BATS_TEST_TMPDIR/probe.json"
  run python3 -I - "$repo/ansible/ansible_collections/autark8s/host/plugins/filter" "$BATS_TEST_TMPDIR/probe.json" "$BATS_TEST_TMPDIR/vars.json" "$conn" <<'PY'
import json, sys
sys.path.insert(0, sys.argv[1])
import network
v = json.load(open(sys.argv[3]))
observed = network.network_observe(json.load(open(sys.argv[2])))
declared = {"bridges": network.network_bridges(v["clusters"]), "uplink_mac": v.get("uplink_mac"),
            "ansible_host": v["ansible_host"],
            "connections_dir": sys.argv[4]}
preflight = network.network_preflight(observed, declared)
out = {"problems": preflight["problems"]}
if not preflight["problems"]:
    out["steps"] = [s["action"] + " " + s["target"] for s in network.network_plan(observed, declared, preflight)["steps"]]
print(json.dumps(out))
PY
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

# steps: the planned steps, one per line.
steps() { yq -p json '.steps | join("\n")' <<<"$output"; }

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

@test "the uplink is found by its permanent MAC when its current MAC differs" {
  use host-first-run
  sc '(.devices[] | select(.name == "enp0s31f6")) |= (.mac = "02:11:22:33:44:55" | .perm_mac = "00:00:5e:00:53:d1")'
  preflight
  passes
  [ "$(result '.uplink')" = enp0s31f6 ]
}

@test "a MAC on no physical NIC is refused, even when a VLAN port carries it" {
  use host-second-run
  sc '(.devices[] | select(.name == "enp0s31f6")).physical = false'
  preflight
  refused "no physical ethernet NIC has the permanent MAC 00:00:5e:00:53:d1"
}

@test "two physical NICs with the MAC are refused" {
  use host-first-run
  sc '.devices += [{"name": "enp1s0", "physical": true, "mac": "00:00:5e:00:53:d1", "mtu": 1500}]'
  preflight
  refused "2 physical NICs have the permanent MAC 00:00:5e:00:53:d1: enp0s31f6, enp1s0"
}

@test "an uplink that isn't the default route's interface is refused" {
  use host-first-run
  sc '.devices += [{"name": "enp1s0", "physical": true, "mac": "02:00:00:00:00:09", "mtu": 1500}] | .default_dev = "enp1s0"'
  preflight
  refused "the uplink enp0s31f6 is not the default route's interface (enp1s0)"
}

@test "an uplink that doesn't hold ansible_host is refused" {
  use host-first-run
  vars '.ansible_host = "192.0.2.99"'
  preflight
  refused "the uplink enp0s31f6 does not hold ansible_host 192.0.2.99"
}

@test "an existing checkpoint is refused and printed" {
  use host-first-run
  sc '.checkpoints = ["/org/freedesktop/NetworkManager/Checkpoint/3"]'
  preflight
  refused "a NetworkManager checkpoint exists (/org/freedesktop/NetworkManager/Checkpoint/3)"
}

@test "a target name held by a device no profile holds is refused: a leftover libvirt bridge" {
  use host-first-run
  sc '.devices += [{"name": "br-vlan4000", "kind": "bridge", "mac": "52:54:00:00:00:01", "mtu": 1500}]'
  preflight
  refused "br-vlan4000 exists and is held by no profile, not by the profile autark8s-br-vlan4000"
}

@test "a target name held by a profile without the role's prefix is refused" {
  use host-second-run
  sc '(.profiles[] | select(.name == "autark8s-vlan4000")).name = "vlan4000-by-hand" | (.devices[] | select(.name == "vlan4000")).profile = "vlan4000-by-hand"'
  preflight
  refused "vlan4000 exists and is held by vlan4000-by-hand, not by the profile autark8s-vlan4000"
}

@test "a host in no cluster passes with an empty desired set, and needs no uplink MAC" {
  use host-first-run
  vars '.clusters = [] | del(.uplink_mac)'
  preflight
  passes
  [ "$(result '.uplink')" = enp0s31f6 ]
}

@test "an uplink whose active profile has the role's prefix is refused" {
  use host-first-run
  sc '(.profiles[] | select(.name == "enp0s31f6")) |= (.name = "autark8s-uplink" | .file = "@DIR@/autark8s-uplink.nmconnection")
    | (.devices[] | select(.name == "enp0s31f6")).profile = "autark8s-uplink"'
  preflight
  refused "the uplink's active profile autark8s-uplink has the role's prefix autark8s-"
}

@test "an uplink with no active profile is refused" {
  use host-first-run
  sc 'del((.devices[] | select(.name == "enp0s31f6")).profile)'
  preflight
  refused "the uplink enp0s31f6 has 0 active profiles; it needs exactly one"
}

@test "an interface name over 15 characters is refused" {
  use host-first-run
  vars '.clusters[0].bridge = "br-much-too-long-1" | .clusters[1].bridge = "br-much-too-long-1"'
  preflight
  refused "the interface name br-much-too-long-1 is longer than 15 characters"
}

@test "a host in no cluster and no default route is refused" {
  use host-first-run
  vars '.clusters = [] | del(.uplink_mac)'
  sc 'del(.default_dev)'
  preflight
  refused "no default route"
}

@test "the plan never deletes a prefixed profile on the uplink or a physical NIC, nor one that isn't a bridge or VLAN" {
  use host-first-run
  sc '(.profiles[] | select(.name == "enp0s31f6")) |= (.name = "autark8s-uplink" | .file = "@DIR@/autark8s-uplink.nmconnection")
    | (.devices[] | select(.name == "enp0s31f6")).profile = "autark8s-uplink"
    | .profiles += [{"name": "autark8s-team", "uuid": "00000000-0000-4000-8000-0000000000aa", "type": "team", "file": "@DIR@/autark8s-team.nmconnection"}]'
  python3 -I "$fx/render.py" "$BATS_TEST_TMPDIR/sc.json" "$conn" >"$BATS_TEST_TMPDIR/probe.json"
  run python3 -I - "$repo/ansible/ansible_collections/autark8s/host/plugins/filter" "$BATS_TEST_TMPDIR/probe.json" "$conn" <<'PY'
import json, sys
sys.path.insert(0, sys.argv[1])
import network
observed = network.network_observe(json.load(open(sys.argv[2])))
declared = {"bridges": [], "uplink_mac": None, "ansible_host": "198.51.100.70",
            "connections_dir": sys.argv[3]}
preflight = {"uplink": "enp0s31f6", "uplink_uuid": None, "kept": [], "problems": []}
print(json.dumps(network.network_plan(observed, declared, preflight)["steps"]))
PY
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$output" = "[]" ]
}

@test "the plan never deletes a prefixed bridge stored outside the role's folder, or in a file not named after it" {
  use host-first-run
  vars '.clusters = [] | del(.uplink_mac)'
  sc '.profiles += [
      {"name": "autark8s-br-run", "uuid": "00000000-0000-4000-8000-0000000000b1", "type": "bridge", "file": "/run/NetworkManager/system-connections/autark8s-br-run.nmconnection"},
      {"name": "autark8s-br-other", "uuid": "00000000-0000-4000-8000-0000000000b2", "type": "bridge", "file": "@DIR@/other-name.nmconnection"}]'
  filters
  [ "$(yq -p json '.problems | length' <<<"$output")" = 0 ]
  [ "$(steps)" = "" ]
}

@test "a profile active on a device ip doesn't list is refused, naming both" {
  use host-second-run
  sc '.devices += [{"name": "vnet0", "kind": "tun", "mac": "fe:54:00:20:03:0a", "mtu": 1400, "master": "br-gone"}]
    | .profiles += [{"name": "autark8s-br-gone", "uuid": "00000000-0000-4000-8000-0000000000d1", "type": "bridge", "file": "@DIR@/autark8s-br-gone.nmconnection", "device": "br-gone"}]'
  preflight
  refused "the profile autark8s-br-gone is active on br-gone, which ip doesn't list"
}
