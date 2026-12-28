#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run for the stages with three control planes, before the host stage. It makes the run's copy of fixture-projects/small
# a cluster with a control plane on each of three hosts, and describes a fourth host that no cluster lists yet when the run has one (E2E_HOSTS).
# The cluster-3-cp stage then judges etcd on the cluster it built (e2e_three_stage).
#   small-host    small-cp-1, 6144 MiB, 8 GiB server
#   small-host-2  small-cp-2, 5120 MiB, and the worker, 16 GiB server
#   small-host-3  small-cp-3, 6144 MiB, 8 GiB server
#   small-host-4  no node: the stage's move puts a control plane on it, as the host's first node of the cluster, 8 GiB server
# Only the copy changes: the fixture keeps one control plane, and the new hosts' passphrase is the fixture's test value for small-host-2.

e2e_three_names() {
  export E2E_NODES='["small-cp-1","small-cp-2","small-cp-3","small-worker-1"]'
}

e2e_three_project() {
  local p=$E2E_PROJECT
  e2e_extra_hosts
  yq -i '
    .hosts = ["small-host", "small-host-2", "small-host-3"] |
    .node_pools.controlplane.nodes.small-cp-2 = {"host": "small-host-2", "vcpu": 2, "cpu_pool": "shared", "cpu_shares": 1024,
      "memory_mib": 5120, "storage_pool": "vms", "system_disk_gib": 20, "ip_last_octet": 12} |
    .node_pools.controlplane.nodes.small-cp-3 = {"host": "small-host-3", "vcpu": 2, "cpu_pool": "shared", "cpu_shares": 1024,
      "memory_mib": 6144, "storage_pool": "vms", "system_disk_gib": 20, "ip_last_octet": 13}' "$p/topology/clusters/small.yaml"
  git -C "$p" add -A
}

# e2e_judge_etcd [<judgement>]: etcd has a voting member on each control plane, and each answers. --break etcd, or join in lost and rebuild, pauses the third control plane's VM.
e2e_judge_etcd() {
  local members name=${1:-etcd}
  e2e_quorum_names
  if e2e_broken cluster-3-cp:etcd || e2e_broken "$E2E_STAGE:join"; then
    e2e_select_host small-host-3
    e2e_host_ssh virsh suspend small-cp-3
  fi
  e2e_wait 60 e2e_quorum_one_leader || e2e_fail "$name" "the three members must each answer and name one leader, without an error"
  members=$(e2e_quorum_members "$Q_KEEP_IP" | awk '{ print $1, $3 }')
  printf '%s\n' "$members"
  [[ $members == $'small-cp-1 false\nsmall-cp-2 false\nsmall-cp-3 false' ]] || e2e_fail "$name" "etcd must have three voting members, one on each control plane"
}

e2e_three_stage() {
  export TALOSCONFIG
  TALOSCONFIG=$(e2e_adopter autark8s cluster talosconfig small)
  e2e_step etcd "$E2E_WORK/etcd.log" e2e_judge_etcd
  e2e_say "cluster-3-cp: every step passed"
}
