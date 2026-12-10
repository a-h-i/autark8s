#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the network role's keyfiles (tasks/render.yml), rendered by Ansible on this machine into the test's
# folder after the preflight, from a scenario in fixtures/network/. Nothing touches the machine's network.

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
  cp "$fx/host-first-run.json" "$BATS_TEST_TMPDIR/sc.json"
  uuid=2b7e1f1c-6a4b-4d6e-9a51-0c6a3f5e7d10
  cat >"$BATS_TEST_TMPDIR/play.yml" <<'EOF'
- name: Render
  hosts: localhost
  gather_facts: false
  tasks:
    - name: Run the preflight
      ansible.builtin.include_role:
        name: autark8s.host.network
        tasks_from: preflight
    - name: Render the keyfiles
      ansible.builtin.include_role:
        name: autark8s.host.network
        tasks_from: render
    - name: Save what changed
      ansible.builtin.copy:
        content: "{{ network_changed | to_nice_json }}"
        dest: "{{ result }}"
        mode: "0600"
EOF
}

sc() { yq -i -p json -o json "$1" "$BATS_TEST_TMPDIR/sc.json"; }
vars() { yq -i -p json -o json "$1" "$BATS_TEST_TMPDIR/vars.json"; }

# render: runs the preflight and the render; the keyfiles land in $conn, the changed profiles in result.json.
render() {
  python3 -I "$fx/render.py" "$BATS_TEST_TMPDIR/sc.json" "$conn" >"$BATS_TEST_TMPDIR/probe.json"
  yq -p json -o json '{"network_probe": .}' "$BATS_TEST_TMPDIR/probe.json" >"$BATS_TEST_TMPDIR/probe-vars.json"
  run ansible-playbook -i localhost, -c local "$BATS_TEST_TMPDIR/play.yml" \
    -e "@$BATS_TEST_TMPDIR/vars.json" -e "@$BATS_TEST_TMPDIR/probe-vars.json" \
    -e "network_connections_dir=$conn" -e "result=$BATS_TEST_TMPDIR/result.json"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

# value <file> <group> <key>: the key's value in a keyfile group.
value() { awk -F= -v g="[$2]" -v k="$3" '/^\[/ { in_g = ($0 == g) } in_g && $1 == k { print substr($0, length(k) + 2) }' "$1"; }

# mode <file>: the file's permission bits in octal (GNU stat -c, else BSD stat -f).
mode() { stat -c %a "$1" 2>/dev/null || stat -f %Lp "$1"; }

# offline <file>: nmcli validates the keyfile without a daemon and prints it back.
offline() { nmcli --offline connection modify connection.autoconnect yes <"$1"; }

@test "two clusters on one vSwitch give one bridge file with no IPv4 and one VLAN file on the uplink's profile" {
  render
  # shellcheck disable=SC2012 # the names are plain
  [ "$(ls "$conn" | sort | tr '\n' ' ')" = "autark8s-br-vlan4000.nmconnection autark8s-vlan4000.nmconnection " ]
  b=$conn/autark8s-br-vlan4000.nmconnection
  [ "$(value "$b" connection type)" = bridge ]
  [ "$(value "$b" connection interface-name)" = br-vlan4000 ]
  [ "$(value "$b" bridge stp)" = false ]
  [ "$(value "$b" ethernet mtu)" = 1400 ]
  [ "$(value "$b" ethernet cloned-mac-address)" = stable ]
  [ "$(value "$b" ipv4 method)" = disabled ]
  [ "$(value "$b" ipv4 address1)" = "" ]
  [ "$(value "$b" ipv6 method)" = disabled ]
  v=$conn/autark8s-vlan4000.nmconnection
  [ "$(value "$v" connection type)" = vlan ]
  [ "$(value "$v" connection interface-name)" = vlan4000 ]
  [ "$(value "$v" connection controller)" = br-vlan4000 ]
  [ "$(value "$v" connection port-type)" = bridge ]
  [ "$(value "$v" vlan id)" = 4000 ]
  [ "$(value "$v" vlan parent)" = "$uuid" ]
  [ "$(value "$v" ethernet mtu)" = 1400 ]
}

@test "a cluster in no vSwitch gives a bridge file and no VLAN file" {
  vars '.clusters = [{"name": "ci", "bridge": "br-local-2", "vlan": null, "mtu": 1400, "controlplane_ip": "10.33.2.10"}]'
  render
  [ "$(ls "$conn")" = autark8s-br-local-2.nmconnection ]
  [ "$(value "$conn/autark8s-br-local-2.nmconnection" ipv4 method)" = disabled ]
}

@test "no file is an ethernet profile, or names the uplink or its MAC" {
  render
  for f in "$conn"/*; do
    [ "$(value "$f" connection type)" != 802-3-ethernet ]
    [ "$(value "$f" connection type)" != ethernet ]
    content=$(<"$f")
    if [[ ${content,,} == *enp0s31f6* || ${content,,} == *00:00:5e:00:53:d1* ]]; then
      echo "$f names the uplink or its MAC"
      return 1
    fi
  done
}

@test "the keyfiles are mode 0600, and a second render changes nothing" {
  render
  [ "$(mode "$conn"/autark8s-br-vlan4000.nmconnection) $(mode "$conn"/autark8s-vlan4000.nmconnection)" = "600 600" ]
  [ "$(yq -p json 'sort | join(",")' "$BATS_TEST_TMPDIR/result.json")" = autark8s-br-vlan4000,autark8s-vlan4000 ]
  render
  [ "$(yq -p json 'length' "$BATS_TEST_TMPDIR/result.json")" = 0 ]
}

@test "a leftover bridge with VM ports gets a stripped file: no addresses, IPv4 off" {
  cp "$fx/host-second-run.json" "$BATS_TEST_TMPDIR/sc.json"
  sc '.devices += [{"name": "vnet0", "kind": "tun", "mac": "fe:54:00:20:03:0a", "mtu": 1400, "master": "br-vlan4000"}]'
  vars '.clusters[0].bridge = "br-local-4" | .clusters[0].vlan = null | .clusters[1].bridge = "br-local-3" | .clusters[1].vlan = null'
  render
  b=$conn/autark8s-br-vlan4000.nmconnection
  [ "$(value "$b" ipv4 method)" = disabled ]
  [ "$(value "$b" ipv4 address1)" = "" ]
  [ "$(value "$b" bridge stp)" = false ]
  [ -f "$conn/autark8s-br-local-3.nmconnection" ]
  [ ! -e "$conn/autark8s-vlan4000.nmconnection" ]
}

@test "nmcli accepts every keyfile offline" {
  command -v nmcli >/dev/null || skip "no nmcli"
  render
  for f in "$conn"/*; do
    run offline "$f"
    [ "$status" -eq 0 ] || {
      echo "$f: $output"; return 1
    }
  done
}

@test "nmcli rejects the VLAN file without its parent, so the offline check can fail" {
  command -v nmcli >/dev/null || skip "no nmcli"
  render
  grep -v '^parent=' "$conn/autark8s-vlan4000.nmconnection" >"$BATS_TEST_TMPDIR/no-parent.nmconnection"
  run offline "$BATS_TEST_TMPDIR/no-parent.nmconnection"
  [ "$status" -ne 0 ]
  [[ "$output" == *"vlan.parent: property is not specified"* ]]
}
