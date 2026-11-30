#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/render-storage: a cluster's storage classes, and where TopoLVM
# runs, are rendered from its data disks and the host volume groups under them.
# Each test builds a fixture repo with its own hosts and cluster.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx/topology/clusters" "$fx/topology/hosts"
  cp -r "$repo/scripts" "$fx/"
  out=$fx/kubernetes/infrastructure/controllers/t/topolvm
  classes=$out/storage-classes.yaml
  patch=$out/topolvm-nodes-patch.yaml
  values='.spec.values'
  hosts
}

# hosts: h1 has an encrypted NVMe system drive, volume groups on NVMe (vms, encrypted),
# on a second NVMe (fast, not encrypted), on a mirror of two HDDs (bulk, encrypted) and on
# an SSD (spin, not encrypted). h2 has an array of an HDD and an SSD. h3 has no storage
# block. h4 has a volume group on a drive that hardware.drives doesn't list.
hosts() {
  cat > "$fx/topology/hosts/h1.yaml" <<'YAML'
name: h1
storage:
  arrays:
    mirror: { raid: 1, drives: [hdd-a, hdd-b] }
  system: { drive: nvme-a, boot_gib: 1, root_gib: 40, encrypted: true, fs: xfs }
  volume_groups:
    vms: { on: nvme-a, size_gib: 100, encrypted: true }
    fast: { on: nvme-b, encrypted: false }
    bulk: { on: mirror, encrypted: true }
    spin: { on: ssd-a, encrypted: false }
hardware:
  memory_mib: 1024
  drives:
    - { id: hdd-a, capacity_gib: 100, type: hdd, model: m }
    - { id: hdd-b, capacity_gib: 100, type: hdd, model: m }
    - { id: nvme-a, capacity_gib: 100, type: nvme, model: m }
    - { id: nvme-b, capacity_gib: 100, type: nvme, model: m }
    - { id: ssd-a, capacity_gib: 100, type: ssd, model: m }
YAML
  cat > "$fx/topology/hosts/h2.yaml" <<'YAML'
name: h2
storage:
  arrays:
    mixed: { raid: 1, drives: [hdd-a, ssd-a] }
  system: { drive: nvme-a, boot_gib: 1, root_gib: 40, encrypted: true, fs: xfs }
  volume_groups:
    bulk: { on: mixed, encrypted: true }
hardware:
  memory_mib: 1024
  drives:
    - { id: hdd-a, capacity_gib: 100, type: hdd, model: m }
    - { id: ssd-a, capacity_gib: 100, type: ssd, model: m }
    - { id: nvme-a, capacity_gib: 100, type: nvme, model: m }
YAML
  printf 'name: h3\nhardware:\n  memory_mib: 1024\n' > "$fx/topology/hosts/h3.yaml"
  cat > "$fx/topology/hosts/h4.yaml" <<'YAML'
name: h4
storage:
  system: { drive: nvme-a, boot_gib: 1, root_gib: 40, encrypted: true, fs: xfs }
  volume_groups:
    ghost: { on: nvme-z, encrypted: true }
hardware:
  memory_mib: 1024
  drives:
    - { id: nvme-a, capacity_gib: 100, type: nvme, model: m }
YAML
}

# node <name> <host> <storage_pool> [<data_disks flow map>]: one node, indented for a pool.
node() {
  local disks=""
  [[ -z ${4:-} ]] || disks=", data_disks: $4"
  printf '      %s: { host: %s, storage_pool: %s%s }\n' "$1" "$2" "$3" "$disks"
}

# write_cluster: the cluster t, from the pools on stdin.
write_cluster() {
  { printf 'name: t\nnode_pools:\n'; cat; } > "$fx/topology/clusters/t.yaml"
}

# workers <nodes...>: one untainted worker pool holding the given node lines.
workers() {
  write_cluster <<YAML
  workers:
    role: worker
    nodes:
$(printf '%s\n' "$@")
YAML
}

render() {
  run "$fx/scripts/render-storage" t "$@"
}

names() {
  yq -N '.metadata.name' "$classes" | paste -sd, -
}

@test "one type on two nodes: one class, one device class, one lvmd pinned to both nodes" {
  workers "$(node w1 h1 vms '{ data: { gib: 1 } }')" "$(node w2 h1 vms '{ data: { gib: 1 } }')"
  render
  [ "$status" -eq 0 ]
  [ "$(names)" = nvme-encrypted ]
  [ "$(yq '.provisioner' "$classes")" = topolvm.io ]
  [ "$(yq '.parameters["topolvm.io/device-class"]' "$classes")" = data ]
  [ "$(yq '.parameters["csi.storage.k8s.io/fstype"]' "$classes")" = xfs ]
  [ "$(yq '.reclaimPolicy + "/" + .volumeBindingMode + "/" + .allowVolumeExpansion' "$classes")" = Delete/WaitForFirstConsumer/true ]
  [ "$(yq '.metadata | has("annotations")' "$classes")" = false ]
  [ "$(yq "$values.lvmd.deviceClasses | length" "$patch")" -eq 1 ]
  [ "$(yq "$values.lvmd.deviceClasses[0] | .name + \"/\" + .\"volume-group\" + \"/\" + .\"spare-gb\"" "$patch")" = data/data/10 ]
  [ "$(yq "$values.lvmd.deviceClasses[0] | has(\"default\")" "$patch")" = false ]
  [ "$(yq "$values.lvmd.affinity.nodeAffinity.requiredDuringSchedulingIgnoredDuringExecution.nodeSelectorTerms[0].matchExpressions[0] | .key + \" \" + .operator + \" \" + (.values | join(\",\"))" "$patch")" = "kubernetes.io/hostname In w1,w2" ]
  [ "$(yq "$values.lvmd | has(\"additionalConfigs\")" "$patch")" = false ]
}

@test "two keys of two types on the same nodes: two classes sorted by name, each pointing at its key" {
  workers "$(node w1 h1 vms '{ data: { gib: 1 }, bulk: { gib: 1, storage_pool: bulk } }')"
  render
  [ "$status" -eq 0 ]
  [ "$(names)" = hdd-raid1-encrypted,nvme-encrypted ]
  [ "$(yq -N '.parameters["topolvm.io/device-class"]' "$classes" | paste -sd, -)" = bulk,data ]
  [ "$(yq "$values.lvmd.deviceClasses | map(.name) | join(\",\")" "$patch")" = bulk,data ]
  [ "$(yq "$values.lvmd | has(\"additionalConfigs\")" "$patch")" = false ]
}

@test "a volume group on an array: the name and the labels carry the RAID level" {
  workers "$(node w1 h1 vms '{ bulk: { gib: 1, storage_pool: bulk } }')"
  render
  [ "$status" -eq 0 ]
  [ "$(names)" = hdd-raid1-encrypted ]
  [ "$(yq '.metadata.labels["autark8s.org/storage-drive"]' "$classes")" = hdd ]
  [ "$(yq '.metadata.labels["autark8s.org/storage-raid"]' "$classes")" = 1 ]
  [ "$(yq '.metadata.labels["autark8s.org/storage-encrypted"]' "$classes")" = true ]
  [ "$(yq '.metadata.labels[] | tag' "$classes" | sort -u)" = '!!str' ]
  grep -qx '    autark8s.org/storage-raid: "1"' "$classes"
}

@test "an unencrypted volume group: no encrypted in the name, and every label value is a quoted string" {
  workers "$(node w1 h1 vms '{ fast: { gib: 1, storage_pool: fast } }')"
  render
  [ "$status" -eq 0 ]
  [ "$(names)" = nvme ]
  [ "$(yq '.metadata.labels["autark8s.org/storage-raid"]' "$classes")" = none ]
  [ "$(yq '.metadata.labels["autark8s.org/storage-encrypted"]' "$classes")" = false ]
  [ "$(yq '.metadata.labels[] | tag' "$classes" | sort -u)" = '!!str' ]
  grep -qx '    autark8s.org/storage-encrypted: "false"' "$classes"
}

@test "a data disk without storage_pool takes its VM's pool" {
  workers "$(node w1 h1 fast '{ data: { gib: 1 } }')"
  render
  [ "$status" -eq 0 ]
  [ "$(names)" = nvme ]
}

@test "a data disk with its own storage_pool takes that one" {
  workers "$(node w1 h1 vms '{ data: { gib: 1, storage_pool: spin } }')"
  render
  [ "$status" -eq 0 ]
  [ "$(names)" = ssd ]
}

@test "a data disk in images takes the system drive's type and encryption" {
  workers "$(node w1 h1 fast '{ data: { gib: 1, storage_pool: images } }')"
  render
  [ "$status" -eq 0 ]
  [ "$(names)" = nvme-encrypted ]
  [ "$(yq '.metadata.labels["autark8s.org/storage-raid"]' "$classes")" = none ]
}

@test "nodes with different sets of keys: one lvmd per group, in the order of their keys" {
  workers "$(node w1 h1 vms '{ data: { gib: 1 } }')" \
    "$(node w2 h1 vms '{ data: { gib: 1 }, bulk: { gib: 1, storage_pool: bulk } }')" \
    "$(node w3 h1 vms '{ bulk: { gib: 1, storage_pool: bulk } }')" \
    "$(node w4 h1 vms '{ data: { gib: 1 } }')"
  render
  [ "$status" -eq 0 ]
  hostnames='.affinity.nodeAffinity.requiredDuringSchedulingIgnoredDuringExecution.nodeSelectorTerms[0].matchExpressions[0].values | join(",")'
  [ "$(yq "$values.lvmd.deviceClasses | map(.name) | join(\",\")" "$patch")" = bulk ]
  [ "$(yq "$values.lvmd | $hostnames" "$patch")" = w3 ]
  [ "$(yq "$values.lvmd.additionalConfigs | length" "$patch")" -eq 2 ]
  [ "$(yq "$values.lvmd.additionalConfigs[0].deviceClasses | map(.name) | join(\",\")" "$patch")" = bulk,data ]
  [ "$(yq "$values.lvmd.additionalConfigs[0] | $hostnames" "$patch")" = w2 ]
  [ "$(yq "$values.lvmd.additionalConfigs[1].deviceClasses | map(.name) | join(\",\")" "$patch")" = data ]
  [ "$(yq "$values.lvmd.additionalConfigs[1] | $hostnames" "$patch")" = w1,w4 ]
  [ "$(yq "$values.node | $hostnames" "$patch")" = w1,w2,w3,w4 ]
  [ "$(names)" = hdd-raid1-encrypted,nvme-encrypted ]
}

@test "a node without a data disk is in no group and not in the node plugin's nodes" {
  workers "$(node w1 h1 vms '{ data: { gib: 1 } }')" "$(node w2 h1 vms)"
  render
  [ "$status" -eq 0 ]
  hostnames='.affinity.nodeAffinity.requiredDuringSchedulingIgnoredDuringExecution.nodeSelectorTerms[0].matchExpressions[0].values | join(",")'
  [ "$(yq "$values.lvmd | $hostnames" "$patch")" = w1 ]
  [ "$(yq "$values.node | $hostnames" "$patch")" = w1 ]
}

# tolerates_everything: the base lvmd, every additional lvmd and the node plugin tolerate every taint, and nothing else.
tolerates_everything() {
  local n i
  [ "$(yq "$values.lvmd.tolerations | to_json" "$patch" | tr -d ' \n')" = '[{"operator":"Exists"}]' ]
  n=$(yq "$values.lvmd.additionalConfigs | length" "$patch")
  for ((i = 0; i < n; i++)); do
    [ "$(yq "$values.lvmd.additionalConfigs[$i].tolerations | to_json" "$patch" | tr -d ' \n')" = '[{"operator":"Exists"}]' ]
  done
  [ "$(yq "$values.node.tolerations | to_json" "$patch" | tr -d ' \n')" = '[{"operator":"Exists"}]' ]
}

@test "every lvmd and the node plugin tolerate everything, with a tainted pool" {
  write_cluster <<YAML
  runners:
    role: worker
    taints: [{ key: autark8s.org/pool, value: runners, effect: NoSchedule }]
    nodes:
$(node r1 h1 vms '{ bulk: { gib: 1, storage_pool: bulk } }')
  workers:
    role: worker
    nodes:
$(node w1 h1 vms '{ data: { gib: 1 } }')
YAML
  render
  [ "$status" -eq 0 ]
  [ "$(yq "$values.lvmd.additionalConfigs | length" "$patch")" -eq 1 ]
  tolerates_everything
}

@test "every lvmd and the node plugin tolerate everything, with a control plane node that has a data disk" {
  write_cluster <<YAML
  controlplane:
    role: controlplane
    nodes:
$(node c1 h1 vms '{ data: { gib: 1 } }')
  workers:
    role: worker
    nodes:
$(node w1 h1 vms '{ bulk: { gib: 1, storage_pool: bulk } }')
YAML
  render
  [ "$status" -eq 0 ]
  [ "$(yq "$values.lvmd.additionalConfigs | length" "$patch")" -eq 1 ]
  tolerates_everything
}

@test "every lvmd and the node plugin tolerate everything, with no taint and one group" {
  workers "$(node w1 h1 vms '{ data: { gib: 1 } }')"
  render
  [ "$status" -eq 0 ]
  tolerates_everything
}

@test "scratch disks of two types: one more class with no device class, and each disk is its lvmd's default" {
  workers "$(node w1 h1 vms '{ data: { gib: 1, scratch: true } }')" \
    "$(node w2 h1 vms '{ ssd: { gib: 1, storage_pool: spin, scratch: true } }')"
  render
  [ "$status" -eq 0 ]
  [ "$(names)" = nvme-encrypted,ssd,scratch ]
  scratch='select(.metadata.name == "scratch")'
  [ "$(yq "$scratch | .parameters | has(\"topolvm.io/device-class\")" "$classes")" = false ]
  [ "$(yq "$scratch | .parameters[\"csi.storage.k8s.io/fstype\"]" "$classes")" = xfs ]
  [ "$(yq "$scratch | .provisioner + \"/\" + .reclaimPolicy + \"/\" + .volumeBindingMode" "$classes")" = topolvm.io/Delete/WaitForFirstConsumer ]
  [ "$(yq "$scratch | .metadata.labels[\"autark8s.org/storage-drive\"]" "$classes")" = mixed ]
  [ "$(yq "$scratch | .metadata.labels[\"autark8s.org/storage-raid\"]" "$classes")" = none ]
  [ "$(yq "$scratch | .metadata.labels[\"autark8s.org/storage-encrypted\"]" "$classes")" = mixed ]
  [ "$(yq "$scratch | .metadata.labels[] | tag" "$classes" | sort -u)" = '!!str' ]
  # The typed classes still name their device class.
  [ "$(yq -N 'select(.metadata.name != "scratch") | .parameters["topolvm.io/device-class"]' "$classes" | paste -sd, -)" = data,ssd ]
  [ "$(yq "$values.lvmd.deviceClasses | map(.name + \"=\" + (.default | tostring)) | join(\",\")" "$patch")" = data=true ]
  [ "$(yq "$values.lvmd.additionalConfigs | length" "$patch")" -eq 1 ]
  [ "$(yq "$values.lvmd.additionalConfigs[0].deviceClasses | map(.name + \"=\" + (.default | tostring)) | join(\",\")" "$patch")" = ssd=true ]
}

@test "scratch disks of one type: the scratch class carries that type's labels" {
  workers "$(node w1 h1 vms '{ data: { gib: 1, scratch: true } }')" "$(node w2 h1 vms '{ data: { gib: 1, scratch: true } }')"
  render
  [ "$status" -eq 0 ]
  [ "$(names)" = nvme-encrypted,scratch ]
  scratch='select(.metadata.name == "scratch")'
  [ "$(yq "$scratch | .metadata.labels[\"autark8s.org/storage-drive\"]" "$classes")" = nvme ]
  [ "$(yq "$scratch | .metadata.labels[\"autark8s.org/storage-encrypted\"]" "$classes")" = true ]
  [ "$(yq "$values.lvmd | has(\"additionalConfigs\")" "$patch")" = false ]
}

@test "the same key with and without scratch: two lvmds, and only the scratch one has a default" {
  workers "$(node w1 h1 vms '{ data: { gib: 1 } }')" "$(node w2 h1 vms '{ data: { gib: 1, scratch: true } }')"
  render
  [ "$status" -eq 0 ]
  hostnames='.affinity.nodeAffinity.requiredDuringSchedulingIgnoredDuringExecution.nodeSelectorTerms[0].matchExpressions[0].values | join(",")'
  [ "$(yq "$values.lvmd | $hostnames" "$patch")" = w1 ]
  [ "$(yq "$values.lvmd.deviceClasses[0] | has(\"default\")" "$patch")" = false ]
  [ "$(yq "$values.lvmd.additionalConfigs | length" "$patch")" -eq 1 ]
  [ "$(yq "$values.lvmd.additionalConfigs[0] | $hostnames" "$patch")" = w2 ]
  [ "$(yq "$values.lvmd.additionalConfigs[0].deviceClasses[0].default" "$patch")" = true ]
  [ "$(yq "$values.node | $hostnames" "$patch")" = w1,w2 ]
}

@test "a node with two keys and one scratch disk: only that device class is the default" {
  workers "$(node w1 h1 vms '{ data: { gib: 1 }, bulk: { gib: 1, storage_pool: bulk, scratch: true } }')"
  render
  [ "$status" -eq 0 ]
  [ "$(yq "$values.lvmd.deviceClasses | map(.name + \"=\" + (has(\"default\") | tostring)) | join(\",\")" "$patch")" = bulk=true,data=false ]
  [ "$(yq 'select(.metadata.name == "scratch") | .metadata.labels["autark8s.org/storage-drive"]' "$classes")" = hdd ]
}

@test "refuses two scratch disks on one node, naming the node and both disks" {
  workers "$(node w1 h1 vms '{ data: { gib: 1, scratch: true }, bulk: { gib: 1, storage_pool: bulk, scratch: true } }')"
  render
  [ "$status" -ne 0 ]
  [[ $output == *"w1 has two scratch disks: bulk, data"* ]]
  [[ $output == *"mark one"* ]]
  [ ! -e "$classes" ]
}

@test "refuses a key with two types, naming both nodes and their types" {
  workers "$(node w1 h1 vms '{ data: { gib: 1 } }')" "$(node w2 h1 vms '{ data: { gib: 1, storage_pool: bulk } }')"
  render
  [ "$status" -eq 1 ]
  [[ "$output" == *"has two types: hdd-raid1-encrypted on w2, nvme-encrypted on w1"* ]]
  [[ "$output" == *"data disk key data "* ]]
  [ ! -e "$out" ]
}

@test "refuses a type with two keys, naming both" {
  workers "$(node w1 h1 vms '{ data: { gib: 1 } }')" "$(node w2 h1 vms '{ other: { gib: 1 } }')"
  render
  [ "$status" -eq 1 ]
  [[ "$output" == *'the storage type nvme-encrypted has two data disk keys: "data" on w1, "other" on w2'* ]]
  [ ! -e "$out" ]
}

@test "refuses a host without a storage block, naming the node and the disk" {
  workers "$(node w1 h3 vms '{ data: { gib: 1 } }')"
  render
  [ "$status" -eq 1 ]
  [[ "$output" == *"w1: data disk data in pool vms: host h3 has no storage block"* ]]
  [ ! -e "$out" ]
}

@test "refuses a pool the host's storage block doesn't have" {
  workers "$(node w1 h1 vms '{ data: { gib: 1, storage_pool: nope } }')"
  render
  [ "$status" -eq 1 ]
  [[ "$output" == *"w1: data disk data in pool nope: host h1's storage block has no volume group nope"* ]]
  [ ! -e "$out" ]
}

@test "refuses a drive that has no type in hardware.drives" {
  workers "$(node w1 h4 ghost '{ data: { gib: 1 } }')"
  render
  [ "$status" -eq 1 ]
  [[ "$output" == *"w1: data disk data in pool ghost: the drive nvme-z has no type in the hardware.drives of host h4"* ]]
  [ ! -e "$out" ]
}

@test "refuses an array of mixed drive types" {
  workers "$(node w1 h2 bulk '{ data: { gib: 1 } }')"
  render
  [ "$status" -eq 1 ]
  [[ "$output" == *"w1: data disk data in pool bulk: volume group bulk of host h2 is on drives of different types (hdd, ssd)"* ]]
  [ ! -e "$out" ]
}

@test "a cluster with no data disk: exit 0, no files, and a leftover file is removed" {
  workers "$(node w1 h1 vms)"
  render
  [ "$status" -eq 0 ]
  [ ! -e "$out" ]
  mkdir -p "$out"
  echo x > "$classes"
  echo x > "$patch"
  echo keep > "$out/kustomization.yaml"
  render
  [ "$status" -eq 0 ]
  [ ! -e "$classes" ]
  [ ! -e "$patch" ]
  [ -f "$out/kustomization.yaml" ]
}

@test "--check on a cluster with no data disk passes without files and fails with a leftover" {
  workers "$(node w1 h1 vms)"
  render --check
  [ "$status" -eq 0 ]
  mkdir -p "$out"
  echo x > "$patch"
  render --check
  [ "$status" -eq 1 ]
  [[ "$output" == *"topolvm-nodes-patch.yaml"* ]]
  [ -f "$patch" ]
}

@test "--check passes on fresh files, and fails on a missing or a changed one without writing" {
  workers "$(node w1 h1 vms '{ data: { gib: 1 } }')"
  render
  [ "$status" -eq 0 ]
  render --check
  [ "$status" -eq 0 ]
  echo '# edited' >> "$classes"
  before=$(cksum < "$classes")
  render --check
  [ "$status" -eq 1 ]
  [[ "$output" == *"storage-classes.yaml is out of date"* ]]
  [ "$(cksum < "$classes")" = "$before" ]
  rm "$patch"
  render --check
  [ "$status" -eq 1 ]
  [[ "$output" == *"topolvm-nodes-patch.yaml is out of date"* ]]
  [ ! -e "$patch" ]
}

@test "a second run changes nothing" {
  workers "$(node w1 h1 vms '{ data: { gib: 1 }, bulk: { gib: 1, storage_pool: bulk } }')" "$(node w2 h1 vms '{ data: { gib: 1 } }')"
  render
  [ "$status" -eq 0 ]
  first=$(cat "$classes" "$patch")
  render
  [ "$status" -eq 0 ]
  [ "$(cat "$classes" "$patch")" = "$first" ]
}

@test "a refusal on one node stops the script at once: the output is the refusal line alone" {
  workers "$(node w1 h1 vms '{ data: { gib: 1 } }')" "$(node w2 h3 vms '{ data: { gib: 1 } }')"
  render
  [ "$status" -eq 1 ]
  [ "$output" = "w2: data disk data in pool vms: host h3 has no storage block; add one to topology/hosts/h3.yaml" ]
  [ ! -e "$out" ]
}

@test "a refusal names what to change" {
  workers "$(node w1 h1 vms '{ data: { gib: 1 } }')" "$(node w2 h1 vms '{ other: { gib: 1 } }')"
  render
  [ "$status" -eq 1 ]
  [[ "$output" == *"; give those disks one key" ]]
  workers "$(node w1 h1 vms '{ data: { gib: 1 } }')" "$(node w2 h1 vms '{ data: { gib: 1, storage_pool: bulk } }')"
  render
  [[ "$output" == *"; give those disks different keys, or put them on the same type of storage" ]]
}

@test "a key or a node name that a YAML 1.1 parser reads as a boolean is quoted" {
  workers "$(node on h1 vms '{ "no": { gib: 1 } }')"
  render
  [ "$status" -eq 0 ]
  grep -qx '  topolvm.io/device-class: "no"' "$classes"
  grep -qx '        - name: "no"' "$patch"
  grep -qx '          volume-group: "no"' "$patch"
  [ "$(grep -c -x '                      - "on"' "$patch")" -eq 2 ]
  [ "$(yq "$values.lvmd.deviceClasses[0].name | tag" "$patch")" = '!!str' ]
}
