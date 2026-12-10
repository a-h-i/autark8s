#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the nftables role's template, rendered by Ansible on this machine for a host with three clusters, two
# with a control plane on it, and for a host with none; and for the earlier names the role cleans up after.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  out=$BATS_TEST_TMPDIR/autark8s.nft
  ANSIBLE_PYTHON_INTERPRETER=$(command -v python3)
  export ANSIBLE_CONFIG=$BATS_TEST_TMPDIR/ansible.cfg ANSIBLE_LOCAL_TEMP=$BATS_TEST_TMPDIR/tmp ANSIBLE_PYTHON_INTERPRETER
  export ANSIBLE_COLLECTIONS_PATH=$repo/ansible:$repo/ansible/collections
  : >"$ANSIBLE_CONFIG"
  cat >"$BATS_TEST_TMPDIR/vars.json" <<'EOF'
{
  "ansible_facts": { "default_ipv4": { "interface": "eth9" } },
  "network_uplink": "eth0",
  "ansible_host": "192.0.2.1",
  "clusters": [
    { "name": "c1", "bridge": "br-x", "controlplanes": [{ "name": "c1-cp-1", "out_ip": "10.33.1.10" }] },
    { "name": "c2", "bridge": "br-x", "controlplanes": [] },
    { "name": "c3", "bridge": "br-y", "controlplanes": [{ "name": "c3-cp-1", "out_ip": "10.33.3.10" }] }
  ]
}
EOF
}

# render: renders the template with vars.json into $out.
render() {
  run ansible localhost -i localhost, -c local -m ansible.builtin.template \
    -a "src=$repo/ansible/ansible_collections/autark8s/host/roles/nftables/templates/autark8s.nft.j2 dest=$out" \
    -e "@$BATS_TEST_TMPDIR/vars.json"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

# chain <name>: the rules of one chain in the rendered file.
chain() { awk -v c="chain $1 {" '$0 ~ c { on = 1; next } on && /^  }/ { on = 0 } on' "$out"; }

# admits_ssh: the input chain accepts established traffic and SSH before any rule that depends on data.
admits_ssh() {
  local input
  input=$(chain input)
  [ "$(sed -n 2p <<<"$input" | xargs)" = "ct state established,related accept" ]
  [[ $input == *"tcp dport 22 accept"* ]]
}

@test "no input rule admits DNS or DHCP from a bridge" {
  render
  input=$(chain input)
  if [[ $input == *"53"* || $input == *"67"* || $input == *"br-"* ]]; then
    echo "$input"
    return 1
  fi
}

@test "one forward rule, from the way-out bridges, to no private destination, out of the uplink, whatever the clusters" {
  render
  fwd=$(chain forward)
  [[ $fwd == *'iifname "br-out-*" ip saddr 10.33.0.0/16 oifname "eth0" ip daddr != { 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16 } accept'* ]]
  [ "$(grep -c 'iifname "' <<<"$fwd")" = 1 ]
  yq -i -p json -o json '.clusters = []' "$BATS_TEST_TMPDIR/vars.json"
  render
  [ "$(chain forward | grep -c 'iifname "br-out-\*"')" = 1 ]
}

@test "the way-out networks are masqueraded out of the uplink only, by one rule" {
  render
  post=$(chain postrouting)
  [[ $post == *'ip saddr 10.33.0.0/16 oifname "eth0" masquerade'* ]]
  [ "$(grep -c masquerade <<<"$post")" = 1 ]
}

@test "the API and Talos ports are accepted on the host's address from the uplink, once, on a host with control planes" {
  render
  input=$(chain input)
  [[ $input == *'iifname "eth0" ip daddr 192.0.2.1 tcp dport { 6443, 50000 } accept'* ]]
  [ "$(grep -c 6443 <<<"$input")" = 1 ]
  if grep -q dnat "$out"; then
    echo "nothing is forwarded to a control plane"
    return 1
  fi
}

@test "a host with no control plane accepts neither API port" {
  yq -i -p json -o json '.clusters[].controlplanes = []' "$BATS_TEST_TMPDIR/vars.json"
  render
  if grep -E -q '6443|50000' "$out"; then
    grep -E '6443|50000' "$out"
    return 1
  fi
}

@test "the uplink is the network role's, not the default route's fact" {
  render
  if grep -q eth9 "$out"; then
    echo "the template used ansible_facts.default_ipv4"
    return 1
  fi
}

@test "the input chain admits established traffic and SSH first, with clusters and without" {
  render
  admits_ssh
  yq -i -p json -o json '.clusters = []' "$BATS_TEST_TMPDIR/vars.json"
  render
  admits_ssh
}

@test "nft accepts the rendered file, checked in a private network namespace" {
  unshare -rn true 2>/dev/null || skip "no unprivileged user and network namespaces for nft -c"
  render
  run unshare -rn nft -c -f "$out"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

@test "an earlier name's table is deleted in the same file that loads the role's own, whether or not it exists" {
  yq -i -p json -o json '.nftables_earlier_names = ["oldname"]' "$BATS_TEST_TMPDIR/vars.json"
  render
  [ "$(sed -n '/^table inet autark8s$/,/^$/p' "$out" | xargs)" = "table inet autark8s delete table inet autark8s table inet oldname delete table inet oldname" ]
  unshare -rn true 2>/dev/null || skip "no unprivileged user and network namespaces for nft -c"
  run unshare -rn nft -c -f "$out"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

@test "with no earlier name, the ruleset names no other table" {
  render
  [ "$(grep -c '^table inet ' "$out")" = 2 ]
  [ "$(grep '^table inet \|^delete table' "$out" | grep -vc autark8s)" = 0 ]
}

# earlier <names as JSON>: runs the role's earlier-name tasks on this machine in check mode.
earlier() {
  cat >"$BATS_TEST_TMPDIR/earlier.yml" <<'PLAY'
- name: Earlier names
  hosts: localhost
  gather_facts: false
  tasks:
    - name: The role's earlier-name tasks
      ansible.builtin.include_tasks: "{{ repo }}/ansible/ansible_collections/autark8s/host/roles/nftables/tasks/earlier.yml"
PLAY
  run ansible-playbook --check -i localhost, -c local "$BATS_TEST_TMPDIR/earlier.yml" -e "repo=$repo" \
    -e "{\"nftables_earlier_names\": $1}"
}

@test "an earlier name's unit and file are what the tasks remove" {
  earlier '["oldname"]'
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [[ $output == *"item=/etc/systemd/system/oldname-firewall.service"* ]]
  [[ $output == *"item=/etc/nftables.d/oldname.nft"* ]]
  [[ $output == *"Stop and disable the firewall units of earlier names"* ]]
}

@test "the role's own name, or one that isn't a name, is refused before any change" {
  for names in '["autark8s"]' '["ok", "../etc"]' '"oldname"'; do
    earlier "$names"
    [ "$status" -ne 0 ]
    [[ $output == *"must not hold autark8s"* ]]
    [[ $output != *"Find the firewall units"* ]]
  done
}
