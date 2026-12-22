#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for generated inventory, against a fixture topology: hosts a
# and b; cluster c1 on both (b listed first) and on the vSwitch sw (VLAN 4000),
# with a control plane on each; c2 on a only, with two control planes, in no vSwitch.

setup_file() {
  (cd "$BATS_TEST_DIRNAME/../../cli" && go build -o "$BATS_FILE_TMPDIR/autark8s" ./autark8s)
}

generated_inventory() {
  local raw
  raw=$(capture_inventory "$BATS_FILE_TMPDIR/autark8s" "$fx") || return 1
  yq -o=json '.' <<<"$raw"
}

setup() {
  bats_require_minimum_version 1.5.0
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx/topology/hosts" "$fx/topology/clusters" "$fx/topology/vswitches"
  # shellcheck source=../../scripts/capture-inventory.sh
  source "$repo/scripts/capture-inventory.sh"
  export HOME=$BATS_TEST_TMPDIR
  touch "$fx/autark8s.yaml"
  cd "$fx" || return

  for h in a b; do
    printf 'name: %s\naddress: 192.0.2.%s\nregion: west\nlibvirt_uri: qemu:///system\nreserve_mib: 4096\npreallocate_memory: true\ncpus: { exclusive: [], shared: [0] }\nstorage: { system: { on: nvme-1, boot_gib: 1, root_gib: 20, encrypted: false, fs: xfs }, volume_groups: { vms: { on: nvme-1, size_gib: 10, encrypted: true } } }\nhardware: { memory_mib: 65536, uplink: { mac: "02:00:00:00:00:0%s" } }\n' \
      "$h" "$([[ $h == a ]] && echo 1 || echo 2)" "$([[ $h == a ]] && echo 1 || echo 2)" >"$fx/topology/hosts/$h.yaml"
  done
  cat >"$fx/topology/clusters/c1.yaml" <<'EOF'
name: c1
id: 1
api_hostname: k8s.c1.example.com
hosts: [b, a]
requirements: {data: internal}
talos_version: v1.10.0
kubernetes_version: v1.33.0
extensions: []
node_pools:
  cp:
    role: controlplane
    nodes:
      c1-cp-2: { host: a, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: vms, system_disk_gib: 20, ip_last_octet: 11 }
      c1-cp-1: { host: b, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: vms, system_disk_gib: 20, ip_last_octet: 10 }
  workers:
    role: worker
    nodes:
      c1-w-1: { host: a, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: vms, system_disk_gib: 20, ip_last_octet: 21 }
EOF
  cat >"$fx/topology/clusters/c2.yaml" <<'EOF'
name: c2
id: 2
api_hostname: k8s.c2.example.com
hosts: [a]
requirements: {data: internal}
talos_version: v1.10.0
kubernetes_version: v1.33.0
extensions: []
node_pools:
  cp:
    role: controlplane
    nodes:
      c2-cp-2: { host: a, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: vms, system_disk_gib: 20, ip_last_octet: 11 }
      c2-cp-1: { host: a, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: vms, system_disk_gib: 20, ip_last_octet: 10 }
EOF
  printf 'name: sw\nvlan: 4000\nclusters:\n  c1: { addresses: [] }\n' >"$fx/topology/vswitches/sw.yaml"
}

@test "generated inventory puts every host file in group hosts with its address" {
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(yq -p json '.hosts.hosts | keys | join(",")' <<<"$output")" = a,b ]
  [ "$(yq -p json '.hosts.hosts.a.ansible_host' <<<"$output")" = 192.0.2.1 ]
  [ "$(yq -p json '.hosts.hosts.b.storage.volume_groups | keys | join(",")' <<<"$output")" = vms ]
}

@test "generated inventory gives each host the by-id names of its hardware block's drives, and none without one" {
  yq -i '.hardware.drives = [{"id": "nvme-1", "model":"test","type":"nvme","capacity_gib": 20}, {"id": "ata-2", "model":"test","type":"nvme","capacity_gib": 30}]' "$fx/topology/hosts/a.yaml"
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(yq -p json '.hosts.hosts.a.hardware_drives | join(",")' <<<"$output")" = nvme-1,ata-2 ]
  [ "$(yq -p json '.hosts.hosts.b.hardware_drives | length' <<<"$output")" = 0 ]
}

@test "generated inventory gives each host its provider_id, and null without one" {
  yq -i '.provider_id = 1234567' "$fx/topology/hosts/a.yaml"
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(yq -p json '.hosts.hosts.a.provider_id' <<<"$output")" = 1234567 ]
  [ "$(yq -p json '.hosts.hosts.b.provider_id' <<<"$output")" = null ]
}

@test "generated inventory gives a host only the clusters that list it, and no node address of its own" {
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(yq -p json '[.hosts.hosts.a.clusters[].name] | join(",")' <<<"$output")" = c1,c2 ]
  [ "$(yq -p json '[.hosts.hosts.b.clusters[].name] | join(",")' <<<"$output")" = c1 ]
  [ "$(yq -p json '[.hosts.hosts[].clusters[] | keys | .[]] | unique | sort | join(",")' <<<"$output")" = api_hostname,api_peers,bridge,controlplanes,mtu,name,vlan ]
}

@test "a cluster on a vSwitch gets br-vlan<vlan> and its VLAN; one in none gets br-local-<id> and no VLAN" {
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(yq -p json '.hosts.hosts.a.clusters[0] | [.bridge, .vlan] | join(" ")' <<<"$output")" = "br-vlan4000 4000" ]
  [ "$(yq -p json '.hosts.hosts.b.clusters[0] | [.bridge, .vlan] | join(" ")' <<<"$output")" = "br-vlan4000 4000" ]
  [ "$(yq -p json '.hosts.hosts.a.clusters[1].bridge' <<<"$output")" = br-local-2 ]
  [ "$(yq -p json '.hosts.hosts.a.clusters[1].vlan' <<<"$output")" = null ]
}

@test "every cluster's MTU is 1400" {
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(yq -p json '[.hosts.hosts[].clusters[].mtu] | unique | join(",")' <<<"$output")" = 1400 ]
}

@test "uplink_mac is the host file's hardware.uplink.mac" {
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(yq -p json '.hosts.hosts.a.uplink_mac' <<<"$output")" = 02:00:00:00:00:01 ]
  [ "$(yq -p json '.hosts.hosts.b.uplink_mac' <<<"$output")" = 02:00:00:00:00:02 ]
}

@test "a host with clusters and no hardware.uplink.mac fails, naming it" {
  yq -i 'del(.hardware.uplink)' "$fx/topology/hosts/a.yaml"
  run generated_inventory
  [ "$status" -eq 1 ]
  [[ "$output" == *"host a has clusters but no hardware.uplink.mac"* ]]
}

@test "a host with no cluster needs no uplink MAC" {
  yq '.name = "z" | .address = "192.0.2.9" | del(.hardware.uplink)' "$fx/topology/hosts/a.yaml" >"$fx/topology/hosts/z.yaml"
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(yq -p json '.hosts.hosts.z.clusters | length' <<<"$output")" = 0 ]
  [ "$(yq -p json '.hosts.hosts.z.uplink_mac' <<<"$output")" = null ]
}

@test "a topology the module refuses fails the inventory: a cluster in two vSwitch files" {
  printf 'name: sw2\nvlan: 4001\nclusters:\n  c1: { addresses: [] }\n' >"$fx/topology/vswitches/sw2.yaml"
  run generated_inventory
  [ "$status" -ne 0 ]
  [[ "$output" == *"cluster c1 is in more than one vSwitch file"* ]]
}

@test "controlplanes are the cluster's control planes on this host, by name, at their way-out addresses" {
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(yq -p json -o json -I0 '.hosts.hosts.b.clusters[0].controlplanes' <<<"$output")" = '[{"name":"c1-cp-1","out_ip":"10.33.1.10"}]' ]
  [ "$(yq -p json -o json -I0 '.hosts.hosts.a.clusters[0].controlplanes' <<<"$output")" = '[{"name":"c1-cp-2","out_ip":"10.33.1.11"}]' ]
  [ "$(yq -p json -o json -I0 '.hosts.hosts.a.clusters[1].controlplanes' <<<"$output")" = '[{"name":"c2-cp-1","out_ip":"10.33.2.10"},{"name":"c2-cp-2","out_ip":"10.33.2.11"}]' ]
}

@test "a cluster with no control plane on a host gets none there, and no peers" {
  yq -i '.node_pools.cp.nodes."c1-cp-2".host = "b"' "$fx/topology/clusters/c1.yaml"
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(yq -p json -o json -I0 '.hosts.hosts.a.clusters[0] | [.controlplanes, .api_peers]' <<<"$output")" = '[[],[]]' ]
  [ "$(yq -p json '.hosts.hosts.b.clusters[0].controlplanes | length' <<<"$output")" = 2 ]
}

@test "api_peers are the other hosts that run a control plane of the cluster, at their addresses" {
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(yq -p json -o json -I0 '.hosts.hosts.a.clusters[0].api_peers' <<<"$output")" = '[{"address":"192.0.2.2","name":"b"}]' ]
  [ "$(yq -p json -o json -I0 '.hosts.hosts.b.clusters[0].api_peers' <<<"$output")" = '[{"address":"192.0.2.1","name":"a"}]' ]
  # c2's control planes all run on a.
  [ "$(yq -p json '.hosts.hosts.a.clusters[1].api_peers | length' <<<"$output")" = 0 ]
}

@test "api_hostname is the cluster's" {
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(yq -p json '.hosts.hosts.a.clusters[] | .name + " " + .api_hostname' <<<"$output")" = "$(printf 'c1 k8s.c1.example.com\nc2 k8s.c2.example.com')" ]
}

@test "a host that runs a control plane with peers but has no address fails, naming it" {
  yq -i 'del(.address)' "$fx/topology/hosts/b.yaml"
  run generated_inventory
  [ "$status" -eq 1 ]
  [[ "$output" == *"topology/hosts/b.yaml"*"address"* ]]
}

@test "generated inventory gives every host Quad9's resolvers when there is no project file and no dns in a host file" {
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(yq -p json -o json -I0 '.hosts.hosts.a.resolvers_servers' <<<"$output")" = '["9.9.9.9","149.112.112.112"]' ]
  [ "$(yq -p json -o json -I0 '.hosts.hosts.b.resolvers_servers' <<<"$output")" = '["9.9.9.9","149.112.112.112"]' ]
}

@test "generated inventory gives every host dns.default.host of the project file" {
  printf 'dns:\n  default:\n    host: { primary: 8.8.8.8, secondary: 8.8.4.4 }\n' >"$fx/autark8s.yaml"
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(yq -p json -o json -I0 '.hosts.hosts.a.resolvers_servers' <<<"$output")" = '["8.8.8.8","8.8.4.4"]' ]
  [ "$(yq -p json -o json -I0 '.hosts.hosts.b.resolvers_servers' <<<"$output")" = '["8.8.8.8","8.8.4.4"]' ]
}

@test "generated inventory gives a host its own dns over the project file's, and the others the project file's" {
  printf 'dns:\n  default:\n    host: { primary: 8.8.8.8, secondary: 8.8.4.4 }\n' >"$fx/autark8s.yaml"
  yq -i '.dns = {"primary": "1.1.1.1", "secondary": "2606:4700:4700::1111"}' "$fx/topology/hosts/a.yaml"
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(yq -p json -o json -I0 '.hosts.hosts.a.resolvers_servers' <<<"$output")" = '["1.1.1.1","2606:4700:4700::1111"]' ]
  [ "$(yq -p json -o json -I0 '.hosts.hosts.b.resolvers_servers' <<<"$output")" = '["8.8.8.8","8.8.4.4"]' ]
}

@test "generated inventory leaves a host on Quad9 when only dns.default.cluster or a cluster file's dns.resolvers is set" {
  printf 'dns:\n  default:\n    cluster: { primary: 8.8.8.8, secondary: 8.8.4.4 }\n' >"$fx/autark8s.yaml"
  yq -i '.dns.resolvers = {"primary": "1.1.1.1", "secondary": "1.0.0.1"}' "$fx/topology/clusters/c1.yaml"
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(yq -p json -o json -I0 '.hosts.hosts.a.resolvers_servers' <<<"$output")" = '["9.9.9.9","149.112.112.112"]' ]
  [ "$(yq -p json -o json -I0 '.hosts.hosts.b.resolvers_servers' <<<"$output")" = '["9.9.9.9","149.112.112.112"]' ]
}

@test "a host's dns with only a primary fails the inventory, naming the file" {
  yq -i '.dns = {"primary": "1.1.1.1"}' "$fx/topology/hosts/a.yaml"
  run generated_inventory
  [ "$status" -ne 0 ]
  [[ "$output" == *"topology/hosts/a.yaml"* ]]
}

@test "Ansible resolves a generated host by name" {
  capture_inventory "$BATS_FILE_TMPDIR/autark8s" "$fx" >hosts.yaml
  run --separate-stderr env ANSIBLE_INVENTORY_ENABLED=yaml ansible-inventory -i hosts.yaml --host a
  [ "$status" -eq 0 ]
  [ "$(yq -p json '.ansible_host' <<<"$output")" = 192.0.2.1 ]
}

@test "a host doesn't get a cluster that lists a host whose name contains its own" {
  yq '.name = "ab" | .address = "192.0.2.3" | del(.hardware.uplink)' "$fx/topology/hosts/a.yaml" >"$fx/topology/hosts/ab.yaml"
  yq -i '.hardware.uplink.mac = "02:00:00:00:00:03"' "$fx/topology/hosts/ab.yaml"
  cat >"$fx/topology/clusters/c3.yaml" <<'CLUSTER'
name: c3
id: 3
api_hostname: k8s.c3.example.com
hosts: [ab]
requirements: {data: internal}
talos_version: v1.10.0
kubernetes_version: v1.33.0
extensions: []
node_pools:
  cp:
    role: controlplane
    nodes:
      c3-cp-1: { host: ab, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: vms, system_disk_gib: 20, ip_last_octet: 10 }
CLUSTER
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(yq -p json '[.hosts.hosts.a.clusters[].name] | join(",")' <<<"$output")" = c1,c2 ]
  [ "$(yq -p json '[.hosts.hosts.ab.clusters[].name] | join(",")' <<<"$output")" = c3 ]
}

@test "generated inventory gives every host the ingest URL from observability.base_remote_url" {
  printf 'observability:\n  base_remote_url: https://ingest.example.com\n' >"$fx/autark8s.yaml"
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(jq -r '.hosts.vars.alloy_ingest_url_unencrypted' <<<"$output")" = https://ingest.example.com ]
}

@test "generated inventory gives every host observability under dns.infra.zone when the setting is absent" {
  printf 'dns:\n  infra:\n    zone: infra.example.com\n' >"$fx/autark8s.yaml"
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(jq -r '.hosts.vars.alloy_ingest_url_unencrypted' <<<"$output")" = https://observability.infra.example.com ]
}

@test "generated inventory sets no ingest URL with neither the setting nor dns.infra.zone" {
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(jq '.hosts.vars | has("alloy_ingest_url_unencrypted")' <<<"$output")" = false ]
}

# pem <file> <body>: a file of one CERTIFICATE block with that base64 body.
pem() {
  mkdir -p "$(dirname "$fx/$1")"
  printf -- '-----BEGIN CERTIFICATE-----\n%s\n-----END CERTIFICATE-----\n' "$2" >"$fx/$1"
}

# roots <path>...: an autark8s.yaml whose trust.roots lists the paths.
roots() {
  printf 'trust:\n  roots:\n' >"$fx/autark8s.yaml"
  printf '    - %s\n' "$@" >>"$fx/autark8s.yaml"
}

@test "generated inventory gives every host the certificates of the files trust.roots lists, in order, byte for byte" {
  pem trust/a.pem 'AAAA+/8='
  cp "$repo/fixture-projects/forgejo/trust/fixture-root.pem" "$fx/trust/b.pem"
  roots trust/b.pem trust/a.pem
  run generated_inventory
  [ "$status" -eq 0 ]
  diff <(jq -j '.hosts.vars.trust_roots_pem' <<<"$output") <(cat "$fx/trust/b.pem" "$fx/trust/a.pem")
}

@test "generated inventory drops text outside the blocks and Windows line ends, and the blanks in a body" {
  printf 'Subject: company root\r\n-----BEGIN CERTIFICATE-----\r\n  AAAA\r\n+/8=\r\n-----END CERTIFICATE-----\r\ntrailer\r\n' >"$fx/root.pem"
  roots root.pem
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(jq -j '.hosts.vars.trust_roots_pem' <<<"$output")" = $'-----BEGIN CERTIFICATE-----\nAAAA\n+/8=\n-----END CERTIFICATE-----' ]
}

@test "generated inventory gives an empty trust_roots_pem without a trust key" {
  run generated_inventory
  [ "$status" -eq 0 ]
  [ "$(jq '.hosts.vars.trust_roots_pem' <<<"$output")" = '""' ]
}

@test "generated inventory fails for a listed file that does not exist, naming it" {
  pem trust/a.pem AAAA
  roots trust/a.pem trust/gone.pem
  run generated_inventory
  [ "$status" -ne 0 ]
  [[ "$output" == *"trust/gone.pem: trust.roots names it, but there is no such file"* ]]
}

@test "generated inventory fails for a folder named in trust.roots, naming it" {
  mkdir -p "$fx/trust"
  roots trust
  run generated_inventory
  [ "$status" -ne 0 ]
  [[ "$output" == *"trust: trust.roots names it, but there is no such file"* ]]
}

@test "generated inventory fails for a file with a PRIVATE KEY block, naming it" {
  pem trust/a.pem AAAA
  printf -- '-----BEGIN %s-----\nAAAA\n-----END %s-----\n' 'PRIVATE KEY' 'PRIVATE KEY' >>"$fx/trust/a.pem"
  roots trust/a.pem
  run generated_inventory
  [ "$status" -ne 0 ]
  [[ "$output" == *"trust/a.pem: block 2 is PRIVATE KEY, not a CERTIFICATE"* ]]
  [[ "$output" != *AAAA* ]]
}

@test "generated inventory fails for a path that leaves the project, a symlink included" {
  pem ../outside.pem AAAA
  roots ../outside.pem
  run generated_inventory
  [ "$status" -ne 0 ]
  [[ "$output" == *"../outside.pem leaves the project"* ]]
  ln -s ../outside.pem "$fx/link.pem"
  roots link.pem
  run generated_inventory
  [ "$status" -ne 0 ]
  [[ "$output" == *"link.pem: resolves to"*"outside the project"* ]]
}

@test "generated inventory fails for an empty trust.roots" {
  printf 'trust:\n  roots: []\n' >"$fx/autark8s.yaml"
  run generated_inventory
  [ "$status" -ne 0 ]
  [[ "$output" == *"autark8s.yaml: trust.roots must be a list of paths"* ]]
}

# bad_roots: files the trust-roots check refuses for what they hold, one per problem, under $fx/bad/.
bad_roots() {
  mkdir -p "$fx/bad"
  printf 'no block\n' >"$fx/bad/none.pem"
  printf -- ' -----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n' >"$fx/bad/broken.pem"
  pem bad/not-base64.pem 'AA*A'
  pem bad/key.pem AAAA
  printf -- '-----BEGIN %s-----\nAAAA\n-----END %s-----\n' 'PRIVATE KEY' 'PRIVATE KEY' >>"$fx/bad/key.pem"
  printf -- '-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE----\n' >"$fx/bad/no-end.pem"
  printf -- '-----BEGIN CERTIFICATE-----\nAAAA\n-----END X509 CRL-----\n' >"$fx/bad/mismatch.pem"
  openssl x509 -in "$repo/fixture-projects/forgejo/trust/fixture-root.pem" -outform DER -out "$fx/bad/der.pem"
}

@test "generated inventory fails for a file the trust-roots check refuses for what it holds, with the reason" {
  bad_roots
  for f in none:"holds no PEM block" broken:"line 1 is a BEGIN line that is not whole" not-base64:"block 1 is not base64" \
    key:"block 2 is PRIVATE KEY, not a CERTIFICATE" no-end:"has no END line" der:"is not a text file"; do
    roots "bad/${f%%:*}.pem"
    run generated_inventory
    [ "$status" -ne 0 ]
    [[ "$output" == *"bad/${f%%:*}.pem"*"${f#*:}"* ]] || {
      echo "$f: $output"
      false
    }
  done
}

@test "generated inventory, cluster sync and the trust-roots check give the same problems for each file they refuse for what it holds" {
  mkdir -p "$fx/kubernetes/c1/controllers"
  printf 'apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: []\n' >"$fx/kubernetes/c1/controllers/kustomization.yaml"
  bad_roots
  for f in "$fx"/bad/*.pem; do
    roots "bad/${f##*/}"
    run generated_inventory
    [ "$status" -ne 0 ]
    inventory=$(grep -o "bad/.*" <<<"$output")
    run autark8s check --project "$repo/fixture-projects/forgejo" --root "$fx" --only trust-roots
    [ "$status" -ne 0 ]
    check=$(grep -o "bad/.*" <<<"$output")
    printf 'observability:\n  base_remote_url: https://ingest.example.com\ndns:\n  infra:\n    zone: example.com\n' >>"$fx/autark8s.yaml"
    run "$BATS_FILE_TMPDIR/autark8s" cluster sync c1 --check
    [ "$status" -ne 0 ]
    cli=$(grep -o "bad/.*" <<<"$output")
    [ "$inventory" = "$check" ] && [ "$cli" = "$check" ] || {
      printf 'inventory:\n%s\ncli:\n%s\ncheck:\n%s\n' "$inventory" "$cli" "$check"
      false
    }
  done
}

@test "local host variables override inventory, SOPS overrides plain variables and extra vars win" {
  capture_inventory "$BATS_FILE_TMPDIR/autark8s" "$fx" >hosts.yaml
  mkdir group_vars host_vars
  printf 'priority: group\n' >group_vars/hosts.yaml
  printf 'priority: host\nprovider_id: 20\n' >host_vars/a.yaml
  local recipient key
  key=$(age-keygen 2>/dev/null)
  recipient=$(age-keygen -y <<<"$key")
  printf 'priority: encrypted\nprovider_id: 31\n' | sops encrypt --age "$recipient" --input-type yaml --output-type yaml /dev/stdin >host_vars/a.sops.yaml
  cat >assert.yaml <<'PLAY'
- hosts: a
  connection: local
  gather_facts: false
  tasks:
    - ansible.builtin.assert:
        that:
          - priority == 'encrypted'
          - provider_id == expected
      no_log: true
PLAY
  export ANSIBLE_COLLECTIONS_PATH="$repo/ansible/collections" ANSIBLE_VARS_ENABLED=host_group_vars,community.sops.sops
  export ANSIBLE_INVENTORY_ENABLED=yaml ANSIBLE_INVENTORY_ANY_UNPARSED_IS_FAILED=True SOPS_AGE_KEY="$key"
  ansible-playbook -i hosts.yaml assert.yaml -e '{"expected":31}'
  ansible-playbook -i hosts.yaml assert.yaml -e '{"expected":true,"provider_id":true}'
}
