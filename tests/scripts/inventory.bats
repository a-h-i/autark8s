#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for ansible/inventory/topology.sh, against a fixture topology: hosts a
# and b; cluster c1 on both (b listed first) and on the vSwitch sw (VLAN 4000),
# with its first control plane on b; c2 on a only, in no vSwitch.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx/scripts" "$fx/ansible/inventory" "$fx/topology/hosts" "$fx/topology/clusters" "$fx/topology/vswitches"
  cp "$repo/scripts/lib.sh" "$fx/scripts/lib.sh"
  cp "$repo/ansible/inventory/topology.sh" "$fx/ansible/inventory/topology.sh" 2>/dev/null || true
  inv=$fx/ansible/inventory/topology.sh

  for h in a b; do
    printf 'name: %s\naddress: 192.0.2.%s\nstorage: { volume_groups: { vms: { on: nvme-1, size_gib: 10, encrypted: true } } }\nhardware: { uplink: { mac: "02:00:00:00:00:0%s" } }\n' \
      "$h" "$([[ $h == a ]] && echo 1 || echo 2)" "$([[ $h == a ]] && echo 1 || echo 2)" > "$fx/topology/hosts/$h.yaml"
  done
  cat > "$fx/topology/clusters/c1.yaml" <<'EOF'
name: c1
id: 1
hosts: [b, a]
node_pools:
  cp:
    role: controlplane
    nodes:
      c1-cp-1: { host: b, ip_last_octet: 10 }
  workers:
    role: worker
    nodes:
      c1-w-1: { host: a, ip_last_octet: 21 }
EOF
  cat > "$fx/topology/clusters/c2.yaml" <<'EOF'
name: c2
id: 2
hosts: [a]
node_pools:
  cp:
    role: controlplane
    nodes:
      c2-cp-2: { host: a, ip_last_octet: 11 }
      c2-cp-1: { host: a, ip_last_octet: 10 }
EOF
  printf 'name: sw\nvlan: 4000\nclusters:\n  c1: { addresses: [] }\n' > "$fx/topology/vswitches/sw.yaml"
}

@test "--list puts every host file in group hosts with its address" {
  run "$inv" --list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '.hosts.hosts | join(",")' <<<"$output")" = a,b ]
  [ "$(yq -p json '._meta.hostvars.a.ansible_host' <<<"$output")" = 192.0.2.1 ]
  [ "$(yq -p json '._meta.hostvars.b.storage.volume_groups | keys | join(",")' <<<"$output")" = vms ]
}

@test "--list gives each host the by-id names of its hardware block's drives, and none without one" {
  yq -i '.hardware.drives = [{"id": "nvme-1", "capacity_gib": 20}, {"id": "ata-2", "capacity_gib": 30}]' "$fx/topology/hosts/a.yaml"
  run "$inv" --list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '._meta.hostvars.a.hardware_drives | join(",")' <<<"$output")" = nvme-1,ata-2 ]
  [ "$(yq -p json '._meta.hostvars.b.hardware_drives | length' <<<"$output")" = 0 ]
}

@test "--list gives each host its provider_id, and null without one" {
  yq -i '.provider_id = 1234567' "$fx/topology/hosts/a.yaml"
  run "$inv" --list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '._meta.hostvars.a.provider_id' <<<"$output")" = 1234567 ]
  [ "$(yq -p json '._meta.hostvars.b.provider_id' <<<"$output")" = null ]
}

@test "--list gives a host only the clusters that list it, and no node address of its own" {
  run "$inv" --list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '[._meta.hostvars.a.clusters[].name] | join(",")' <<<"$output")" = c1,c2 ]
  [ "$(yq -p json '[._meta.hostvars.b.clusters[].name] | join(",")' <<<"$output")" = c1 ]
  [ "$(yq -p json '[._meta.hostvars[].clusters[] | keys | .[]] | unique | sort | join(",")' <<<"$output")" = bridge,controlplane_ip,mtu,name,vlan ]
}

@test "a cluster on a vSwitch gets br-vlan<vlan> and its VLAN; one in none gets br-local-<id> and no VLAN" {
  run "$inv" --list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '._meta.hostvars.a.clusters[0] | [.bridge, .vlan] | join(" ")' <<<"$output")" = "br-vlan4000 4000" ]
  [ "$(yq -p json '._meta.hostvars.b.clusters[0] | [.bridge, .vlan] | join(" ")' <<<"$output")" = "br-vlan4000 4000" ]
  [ "$(yq -p json '._meta.hostvars.a.clusters[1].bridge' <<<"$output")" = br-local-2 ]
  [ "$(yq -p json '._meta.hostvars.a.clusters[1].vlan' <<<"$output")" = null ]
}

@test "every cluster's MTU is 1400" {
  run "$inv" --list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '[._meta.hostvars[].clusters[].mtu] | unique | join(",")' <<<"$output")" = 1400 ]
}

@test "uplink_mac is the host file's hardware.uplink.mac" {
  run "$inv" --list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '._meta.hostvars.a.uplink_mac' <<<"$output")" = 02:00:00:00:00:01 ]
  [ "$(yq -p json '._meta.hostvars.b.uplink_mac' <<<"$output")" = 02:00:00:00:00:02 ]
}

@test "a host with clusters and no hardware.uplink.mac fails, naming it" {
  yq -i 'del(.hardware)' "$fx/topology/hosts/a.yaml"
  run "$inv" --list
  [ "$status" -eq 1 ]
  [[ "$output" == *"host a has clusters but no hardware.uplink.mac"* ]]
}

@test "a host with no cluster needs no uplink MAC" {
  printf 'name: z\naddress: 192.0.2.9\n' > "$fx/topology/hosts/z.yaml"
  run "$inv" --list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '._meta.hostvars.z.clusters | length' <<<"$output")" = 0 ]
  [ "$(yq -p json '._meta.hostvars.z.uplink_mac' <<<"$output")" = null ]
}

@test "a topology the module refuses fails the inventory: a cluster in two vSwitch files" {
  printf 'name: sw2\nvlan: 4001\nclusters:\n  c1: { addresses: [] }\n' > "$fx/topology/vswitches/sw2.yaml"
  run "$inv" --list
  [ "$status" -ne 0 ]
  [[ "$output" == *"cluster c1 is in more than one vSwitch file"* ]]
}

@test "controlplane_ip is the first control plane's way-out address on its own host only" {
  run "$inv" --list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '._meta.hostvars.b.clusters[0].controlplane_ip' <<<"$output")" = 10.33.1.10 ]
  [ "$(yq -p json '._meta.hostvars.a.clusters[0].controlplane_ip' <<<"$output")" = null ]
  # c2's first control plane by name is c2-cp-1.
  [ "$(yq -p json '._meta.hostvars.a.clusters[1].controlplane_ip' <<<"$output")" = 10.33.2.10 ]
}

@test "--host prints an empty object" {
  run "$inv" --host a
  [ "$status" -eq 0 ]
  [ "$output" = "{}" ]
}

# yq's contains() matches substrings: host a must not get a cluster that lists
# only host ab.
@test "a host doesn't get a cluster that lists a host whose name contains its own" {
  printf 'name: ab\naddress: 192.0.2.3\nhardware: { uplink: { mac: "02:00:00:00:00:03" } }\n' > "$fx/topology/hosts/ab.yaml"
  cat > "$fx/topology/clusters/c3.yaml" <<'CLUSTER'
name: c3
id: 3
hosts: [ab]
node_pools:
  cp:
    role: controlplane
    nodes:
      c3-cp-1: { host: ab, ip_last_octet: 10 }
CLUSTER
  run "$inv" --list
  [ "$status" -eq 0 ]
  [ "$(yq -p json '[._meta.hostvars.a.clusters[].name] | join(",")' <<<"$output")" = c1,c2 ]
  [ "$(yq -p json '[._meta.hostvars.ab.clusters[].name] | join(",")' <<<"$output")" = c3 ]
}
