#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the network role's activation (tasks/activate.yml, step.yml, conform.yml), run by Ansible on this
# machine with stub nmcli, busctl and ip first on PATH. The stubs record their arguments and answer the probe from
# a "before" scenario until the first nmcli step that changes something, then from an "after" one. Nothing touches
# the machine's network.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$repo/tests/scripts/fixtures/network
  ANSIBLE_PYTHON_INTERPRETER=$(command -v python3)
  export ANSIBLE_CONFIG=$BATS_TEST_TMPDIR/ansible.cfg ANSIBLE_LOCAL_TEMP=$BATS_TEST_TMPDIR/tmp ANSIBLE_PYTHON_INTERPRETER
  export ANSIBLE_COLLECTIONS_PATH=$repo/ansible:$repo/ansible/collections
  : >"$ANSIBLE_CONFIG"
  conn=$BATS_TEST_TMPDIR/conn
  stub=$BATS_TEST_TMPDIR/stub
  sys=$BATS_TEST_TMPDIR/sys
  mkdir -p "$conn" "$stub/bin" "$sys/enp0s31f6/device" "$sys/lo"
  cp "$fx/host.vars.json" "$BATS_TEST_TMPDIR/vars.json"
  cp "$fx/host-first-run.json" "$BATS_TEST_TMPDIR/before.json"
  cp "$fx/host-second-run.json" "$BATS_TEST_TMPDIR/after.json"
  export STUB=$stub
  # The profiles' UUIDs, which the role derives from their names (to_uuid).
  br4000=a179803e-274c-525b-9225-abd557b7538a vlan4000=72c6eb5c-964a-5742-9c08-888ad53c535e
  br3=2fcc13ed-765e-561d-a049-a62c59f9eb17 br4=23438508-ac46-5b2f-a970-de1c0511808a
  write_stubs
  cat >"$BATS_TEST_TMPDIR/play.yml" <<'EOF'
- name: Network
  hosts: localhost
  gather_facts: false
  tasks:
    - name: Run the role's steps after its host-wide files
      ansible.builtin.include_role:
        name: autark8s.host.network
        tasks_from: "{{ item }}"
      loop: [probe, preflight, render, activate, conform]
EOF
}

write_stubs() {
  cat >"$stub/bin/nmcli" <<'EOF'
#!/usr/bin/env bash
echo "nmcli $*" >> "$STUB/calls"
state=$(cat "$STUB/state")
case "$*" in
  "-t -f GENERAL.DEVICE,GENERAL.TYPE,GENERAL.CON-UUID device show") cat "$STUB/$state/devices" ;;
  "-t -f NAME,UUID,TYPE,DEVICE,FILENAME connection show") cat "$STUB/$state/connections" ;;
  "connection load "*) ;;
  "--wait 15 device reapply "*)
    if [[ -e $STUB/refuse-reapply ]]; then
      echo "Error: Reapplying connection to device '${@: -1}' failed: Can't reapply changes to '802-3-ethernet.cloned-mac-address' setting" >&2
      exit 1
    fi
    echo after > "$STUB/state" ;;
  "--wait 15 connection up "*) echo after > "$STUB/state" ;;
  "--wait 15 connection delete uuid "*)
    # Deleting a profile removes its file.
    rm -f -- "$(awk -F: -v u="${@: -1}" '$2 == u { print $5 }' "$STUB/before/connections")"
    echo after > "$STUB/state" ;;
  *) echo "stub nmcli: unexpected arguments: $*" >&2; exit 2 ;;
esac
EOF
  cat >"$stub/bin/busctl" <<'EOF'
#!/usr/bin/env bash
echo "busctl $*" >> "$STUB/calls"
nm="org.freedesktop.NetworkManager /org/freedesktop/NetworkManager org.freedesktop.NetworkManager"
case "$*" in
  "get-property $nm Checkpoints") cat "$STUB/$(cat "$STUB/state")/checkpoints" ;;
  "call $nm CheckpointCreate aouu 0 "*) echo 'o "/org/freedesktop/NetworkManager/Checkpoint/7"' ;;
  "call $nm CheckpointDestroy o "*)
    if [[ -e $STUB/fail-destroy ]]; then echo "Call failed: The checkpoint was not found" >&2; exit 1; fi ;;
  "call $nm CheckpointRollback o "*) echo 'a{su} 1 "/org/freedesktop/NetworkManager/Devices/2" 0' ;;
  *) echo "stub busctl: unexpected arguments: $*" >&2; exit 2 ;;
esac
EOF
  cat >"$stub/bin/ip" <<'EOF'
#!/usr/bin/env bash
echo "ip $*" >> "$STUB/calls"
case "$*" in
  "-j -d addr show") cat "$STUB/$(cat "$STUB/state")/links" ;;
  "-j -4 route show default") cat "$STUB/$(cat "$STUB/state")/routes" ;;
  *) echo "stub ip: unexpected arguments: $*" >&2; exit 2 ;;
esac
EOF
  chmod +x "$stub/bin/"*
}

before() { yq -i -p json -o json "$1" "$BATS_TEST_TMPDIR/before.json"; }
after() { yq -i -p json -o json "$1" "$BATS_TEST_TMPDIR/after.json"; }
vars() { yq -i -p json -o json "$1" "$BATS_TEST_TMPDIR/vars.json"; }

# stage <name> <scenario>: renders a scenario's probe outputs into the stub's folder <name>.
stage() {
  local key
  python3 -I "$fx/render.py" "$2" "$conn" >"$stub/$1.json"
  mkdir -p "$stub/$1"
  for key in devices connections checkpoints links routes; do
    yq -p json -r ".$key" "$stub/$1.json" >"$stub/$1/$key"
  done
}

# play [args]: stages both scenarios, then runs the role's steps; $output is Ansible's, $stub/calls the commands.
play() {
  stage before "$BATS_TEST_TMPDIR/before.json"
  stage after "$BATS_TEST_TMPDIR/after.json"
  echo before >"$stub/state"
  : >"$stub/calls"
  PATH="$stub/bin:$PATH" run ansible-playbook -i localhost, -c local "$BATS_TEST_TMPDIR/play.yml" "$@" \
    -e "@$BATS_TEST_TMPDIR/vars.json" -e "network_connections_dir=$conn" -e "network_sysfs_dir=$sys"
}

# line <pattern>: the number of the first recorded command matching the extended regex, or 0.
line() { { grep -nE -m1 -- "$1" "$stub/calls" || echo 0; } | cut -d: -f1; }
# last <pattern>: the number of the last recorded command matching it, or 0.
last() { { grep -nE -- "$1" "$stub/calls" || echo 0; } | tail -1 | cut -d: -f1; }
# calls <pattern>: how many recorded commands match it.
calls() { grep -cE -- "$1" "$stub/calls" || true; }

passes() { [ "$status" -eq 0 ] || {
  echo "$output"
  cat "$stub/calls"; return 1
}; }
fails() { [ "$status" -ne 0 ] || {
  echo "the play should have failed"
  cat "$stub/calls"; return 1
}; }

@test "a first run creates the checkpoint with flags 6 before any change, and destroys it only after a verify that passed" {
  play
  passes
  create=$(line 'CheckpointCreate aouu 0 [0-9]+ 6$')
  [ "$create" -gt 0 ]
  [ "$(calls 'CheckpointCreate aouu 0 100 6$')" = 1 ]
  first=$(line 'connection up|device reapply|connection delete')
  [ "$first" -gt "$create" ]
  [ "$(line "connection up uuid $br4000")" -lt "$(line "connection up uuid $vlan4000")" ]
  # The verify step reads the devices again after the last step, then the checkpoint is destroyed.
  [ "$(last 'ip -j -d addr show')" -gt "$(last 'connection up|device reapply|connection delete')" ]
  [ "$(line 'CheckpointDestroy o /org/freedesktop/NetworkManager/Checkpoint/7')" -gt "$(last 'ip -j -d addr show')" ]
  [ "$(calls 'CheckpointRollback')" = 0 ]
  [ "$(calls '^nmcli connection load ')" = 2 ]
  [ "$(calls 'connection reload')" = 0 ]
}

@test "a verify that fails rolls back and fails the play, without destroying the checkpoint" {
  cp "$BATS_TEST_TMPDIR/before.json" "$BATS_TEST_TMPDIR/after.json"
  play
  fails
  [[ "$output" == *"After activation: br-vlan4000 is missing"* ]]
  [[ "$output" == *"rolled back to the checkpoint"* ]]
  [ "$(line 'CheckpointRollback o /org/freedesktop/NetworkManager/Checkpoint/7')" -gt "$(line 'connection up')" ]
  [ "$(calls 'CheckpointDestroy')" = 0 ]
}

@test "a CheckpointDestroy that fails fails the play" {
  touch "$stub/fail-destroy"
  play
  fails
  [[ "$output" == *"Destroying the checkpoint /org/freedesktop/NetworkManager/Checkpoint/7 failed"* ]]
  [[ "$output" == *"its rollback may"* ]]
}

@test "observed state that matches and unchanged files make no checkpoint, and a second run changes nothing" {
  cp "$BATS_TEST_TMPDIR/after.json" "$BATS_TEST_TMPDIR/before.json"
  play
  passes
  play
  passes
  [ "$(calls '^busctl call')" = 0 ]
  [ "$(calls 'connection up|device reapply|connection delete')" = 0 ]
  [[ "$output" == *"changed=0"* ]]
}

@test "files unchanged but the bridge missing still activates: a rerun after an interrupted run" {
  cp "$BATS_TEST_TMPDIR/after.json" "$BATS_TEST_TMPDIR/before.json"
  play
  passes
  # The files are on disk and loaded, but the devices never came up.
  cp "$fx/host-second-run.json" "$BATS_TEST_TMPDIR/before.json"
  before 'del(.devices[] | select(.name == "br-vlan4000" or .name == "vlan4000"))'
  play
  passes
  [ "$(calls 'CheckpointCreate')" = 1 ]
  [ "$(line "connection up uuid $br4000")" -gt "$(line 'CheckpointCreate')" ]
  [ "$(line 'CheckpointDestroy')" -gt 0 ]
}

@test "an address change on a bridge with a VM port reapplies it" {
  cp "$BATS_TEST_TMPDIR/after.json" "$BATS_TEST_TMPDIR/before.json"
  play
  passes
  before '.devices += [{"name": "vnet0", "kind": "tun", "mac": "fe:54:00:20:03:0a", "mtu": 1400, "master": "br-vlan4000"}]
    | (.devices[] | select(.name == "br-vlan4000")).inet = ["10.32.3.1/24"]'
  after '.devices += [{"name": "vnet0", "kind": "tun", "mac": "fe:54:00:20:03:0a", "mtu": 1400, "master": "br-vlan4000"}]'
  play
  passes
  [ "$(calls 'device reapply br-vlan4000')" = 1 ]
  [ "$(calls 'connection up')" = 0 ]
}

@test "a refused reapply on a bridge with a VM port fails without bringing it up, and rolls back" {
  cp "$BATS_TEST_TMPDIR/after.json" "$BATS_TEST_TMPDIR/before.json"
  play
  passes
  before '.devices += [{"name": "vnet0", "kind": "tun", "mac": "fe:54:00:20:03:0a", "mtu": 1400, "master": "br-vlan4000"}]
    | (.devices[] | select(.name == "br-vlan4000")).mtu = 1500'
  touch "$stub/refuse-reapply"
  play
  fails
  [[ "$output" == *"NetworkManager refused to reapply br-vlan4000"* ]]
  [[ "$output" == *"cloned-mac-address"* ]]
  [[ "$output" == *"vnet0"* ]]
  [ "$(calls 'connection up')" = 0 ]
  [ "$(calls 'CheckpointRollback')" = 1 ]
}

@test "a refused reapply on a bridge with no external port falls back to bringing it up" {
  cp "$BATS_TEST_TMPDIR/after.json" "$BATS_TEST_TMPDIR/before.json"
  play
  passes
  before '(.devices[] | select(.name == "br-vlan4000")).mtu = 1500'
  touch "$stub/refuse-reapply"
  play
  passes
  [ "$(line "connection up uuid $br4000")" -gt "$(line 'device reapply br-vlan4000')" ]
  [ "$(last "connection up uuid $vlan4000")" -gt "$(line "connection up uuid $br4000")" ]
}

@test "--check shows the changes and makes none: no load, no checkpoint, no step, no file" {
  play --check --diff
  passes
  [ "$(calls '^busctl call')" = 0 ]
  [ "$(calls 'connection load|connection up|device reapply|connection delete')" = 0 ]
  [ -z "$(ls "$conn")" ]
  [[ "$output" == *"br-vlan4000 is missing"* ]]
  [[ "$output" == *"method=disabled"* ]]
}

@test "a cluster moving off the vSwitch: the old bridge and its VLAN port are deleted before the new bridges come up" {
  cp "$BATS_TEST_TMPDIR/after.json" "$BATS_TEST_TMPDIR/before.json"
  play
  passes
  vars '.clusters[0].bridge = "br-local-4" | .clusters[0].vlan = null | .clusters[1].bridge = "br-local-3" | .clusters[1].vlan = null'
  cp "$fx/host-first-run.json" "$BATS_TEST_TMPDIR/after.json"
  after '.devices += [
      {"name": "br-local-3", "kind": "bridge", "mac": "6a:00:00:00:00:03", "mtu": 1400, "profile": "autark8s-br-local-3"},
      {"name": "br-local-4", "kind": "bridge", "mac": "6a:00:00:00:00:04", "mtu": 1400, "profile": "autark8s-br-local-4"}]
    | .profiles += [
      {"name": "autark8s-br-local-3", "uuid": "00000000-0000-4000-8000-000000000003", "type": "bridge", "file": "@DIR@/autark8s-br-local-3.nmconnection"},
      {"name": "autark8s-br-local-4", "uuid": "00000000-0000-4000-8000-000000000004", "type": "bridge", "file": "@DIR@/autark8s-br-local-4.nmconnection"}]'
  play
  passes
  [ "$(calls 'connection delete uuid a179803e-274c-525b-9225-abd557b7538a')" = 1 ]
  [ "$(calls 'connection delete uuid 72c6eb5c-964a-5742-9c08-888ad53c535e')" = 1 ]
  [ "$(last 'connection delete')" -lt "$(line "connection up uuid $br3")" ]
  [ "$(line "connection up uuid $br4")" -gt 0 ]
}

@test "a leftover bridge with a VM port is kept, warned about and stripped first; its VLAN port is deleted" {
  cp "$BATS_TEST_TMPDIR/after.json" "$BATS_TEST_TMPDIR/before.json"
  play
  passes
  vars '.clusters[0].bridge = "br-local-4" | .clusters[0].vlan = null | .clusters[1].bridge = "br-local-3" | .clusters[1].vlan = null'
  vnet='{"name": "vnet0", "kind": "tun", "mac": "fe:54:00:20:03:0a", "mtu": 1400, "master": "br-vlan4000"}'
  before ".devices += [$vnet]"
  cp "$fx/host-first-run.json" "$BATS_TEST_TMPDIR/after.json"
  after ".devices += [$vnet,
      {\"name\": \"br-vlan4000\", \"kind\": \"bridge\", \"mac\": \"6a:00:00:00:00:27\", \"mtu\": 1400, \"profile\": \"autark8s-br-vlan4000\"},
      {\"name\": \"br-local-3\", \"kind\": \"bridge\", \"mac\": \"6a:00:00:00:00:03\", \"mtu\": 1400, \"profile\": \"autark8s-br-local-3\"},
      {\"name\": \"br-local-4\", \"kind\": \"bridge\", \"mac\": \"6a:00:00:00:00:04\", \"mtu\": 1400, \"profile\": \"autark8s-br-local-4\"}]
    | .profiles += [
      {\"name\": \"autark8s-br-vlan4000\", \"uuid\": \"a179803e-274c-525b-9225-abd557b7538a\", \"type\": \"bridge\", \"file\": \"@DIR@/autark8s-br-vlan4000.nmconnection\"},
      {\"name\": \"autark8s-br-local-3\", \"uuid\": \"00000000-0000-4000-8000-000000000003\", \"type\": \"bridge\", \"file\": \"@DIR@/autark8s-br-local-3.nmconnection\"},
      {\"name\": \"autark8s-br-local-4\", \"uuid\": \"00000000-0000-4000-8000-000000000004\", \"type\": \"bridge\", \"file\": \"@DIR@/autark8s-br-local-4.nmconnection\"}]"
  play
  passes
  [[ "$output" == *"WARNING: br-vlan4000 is kept, stripped of its addresses, because ports are still attached: vnet0"* ]]
  [ "$(line 'device reapply br-vlan4000')" -lt "$(line "connection up uuid $br3")" ]
  [ "$(calls 'connection delete uuid 72c6eb5c-964a-5742-9c08-888ad53c535e')" = 1 ]
  [ "$(calls 'connection delete uuid a179803e-274c-525b-9225-abd557b7538a')" = 0 ]
}

@test "a host in no cluster deletes the role's leftover profiles" {
  cp "$BATS_TEST_TMPDIR/after.json" "$BATS_TEST_TMPDIR/before.json"
  play
  passes
  vars '.clusters = [] | del(.uplink_mac)'
  cp "$fx/host-first-run.json" "$BATS_TEST_TMPDIR/after.json"
  play
  passes
  [ "$(calls 'connection delete uuid')" = 2 ]
  [ "$(calls 'connection up')" = 0 ]
}

@test "a leftover file NetworkManager never loaded doesn't fail the verify, and is removed after the activation" {
  printf '[connection]\nid=autark8s-br-old\ntype=bridge\n' >"$conn/autark8s-br-old.nmconnection"
  play
  passes
  [ "$(calls 'CheckpointDestroy')" = 1 ]
  [ ! -e "$conn/autark8s-br-old.nmconnection" ]
}

@test "a default route that left the uplink fails the verify and rolls back" {
  after '.default_dev = "vlan4000"'
  play
  fails
  [[ "$output" == *"the default route is on vlan4000, not on the uplink enp0s31f6"* ]]
  [ "$(calls 'CheckpointRollback')" = 1 ]
  [ "$(calls 'CheckpointDestroy')" = 0 ]
}
