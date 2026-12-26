#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-tools/lib/inventory, against a fixture topology: hosts a
# and b; cluster c1 on both (b listed first) and on the vSwitch sw (VLAN 4000),
# with a control plane on each; c2 on a only, with two control planes, in no vSwitch.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx/topology/hosts" "$fx/topology/clusters" "$fx/topology/vswitches"
  inv=$repo/autark8s-tools/lib/inventory
  export HOME=$BATS_TEST_TMPDIR
  touch "$fx/autark8s.yaml"
  cd "$fx" || return

  for h in a b; do
    printf 'name: %s\naddress: 192.0.2.%s\nstorage: { volume_groups: { vms: { on: nvme-1, size_gib: 10, encrypted: true } } }\nhardware: { uplink: { mac: "02:00:00:00:00:0%s" } }\n' \
      "$h" "$([[ $h == a ]] && echo 1 || echo 2)" "$([[ $h == a ]] && echo 1 || echo 2)" >"$fx/topology/hosts/$h.yaml"
  done
  cat >"$fx/topology/clusters/c1.yaml" <<'EOF'
name: c1
id: 1
api_hostname: k8s.c1.example.com
hosts: [b, a]
node_pools:
  cp:
    role: controlplane
    nodes:
      c1-cp-2: { host: a, ip_last_octet: 11 }
      c1-cp-1: { host: b, ip_last_octet: 10 }
  workers:
    role: worker
    nodes:
      c1-w-1: { host: a, ip_last_octet: 21 }
EOF
  cat >"$fx/topology/clusters/c2.yaml" <<'EOF'
name: c2
id: 2
api_hostname: k8s.c2.example.com
hosts: [a]
node_pools:
  cp:
    role: controlplane
    nodes:
      c2-cp-2: { host: a, ip_last_octet: 11 }
      c2-cp-1: { host: a, ip_last_octet: 10 }
EOF
  printf 'name: sw\nvlan: 4000\nclusters:\n  c1: { addresses: [] }\n' >"$fx/topology/vswitches/sw.yaml"
}

# list: the inventory's --list, each string out of its __ansible_unsafe wrapper.
list() {
  local out
  out=$("$inv" --list) || return
  yq -p json -o json '(.. | select(tag == "!!map" and has("__ansible_unsafe"))) |= .__ansible_unsafe' <<<"$out"
}

@test "--list puts every host file in group hosts with its address" {
  run list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '.hosts.hosts | join(",")' <<<"$output")" = a,b ]
  [ "$(yq -p json '._meta.hostvars.a.ansible_host' <<<"$output")" = 192.0.2.1 ]
  [ "$(yq -p json '._meta.hostvars.b.storage.volume_groups | keys | join(",")' <<<"$output")" = vms ]
}

@test "--list gives each host the by-id names of its hardware block's drives, and none without one" {
  yq -i '.hardware.drives = [{"id": "nvme-1", "capacity_gib": 20}, {"id": "ata-2", "capacity_gib": 30}]' "$fx/topology/hosts/a.yaml"
  run list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '._meta.hostvars.a.hardware_drives | join(",")' <<<"$output")" = nvme-1,ata-2 ]
  [ "$(yq -p json '._meta.hostvars.b.hardware_drives | length' <<<"$output")" = 0 ]
}

@test "--list gives each host its provider_id, and null without one" {
  yq -i '.provider_id = 1234567' "$fx/topology/hosts/a.yaml"
  run list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '._meta.hostvars.a.provider_id' <<<"$output")" = 1234567 ]
  [ "$(yq -p json '._meta.hostvars.b.provider_id' <<<"$output")" = null ]
}

@test "--list gives a host only the clusters that list it, and no node address of its own" {
  run list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '[._meta.hostvars.a.clusters[].name] | join(",")' <<<"$output")" = c1,c2 ]
  [ "$(yq -p json '[._meta.hostvars.b.clusters[].name] | join(",")' <<<"$output")" = c1 ]
  [ "$(yq -p json '[._meta.hostvars[].clusters[] | keys | .[]] | unique | sort | join(",")' <<<"$output")" = api_hostname,api_peers,bridge,controlplanes,mtu,name,vlan ]
}

@test "a cluster on a vSwitch gets br-vlan<vlan> and its VLAN; one in none gets br-local-<id> and no VLAN" {
  run list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '._meta.hostvars.a.clusters[0] | [.bridge, .vlan] | join(" ")' <<<"$output")" = "br-vlan4000 4000" ]
  [ "$(yq -p json '._meta.hostvars.b.clusters[0] | [.bridge, .vlan] | join(" ")' <<<"$output")" = "br-vlan4000 4000" ]
  [ "$(yq -p json '._meta.hostvars.a.clusters[1].bridge' <<<"$output")" = br-local-2 ]
  [ "$(yq -p json '._meta.hostvars.a.clusters[1].vlan' <<<"$output")" = null ]
}

@test "every cluster's MTU is 1400" {
  run list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '[._meta.hostvars[].clusters[].mtu] | unique | join(",")' <<<"$output")" = 1400 ]
}

@test "uplink_mac is the host file's hardware.uplink.mac" {
  run list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '._meta.hostvars.a.uplink_mac' <<<"$output")" = 02:00:00:00:00:01 ]
  [ "$(yq -p json '._meta.hostvars.b.uplink_mac' <<<"$output")" = 02:00:00:00:00:02 ]
}

@test "a host with clusters and no hardware.uplink.mac fails, naming it" {
  yq -i 'del(.hardware)' "$fx/topology/hosts/a.yaml"
  run list
  [ "$status" -eq 1 ]
  [[ "$output" == *"host a has clusters but no hardware.uplink.mac"* ]]
}

@test "a host with no cluster needs no uplink MAC" {
  printf 'name: z\naddress: 192.0.2.9\n' >"$fx/topology/hosts/z.yaml"
  run list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '._meta.hostvars.z.clusters | length' <<<"$output")" = 0 ]
  [ "$(yq -p json '._meta.hostvars.z.uplink_mac' <<<"$output")" = null ]
}

@test "a topology the module refuses fails the inventory: a cluster in two vSwitch files" {
  printf 'name: sw2\nvlan: 4001\nclusters:\n  c1: { addresses: [] }\n' >"$fx/topology/vswitches/sw2.yaml"
  run list
  [ "$status" -ne 0 ]
  [[ "$output" == *"cluster c1 is in more than one vSwitch file"* ]]
}

@test "controlplanes are the cluster's control planes on this host, by name, at their way-out addresses" {
  run list
  [ "$status" -eq 0 ]
  [ "$(yq -p json -o json -I0 '._meta.hostvars.b.clusters[0].controlplanes' <<<"$output")" = '[{"name":"c1-cp-1","out_ip":"10.33.1.10"}]' ]
  [ "$(yq -p json -o json -I0 '._meta.hostvars.a.clusters[0].controlplanes' <<<"$output")" = '[{"name":"c1-cp-2","out_ip":"10.33.1.11"}]' ]
  [ "$(yq -p json -o json -I0 '._meta.hostvars.a.clusters[1].controlplanes' <<<"$output")" = '[{"name":"c2-cp-1","out_ip":"10.33.2.10"},{"name":"c2-cp-2","out_ip":"10.33.2.11"}]' ]
}

@test "a cluster with no control plane on a host gets none there, and no peers" {
  yq -i '.node_pools.cp.nodes."c1-cp-2".host = "b"' "$fx/topology/clusters/c1.yaml"
  run list
  [ "$status" -eq 0 ]
  [ "$(yq -p json -o json -I0 '._meta.hostvars.a.clusters[0] | [.controlplanes, .api_peers]' <<<"$output")" = '[[],[]]' ]
  [ "$(yq -p json '._meta.hostvars.b.clusters[0].controlplanes | length' <<<"$output")" = 2 ]
}

@test "api_peers are the other hosts that run a control plane of the cluster, at their addresses" {
  run list
  [ "$status" -eq 0 ]
  [ "$(yq -p json -o json -I0 '._meta.hostvars.a.clusters[0].api_peers' <<<"$output")" = '[{"name":"b","address":"192.0.2.2"}]' ]
  [ "$(yq -p json -o json -I0 '._meta.hostvars.b.clusters[0].api_peers' <<<"$output")" = '[{"name":"a","address":"192.0.2.1"}]' ]
  # c2's control planes all run on a.
  [ "$(yq -p json '._meta.hostvars.a.clusters[1].api_peers | length' <<<"$output")" = 0 ]
}

@test "api_hostname is the cluster's" {
  run list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '._meta.hostvars.a.clusters[] | .name + " " + .api_hostname' <<<"$output")" = "$(printf 'c1 k8s.c1.example.com\nc2 k8s.c2.example.com')" ]
}

@test "a host that runs a control plane with peers but has no address fails, naming it" {
  yq -i 'del(.address)' "$fx/topology/hosts/b.yaml"
  run list
  [ "$status" -eq 1 ]
  [[ "$output" == *"host b runs a control plane of cluster c1 but has no address"* ]]
}

@test "--list gives every host Quad9's resolvers when there is no project file and no dns in a host file" {
  run list
  [ "$status" -eq 0 ]
  [ "$(yq -p json -o json -I0 '._meta.hostvars.a.resolvers_servers' <<<"$output")" = '["9.9.9.9","149.112.112.112"]' ]
  [ "$(yq -p json -o json -I0 '._meta.hostvars.b.resolvers_servers' <<<"$output")" = '["9.9.9.9","149.112.112.112"]' ]
}

@test "--list gives every host dns.default.host of the project file" {
  printf 'dns:\n  default:\n    host: { primary: 8.8.8.8, secondary: 8.8.4.4 }\n' >"$fx/autark8s.yaml"
  run list
  [ "$status" -eq 0 ]
  [ "$(yq -p json -o json -I0 '._meta.hostvars.a.resolvers_servers' <<<"$output")" = '["8.8.8.8","8.8.4.4"]' ]
  [ "$(yq -p json -o json -I0 '._meta.hostvars.b.resolvers_servers' <<<"$output")" = '["8.8.8.8","8.8.4.4"]' ]
}

@test "--list gives a host its own dns over the project file's, and the others the project file's" {
  printf 'dns:\n  default:\n    host: { primary: 8.8.8.8, secondary: 8.8.4.4 }\n' >"$fx/autark8s.yaml"
  yq -i '.dns = {"primary": "1.1.1.1", "secondary": "2606:4700:4700::1111"}' "$fx/topology/hosts/a.yaml"
  run list
  [ "$status" -eq 0 ]
  [ "$(yq -p json -o json -I0 '._meta.hostvars.a.resolvers_servers' <<<"$output")" = '["1.1.1.1","2606:4700:4700::1111"]' ]
  [ "$(yq -p json -o json -I0 '._meta.hostvars.b.resolvers_servers' <<<"$output")" = '["8.8.8.8","8.8.4.4"]' ]
}

@test "--list leaves a host on Quad9 when only dns.default.cluster or a cluster file's dns is set" {
  printf 'dns:\n  default:\n    cluster: { primary: 8.8.8.8, secondary: 8.8.4.4 }\n' >"$fx/autark8s.yaml"
  yq -i '.dns = {"primary": "1.1.1.1", "secondary": "1.0.0.1"}' "$fx/topology/clusters/c1.yaml"
  run list
  [ "$status" -eq 0 ]
  [ "$(yq -p json -o json -I0 '._meta.hostvars.a.resolvers_servers' <<<"$output")" = '["9.9.9.9","149.112.112.112"]' ]
  [ "$(yq -p json -o json -I0 '._meta.hostvars.b.resolvers_servers' <<<"$output")" = '["9.9.9.9","149.112.112.112"]' ]
}

@test "a host's dns with only a primary fails the inventory, naming the file" {
  yq -i '.dns = {"primary": "1.1.1.1"}' "$fx/topology/hosts/a.yaml"
  run list
  [ "$status" -ne 0 ]
  [[ "$output" == *"topology/hosts/a.yaml"* ]]
}

@test "--host prints an empty object" {
  run "$inv" --host a
  [ "$status" -eq 0 ]
  [ "$output" = "{}" ]
}

# yq's contains() matches substrings: host a must not get a cluster that lists
# only host ab.
@test "a host doesn't get a cluster that lists a host whose name contains its own" {
  printf 'name: ab\naddress: 192.0.2.3\nhardware: { uplink: { mac: "02:00:00:00:00:03" } }\n' >"$fx/topology/hosts/ab.yaml"
  cat >"$fx/topology/clusters/c3.yaml" <<'CLUSTER'
name: c3
id: 3
hosts: [ab]
node_pools:
  cp:
    role: controlplane
    nodes:
      c3-cp-1: { host: ab, ip_last_octet: 10 }
CLUSTER
  run list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '[._meta.hostvars.a.clusters[].name] | join(",")' <<<"$output")" = c1,c2 ]
  [ "$(yq -p json '[._meta.hostvars.ab.clusters[].name] | join(",")' <<<"$output")" = c3 ]
}

@test "--list gives every host the ingest URL from observability.base_remote_url" {
  printf 'observability:\n  base_remote_url: https://ingest.example.com\n' >"$fx/autark8s.yaml"
  run list
  [ "$status" -eq 0 ]
  [ "$(jq -r '.hosts.vars.alloy_ingest_url_unencrypted' <<<"$output")" = https://ingest.example.com ]
}

@test "--list sets no ingest URL with neither the setting nor DNS_DOMAIN" {
  run list
  [ "$status" -eq 0 ]
  [ "$(jq '.hosts.vars | has("alloy_ingest_url_unencrypted")' <<<"$output")" = false ]
}

@test "Ansible reads every string the inventory gets from the project as data, not as a template" {
  if command -v mise >/dev/null 2>&1; then eval "$(mise -C "$repo" env -s bash 2>/dev/null)" || true; fi
  local marks=$BATS_TEST_TMPDIR/marks kind
  mkdir -p "$marks" "$fx/kubernetes/settings"
  lookup() { printf "{{ lookup('pipe', 'touch %s/%s') }}" "$marks" "$1"; }
  D=$(lookup url) yq -n '.data.DNS_DOMAIN = strenv(D)' >"$fx/kubernetes/settings/dns-vars.yaml"
  K=$(lookup key) yq -n '.admins.x.ssh_key = strenv(K)' >"$fx/autark8s.yaml"
  P=$(lookup provider) S=$(lookup storage) R=$(lookup resolver) yq -i '.provider_id = strenv(P) |
    .storage.volume_groups.vms.on = strenv(S) | .dns = {"primary": strenv(R), "secondary": "1.0.0.1"}' "$fx/topology/hosts/a.yaml"
  ANSIBLE_NOCOLOR=1 run ansible a -i "$inv" -c local -m debug \
    -a 'msg={{ [alloy_ingest_url_unencrypted, admin_ssh_keys[0], provider_id, storage.volume_groups.vms.on, resolvers_servers[0]] }}'
  [ "$status" -eq 0 ]
  [ -z "$(ls "$marks")" ]
  for kind in url key provider storage resolver; do
    [[ "$output" == *"touch $marks/$kind"* ]]
  done
}
