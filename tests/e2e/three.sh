#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run for the stages with three control planes, before the host stage. It makes the run's copy of fixture-projects/small
# a cluster with a control plane on each of three hosts, and describes a fourth host that no cluster lists yet when the run has one (E2E_HOSTS).
#   small-host    small-cp-1, 6144 MiB, 8 GiB server
#   small-host-2  small-cp-2, 5120 MiB, and the worker, 16 GiB server
#   small-host-3  small-cp-3, 6144 MiB, 8 GiB server
#   small-host-4  no node: the stage's move puts a control plane on it, as the host's first node of the cluster, 8 GiB server
# Only the copy changes: the fixture keeps one control plane, and the new hosts' passphrase is the fixture's test value for small-host-2.

e2e_three_names() {
  export E2E_NODES='["small-cp-1","small-cp-2","small-cp-3","small-worker-1"]'
}

e2e_three_project() {
  local p=$E2E_PROJECT host n=0
  for host in "${E2E_HOSTS[@]:2}"; do
    n=$((n + 1))
    cp "$p/topology/hosts/small-host.yaml" "$p/topology/hosts/$host.yaml"
    HOST=$host ADDRESS=198.51.100.$((22 + n)) DRIVE=EXAMPLE_NVME_256GB_S000000$((2 + n)) yq -i '
      .name = strenv(HOST) | .address = strenv(ADDRESS) | .libvirt_uri = "qemu+ssh://root@" + strenv(ADDRESS) + "/system" |
      .storage.system.on = "nvme-" + strenv(DRIVE) | .storage.volume_groups.vms.on = "nvme-" + strenv(DRIVE)' "$p/topology/hosts/$host.yaml"
    cp "$p/ansible/inventory/host_vars/small-host-2.sops.yaml" "$p/ansible/inventory/host_vars/$host.sops.yaml"
  done
  yq -i '
    .hosts = ["small-host", "small-host-2", "small-host-3"] |
    .node_pools.controlplane.nodes.small-cp-2 = {"host": "small-host-2", "vcpu": 2, "cpu_pool": "shared", "cpu_shares": 1024,
      "memory_mib": 5120, "storage_pool": "vms", "system_disk_gib": 20, "ip_last_octet": 12} |
    .node_pools.controlplane.nodes.small-cp-3 = {"host": "small-host-3", "vcpu": 2, "cpu_pool": "shared", "cpu_shares": 1024,
      "memory_mib": 6144, "storage_pool": "vms", "system_disk_gib": 20, "ip_last_octet": 13}' "$p/topology/clusters/small.yaml"
  git -C "$p" add -A
}
