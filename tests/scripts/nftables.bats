#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the nftables role's template, rendered by Ansible on this machine for a host with three clusters, and
# for a host with none.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  out=$BATS_TEST_TMPDIR/autark8s.nft
  export ANSIBLE_CONFIG=$BATS_TEST_TMPDIR/ansible.cfg ANSIBLE_LOCAL_TEMP=$BATS_TEST_TMPDIR/tmp ANSIBLE_PYTHON_INTERPRETER=$(command -v python3)
  : >"$ANSIBLE_CONFIG"
  cat >"$BATS_TEST_TMPDIR/vars.json" <<'EOF'
{
  "ansible_facts": { "default_ipv4": { "interface": "eth9" } },
  "network_uplink": "eth0",
  "ansible_host": "192.0.2.1",
  "clusters": [
    { "name": "c1", "bridge": "br-x", "controlplane_ip": "10.33.1.10" },
    { "name": "c2", "bridge": "br-x", "controlplane_ip": null },
    { "name": "c3", "bridge": "br-y", "controlplane_ip": "10.33.3.10" }
  ]
}
EOF
}

# render: renders the template with vars.json into $out.
render() {
  run ansible localhost -i localhost, -c local -m ansible.builtin.template \
    -a "src=$repo/ansible/roles/nftables/templates/autark8s.nft.j2 dest=$out" \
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

@test "the API and Talos ports are forwarded to the control plane's way-out address, only on this host" {
  render
  pre=$(chain prerouting)
  [[ $pre == *'iifname "eth0" ip daddr 192.0.2.1 tcp dport { 6443, 50000 } dnat ip to 10.33.1.10'* ]]
  [[ $pre == *'dnat ip to 10.33.3.10'* ]]
  [ "$(grep -c dnat <<<"$pre")" = 2 ]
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
