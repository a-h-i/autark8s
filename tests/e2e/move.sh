#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run after the cluster stage passes. It moves the small cluster's control plane from small-host to small-host-2
# with the commands of docs/runbooks/move-a-control-plane.md, in the run's copy. The new control plane has 5120 MiB so that it fits
# beside the worker on the 16 GiB server. Each runbook command runs as the adopter (e2e_runbook) and is printed first, so a step's
# log shows the commands in the order the page gives them.

e2e_move_names() {
  M_CLUSTER=small M_OLD=small-cp-1 M_NEW=small-cp-2 M_OLD_HOST=small-host M_NEW_HOST=small-host-2
  M_OLD_IP=10.32.1.10 M_NEW_IP=10.32.1.12 M_WORKER_IP=10.32.1.11
  M_OLD_ADDR=$(e2e_host_address) M_NEW_ADDR=$(e2e_host_address 5)
  M_API=$(yq -er .api_hostname "$E2E_PROJECT/topology/clusters/small.yaml")
  M_TOPOLOGY=topology/clusters/small.yaml
  M_SNAPSHOT=etcd-before-move.snapshot
  M_AFTER_ADDRS=$M_NEW_ADDR
  export M_NEW_OCTET=12 M_NEW_MEM_MIB=5120
}

# "<hostname> <learner>" for each member etcd lists to the node at the address.
e2e_move_members() {
  e2e_adopter talosctl -n "$1" etcd members | awk 'NR > 1 { print $3, $NF }' | sort
}

# The raft index of each node that answers, one per line: the field three before LEARNER, since a row's columns need not line up with the header's.
e2e_move_raft_indexes() {
  e2e_adopter talosctl -n "$1" etcd status | awk 'NR > 1 { for (i = NF; i > 3; i--) if ($i == "true" || $i == "false") { print $(i - 3); break } }'
}

# Both nodes answer, and their raft indexes differ by at most 10: the cluster writes between the two reads.
e2e_move_raft_close() {
  e2e_move_raft_indexes "$1" | awk 'NR == 1 { low = high = $1 } { if ($1 < low) low = $1; if ($1 > high) high = $1 } END { exit !(NR == 2 && high - low <= 10) }'
}

# The API answers: through its name, and at the address of each host named.
e2e_move_api() {
  local step=$1 address
  shift
  e2e_wait 180 kubectl --request-timeout=20s get --raw /readyz || e2e_fail "$step" "the API does not answer through $M_API"
  for address in "$@"; do
    [[ $(curl -sk --max-time 20 --resolve "$M_API:6443:$address" "https://$M_API:6443/version" -o /dev/null -w '%{http_code}') == 401 ]] \
      || e2e_fail "$step" "the API proxy at $address does not pass a connection to a control plane (expected status 401)"
  done
}

# The proxy's config on a host names the servers of the cluster's backend and, with a backup, the other host.
e2e_move_proxy_servers() {
  e2e_host_ssh "grep -E '^ *server ' /etc/haproxy/haproxy.cfg" | awk '{ print $2 ($4 == "backup" ? " backup" : "") }' | LC_ALL=C sort -u
}

e2e_move_before() {
  e2e_runbook 'eval "$(autark8s cluster kubeconfig small)"
export TALOSCONFIG="$(autark8s cluster talosconfig small)"
talosctl -n '"$M_OLD_IP"' etcd members
kubectl -n flux-system get kustomizations
kubectl get pods -A -o wide --field-selector spec.nodeName='"$M_OLD"
  [[ $(e2e_move_members "$M_OLD_IP") == "$M_OLD false" ]] || e2e_fail before "the cluster must start with one etcd member, $M_OLD"
  e2e_layers_ready || e2e_fail before "every Flux layer must be Ready before the move"
}

e2e_move_edit_topology_add() {
  M_NEW=$M_NEW M_NEW_HOST=$M_NEW_HOST yq -i '.node_pools.controlplane.nodes[strenv(M_NEW)] = {
    "host": strenv(M_NEW_HOST), "vcpu": 2, "cpu_pool": "shared", "cpu_shares": 1024, "memory_mib": env(M_NEW_MEM_MIB),
    "storage_pool": "vms", "system_disk_gib": 20, "ip_last_octet": env(M_NEW_OCTET)}' "$E2E_PROJECT/$M_TOPOLOGY"
}

e2e_move_edit_topology_remove() {
  M_OLD=$M_OLD yq -i 'del(.node_pools.controlplane.nodes[strenv(M_OLD)])' "$E2E_PROJECT/$M_TOPOLOGY"
}

# After a topology edit: the files, the checks, the commit.
e2e_move_commit_topology() {
  e2e_runbook "autark8s cluster sync $M_CLUSTER --files-only
autark8s check --only topology-schema --only host-capacity"
  git -C "$E2E_PROJECT" add -A
  git -C "$E2E_PROJECT" diff --cached --quiet \
    || git -C "$E2E_PROJECT" -c user.name=e2e -c user.email=e2e@example.invalid commit -qm "$1"
}

e2e_move_proxy_new() {
  e2e_runbook "autark8s host configure $M_NEW_HOST"
  e2e_runbook "autark8s host configure $M_NEW_HOST --apply"
  e2e_runbook "autark8s host configure $M_OLD_HOST --apply"
}

# A plan that replaces talos_cluster would bootstrap a second etcd: the runbook says to answer no. A tainted resource reads "is tainted, so it must be replaced".
e2e_move_no_replace() {
  e2e_plain "$1"
  ! rg -q 'talos_cluster\.this (is tainted, so it |)(must|will) be replaced' "$1.plain" || e2e_fail "$2" "the plan replaces talos_cluster"
  rg -q 'talos_cluster\.this will be updated in-place' "$1.plain" || e2e_fail "$2" "the plan does not change talos_cluster in place"
}

e2e_move_join() {
  if e2e_broken "$E2E_STAGE:replace"; then
    e2e_adopter autark8s cluster tofu "$M_CLUSTER" -- taint module.cluster.module.talos_cluster.talos_cluster.this
  fi
  e2e_move_edit_topology_add
  e2e_move_commit_topology 'Add the second control plane'
  e2e_move_proxy_new
  local dry=$E2E_WORK/sync-join.log
  e2e_runbook "autark8s cluster sync $M_CLUSTER" >"$dry"
  cat "$dry"
  e2e_plain "$dry"
  rg -q "would change $M_API A .*$M_NEW_ADDR" "$dry.plain" || e2e_fail join "the DNS plan does not add $M_NEW_HOST's address to the API name"
  rg -q "module\.cluster\.module\.talos_cluster\.talos_machine\.this\[\"$M_NEW\"\] will be created" "$dry.plain" || e2e_fail join "the plan does not create $M_NEW's Talos machine"
  rg -q "module\.host\[\"$M_NEW_HOST\"\]\.module\.vm\[\"$M_NEW\"\]\.libvirt_domain\.this will be created" "$dry.plain" || e2e_fail join "the plan does not create $M_NEW's domain"
  e2e_move_no_replace "$dry" join
  e2e_runbook "autark8s cluster sync $M_CLUSTER --apply"
}

e2e_move_new_pods_ready() {
  kubectl --request-timeout=30s -n kube-system get pods -o json --field-selector "spec.nodeName=$M_NEW" | jq -e '
    ([.items[] | select(.metadata.name | test("^kube-(apiserver|controller-manager|scheduler)-")) | select(any(.status.conditions[]?; .type == "Ready" and .status == "True"))] | length) == 3'
}

e2e_move_joined() {
  e2e_wait 600 eval '[[ $(e2e_move_members "$M_OLD_IP") == "$M_OLD false
$M_NEW false" ]] && kubectl --request-timeout=30s get node "$M_NEW"' || e2e_fail joined "$M_NEW is not a voting etcd member and a node within 10 minutes"
  e2e_runbook "talosctl -n $M_OLD_IP etcd members
talosctl -n $M_OLD_IP,$M_NEW_IP etcd status
kubectl wait node/$M_NEW --for=condition=Ready --timeout=5m
talosctl -n $M_OLD_IP,$M_WORKER_IP,$M_NEW_IP get statichosts
curl -sk --resolve $M_API:6443:$M_NEW_ADDR https://$M_API:6443/version -w '%{http_code}\n'"
  [[ $(e2e_move_members "$M_OLD_IP") == "$M_OLD false
$M_NEW false" ]] || e2e_fail joined "etcd must have two members, $M_OLD and $M_NEW, and no learner"
  e2e_wait 60 e2e_move_raft_close "$M_OLD_IP,$M_NEW_IP" || e2e_fail joined "the two members do not answer at the same raft index, give or take a few"
  e2e_wait 300 e2e_move_new_pods_ready || e2e_fail joined "$M_NEW's API server, controller manager and scheduler are not Ready"
  local ip hosts
  for ip in $M_OLD_IP $M_WORKER_IP $M_NEW_IP; do
    hosts=$(e2e_adopter talosctl -n "$ip" get statichosts "$M_API")
    rg -q "$M_OLD_IP.*$M_NEW_IP|$M_NEW_IP.*$M_OLD_IP" <<<"$hosts" || e2e_fail joined "$ip does not list both control planes for $M_API"
  done
  e2e_select_host "$M_OLD_HOST"
  [[ $(e2e_move_proxy_servers) == "$M_OLD"$'\n'"$M_NEW_HOST backup" ]] || e2e_fail joined "the proxy on $M_OLD_HOST must have $M_OLD as its server and $M_NEW_HOST as a backup"
  e2e_select_host "$M_NEW_HOST"
  [[ $(e2e_move_proxy_servers) == "$M_NEW"$'\n'"$M_OLD_HOST backup" ]] || e2e_fail joined "the proxy on $M_NEW_HOST must have $M_NEW as its server and $M_OLD_HOST as a backup"
  e2e_move_api joined "$M_OLD_ADDR" "$M_NEW_ADDR"
}

e2e_move_snapshot() {
  e2e_runbook "talosctl -n $M_OLD_IP etcd snapshot \"\$XDG_RUNTIME_DIR/autark8s/$M_CLUSTER/$M_SNAPSHOT\""
  e2e_adopter bash -c "test -s \"\$XDG_RUNTIME_DIR/autark8s/$M_CLUSTER/$M_SNAPSHOT\"" || e2e_fail snapshot "the snapshot is empty or missing"
}

e2e_move_domain_state() {
  e2e_select_host "$M_OLD_HOST"
  e2e_host_ssh virsh domstate "$M_OLD" 2>/dev/null
}

e2e_move_reset() {
  if ! e2e_broken "$E2E_STAGE:etcd"; then
    e2e_runbook "talosctl -n $M_OLD_IP reset --wait=false"
  fi
  e2e_wait 600 eval '[[ $(e2e_move_members "$M_NEW_IP") == "$M_NEW false" ]]' || e2e_fail etcd "etcd must have one member, $M_NEW, after the reset"
  e2e_wait 300 eval '[[ $(e2e_move_domain_state) == "shut off" ]]' || e2e_fail reset "$M_OLD's VM is not shut off after its reset"
  e2e_runbook "talosctl -n $M_NEW_IP etcd members
ssh root@$M_OLD_ADDR virsh domstate $M_OLD
kubectl delete node $M_OLD"
  e2e_move_api reset "$M_OLD_ADDR" "$M_NEW_ADDR"
}

# The old VM is reset and still in the topology. Nothing is applied: the dry run shows whether sync would start the VM again.
e2e_move_hazard() {
  local dry=$E2E_WORK/sync-hazard.log
  e2e_runbook "autark8s cluster sync $M_CLUSTER" >"$dry"
  e2e_plain "$dry"
  rg -n 'libvirt_domain\.this will be|running +=|^Plan:' "$dry.plain" || true
  if awk -v header="module.host[\"$M_OLD_HOST\"].module.vm[\"$M_OLD\"].libvirt_domain.this will be updated in-place" '
    /^  # / { inside = index($0, header) > 0 }
    inside && /running +=.*false -> true/ { found = 1 }
    END { exit !found }' "$dry.plain"; then
    e2e_say "finding: with $M_OLD reset and in the topology, sync's plan starts its VM again (running = false -> true)"
  else
    e2e_say "finding: with $M_OLD reset and in the topology, sync's plan does not start its VM again"
  fi
}

# The addresses a sync's DNS plan gives the API name, sorted and joined by commas.
e2e_move_dns_values() {
  sed -En "s/.*would change $M_API A (.*) in [^ ,]+, from .*/\1/p" "$1" | tr -d ' ' | tr ',' '\n' | sort | paste -sd,
}

e2e_move_leave() {
  if ! e2e_broken "$E2E_STAGE:disk"; then
    e2e_move_edit_topology_remove
  fi
  e2e_move_commit_topology 'Remove the old control plane'
  local dry=$E2E_WORK/sync-leave.log
  e2e_runbook "autark8s cluster sync $M_CLUSTER" >"$dry"
  cat "$dry"
  e2e_plain "$dry"
  rg -q "^ +$M_OLD's system disk on $M_OLD_HOST$" "$dry.plain" || e2e_fail disk "sync's dry run does not list $M_OLD's system disk among the volumes it deletes"
  rg -q "^$M_OLD is a control plane: its etcd member is lost" "$dry.plain" || e2e_fail disk "sync's dry run does not name $M_OLD as a control plane whose etcd member the disk holds"
  [[ $(e2e_move_dns_values "$dry.plain") == "$(printf '%s\n' "$M_AFTER_ADDRS" | tr ' ' '\n' | sort | paste -sd,)" ]] \
    || e2e_fail leave "the DNS plan does not leave the API name with only the addresses of the hosts that keep a control plane ($M_AFTER_ADDRS)"
  rg -q "talos_machine\.this\[\"$M_OLD\"\] will be destroyed" "$dry.plain" || e2e_fail leave "the plan does not destroy $M_OLD's Talos machine"
  e2e_move_no_replace "$dry" leave
  [[ $(rg -c 'is a control plane' "$dry.plain") == 1 ]] || e2e_fail leave "sync names a control plane other than $M_OLD"
  e2e_runbook "autark8s cluster sync $M_CLUSTER --apply"
}

e2e_move_proxies_after() {
  e2e_wait 420 eval '[[ $(getent ahostsv4 "$M_API" | awk "{ print \$1 }" | sort -u) == "$M_NEW_ADDR" ]]' \
    || e2e_fail proxies "the API name still resolves to more than $M_NEW_HOST's address after its TTL"
  e2e_runbook "autark8s host configure $M_OLD_HOST --apply"
  e2e_runbook "autark8s host configure $M_NEW_HOST --apply"
  e2e_select_host "$M_OLD_HOST"
  [[ $(e2e_host_ssh 'systemctl is-active haproxy; test -e /etc/haproxy/haproxy.cfg && echo config' || true) == inactive ]] \
    || e2e_fail proxies "$M_OLD_HOST still runs HAProxy or keeps its config"
  e2e_select_host "$M_NEW_HOST"
  [[ $(e2e_move_proxy_servers) == "$M_NEW" ]] || e2e_fail proxies "the proxy on $M_NEW_HOST must have only $M_NEW as its server"
  if e2e_broken "$E2E_STAGE:api"; then
    e2e_host_ssh systemctl stop haproxy
  fi
  e2e_move_api api "$M_NEW_ADDR"
}

e2e_judge_move_etcd() {
  [[ $(e2e_move_members "$M_NEW_IP") == "$M_NEW false" ]] || e2e_fail etcd "etcd must have one member, $M_NEW"
}

e2e_judge_move_nodes() {
  if e2e_broken "$E2E_STAGE:nodes"; then
    e2e_select_host "$M_NEW_HOST"
    e2e_host_ssh virsh suspend small-worker-1
    kubectl --request-timeout=210s wait --for=condition=Ready=Unknown node/small-worker-1 --timeout=120s
  fi
  kubectl --request-timeout=30s get nodes
  kubectl --request-timeout=30s get nodes -o json | jq -e --arg new "$M_NEW" '
    ([.items[].metadata.name] | sort) == [$new, "small-worker-1"] and
    all(.items[]; any(.status.conditions[]; .type == "Ready" and .status == "True"))' >/dev/null \
    || e2e_fail nodes "the nodes must be $M_NEW and small-worker-1, both Ready"
}

e2e_judge_move_flux() {
  e2e_wait 600 e2e_layers_ready || e2e_fail flux "the Flux layers did not become Ready after the move"
  if e2e_broken "$E2E_STAGE:flux"; then
    flux --timeout=5m suspend kustomization apps
  fi
  kubectl --request-timeout=30s -n flux-system get kustomizations
  e2e_layers_ready || e2e_fail flux "a layer is suspended or not Ready"
}

# The old VM and its volumes are gone from the first host.
e2e_judge_move_gone() {
  e2e_select_host "$M_OLD_HOST"
  if e2e_broken "$E2E_STAGE:gone"; then
    e2e_host_ssh virsh vol-create-as vms "$M_OLD-stray" 4M
  fi
  local listing left
  listing=$(e2e_host_ssh 'virsh list --all --name; for pool in $(virsh pool-list --all --name); do virsh vol-list "$pool" | tail -n +3; done; lvs --noheadings -o lv_name') \
    || e2e_fail gone "could not list the VMs and volumes of $M_OLD_HOST"
  left=$(rg "$M_OLD" <<<"$listing" || true)
  [[ -z $left ]] || e2e_fail gone "$M_OLD_HOST still has: $left"
}

e2e_judge_move_dns() {
  local records
  records=$(e2e_adopter autark8s cluster tofu "$M_CLUSTER" -- output dns_records)
  [[ $(rg -o '"value" = "[^"]+"' <<<"$records") == "\"value\" = \"$M_NEW_ADDR\"" ]] || e2e_fail dns "dns_records must hold only $M_NEW_HOST's address"
}

e2e_judge_move_settled() {
  if e2e_broken "$E2E_STAGE:settled"; then
    yq -i '.node_pools.worker.nodes.small-worker-1.vcpu = 3' "$E2E_PROJECT/$M_TOPOLOGY"
  fi
  e2e_runbook "autark8s cluster sync $M_CLUSTER" | tee "$E2E_WORK/sync-settled.log"
  e2e_plain "$E2E_WORK/sync-settled.log"
  rg -q "^$M_CLUSTER matches its topology: nothing changed$" "$E2E_WORK/sync-settled.log.plain" || e2e_fail settled "a sync after the move changes something"
}

e2e_move_final() {
  e2e_judge_move_settled
  e2e_runbook "kubectl get nodes
kubectl -n flux-system get kustomizations
autark8s cluster tofu $M_CLUSTER -- output dns_records"
  e2e_judge_move_etcd
  e2e_judge_move_nodes
  e2e_judge_move_flux
  e2e_judge_move_gone
  e2e_judge_move_dns
}

e2e_move_stage() {
  e2e_move_names
  export TALOSCONFIG
  TALOSCONFIG=$(e2e_adopter autark8s cluster talosconfig "$M_CLUSTER")
  e2e_step move-before "$E2E_WORK/move-before.log" e2e_move_before
  e2e_step move-join "$E2E_WORK/move-join.log" e2e_move_join
  e2e_step move-joined "$E2E_WORK/move-joined.log" e2e_move_joined
  e2e_step move-snapshot "$E2E_WORK/move-snapshot.log" e2e_move_snapshot
  e2e_step move-reset "$E2E_WORK/move-reset.log" e2e_move_reset
  e2e_step move-hazard "$E2E_WORK/move-hazard.log" e2e_move_hazard
  cat "$E2E_WORK/move-hazard.log" >&2
  e2e_step move-leave "$E2E_WORK/move-leave.log" e2e_move_leave
  e2e_step move-proxies "$E2E_WORK/move-proxies.log" e2e_move_proxies_after
  e2e_step move-final "$E2E_WORK/move-final.log" e2e_move_final
  e2e_say "move: every step passed"
}
