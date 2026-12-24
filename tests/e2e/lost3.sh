#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run after the cluster stage passes on the copy tests/e2e/three.sh made, with the first three hosts. It destroys the VM and
# the volumes of small-cp-1, the first control plane by name, on small-host and replaces it with small-cp-0 on the same host, by the commands of
# docs/runbooks/replace-a-control-plane-while-etcd-has-quorum.md, in the run's copy. The fault is made with virsh and is not a runbook step. Each runbook
# command runs as the adopter (e2e_runbook) and is printed first. The judgements of move.sh and move3.sh that hold for this run are theirs.

e2e_lost3_names() {
  e2e_move_names
  L_DEAD=small-cp-1 L_DEAD_HOST=small-host L_DEAD_IP=10.32.1.10 L_NEW=small-cp-0 L_NEW_IP=10.32.1.14
  L_KEEP=(small-cp-2 small-cp-3) L_KEEP_IPS=(10.32.1.12 10.32.1.13)
  L_ADDRS=("$(e2e_host_address 4)" "$(e2e_host_address 5)" "$(e2e_host_address 6)")
  export M_OLD=$L_DEAD M_OLD_HOST=$L_DEAD_HOST M_OLD_IP=$L_DEAD_IP M_NEW=$L_NEW M_NEW_HOST=$L_DEAD_HOST
  export M_NEW_OCTET=14 M_NEW_MEM_MIB=6144 M_NEW_IP=$L_NEW_IP M_NEW_ADDR=${L_ADDRS[0]} M_AFTER_ADDRS=${L_ADDRS[*]}
}

# The members etcd lists to the first control plane that is left are exactly these hostnames, every one a voting member.
e2e_lost3_members_are() {
  [[ $(e2e_move_members "${L_KEEP_IPS[0]}") == "$(printf '%s false\n' "$@" | sort)" ]]
}

# Whether the control plane at the address answers an etcd status.
e2e_lost3_answers() {
  e2e_adopter timeout 20 talosctl -n "$1" etcd status 2>/dev/null | awk 'NR > 1 { rows++ } END { exit rows != 1 }'
}

# How many control planes answer an etcd status, each asked on its own.
e2e_lost3_answering() {
  local ip n=0
  for ip in "$@"; do
    if e2e_lost3_answers "$ip"; then n=$((n + 1)); fi
  done
  echo "$n"
}

# The two control planes that are left answer, and the lost one does not.
e2e_lost3_only_survivors_answer() {
  e2e_lost3_answers "${L_KEEP_IPS[0]}" && e2e_lost3_answers "${L_KEEP_IPS[1]}" && ! e2e_lost3_answers "$L_DEAD_IP"
}

# The checks of the page's step 1, after its credentials, each command judged.
e2e_lost3_checks() {
  local ip out
  e2e_runbook "talosctl -n ${L_KEEP_IPS[0]} etcd members"
  for ip in "${L_KEEP_IPS[@]}"; do
    e2e_runbook "talosctl -n $ip etcd status" || e2e_fail loss "$ip does not answer an etcd status"
  done
  e2e_runbook "kubectl get nodes"
  ! e2e_runbook "talosctl -n $L_DEAD_IP etcd status" || e2e_fail loss "$L_DEAD answers an etcd status after the loss"
  if out=$(e2e_runbook "ssh root@${L_ADDRS[0]} virsh domstate $L_DEAD" 2>&1); then
    e2e_fail loss "the host still has $L_DEAD: $out"
  fi
  echo "$out"
  [[ $out == *"failed to get domain"* ]] || e2e_fail loss "virsh did not say there is no domain $L_DEAD: $out"
}

e2e_lost3_before() {
  e2e_lost3_members_are "${L_KEEP[@]}" "$L_DEAD" || e2e_fail before "the cluster must start with three voting etcd members"
  e2e_layers_ready || e2e_fail before "every Flux layer must be Ready before the loss"
  e2e_nodes_ready || e2e_fail before "every node must be Ready before the loss"
  e2e_say "finding: before the loss, etcd's leader is $(e2e_lost3_leader)"
}

# The name of etcd's leader, as the first control plane that is left sees it.
e2e_lost3_leader() {
  local id
  id=$(e2e_adopter talosctl -n "${L_KEEP_IPS[0]}" etcd status | awk 'NR > 1 { for (i = NF; i > 3; i--) if ($i == "true" || $i == "false") { print $(i - 4); break } }')
  e2e_adopter talosctl -n "${L_KEEP_IPS[0]}" etcd members | awk -v id="$id" 'NR > 1 && $2 == id { print $3 }'
}

# Step 1 of the page, after the loss, from a shell that has no kubeconfig of the cluster.
e2e_lost3_kubeconfig() {
  local ip=${L_KEEP_IPS[0]}
  if e2e_broken lost3:kubeconfig; then
    ip=$L_DEAD_IP
  fi
  local folder
  folder=$(e2e_adopter autark8s cluster runtime-folder small) || e2e_fail kubeconfig "no runtime folder to take the old kubeconfig from"
  rm -f -- "$folder/kubeconfig"
  e2e_runbook 'export KUBECONFIG=/dev/null TALOSCONFIG=/dev/null
config="$(autark8s cluster talosconfig small)" &&
  export TALOSCONFIG="$config" &&
  folder="$(autark8s cluster runtime-folder small)" &&
  talosctl -n '"$ip"' kubeconfig --force --merge=false "$folder/kubeconfig" &&
  export KUBECONFIG="$folder/kubeconfig"
kubectl get nodes' || e2e_fail kubeconfig "with $L_DEAD lost, step 1 gives no kubeconfig that reaches the cluster"
}

# The VM and every volume of the control plane are gone from its host.
e2e_lost3_destroy() {
  e2e_select_host "$L_DEAD_HOST"
  e2e_host_ssh "virsh destroy $L_DEAD; virsh undefine $L_DEAD --nvram || virsh undefine $L_DEAD
for pool in \$(virsh pool-list --all --name); do
  for vol in \$(virsh vol-list \$pool | awk 'NR > 2 && /$L_DEAD/ { print \$1 }'); do virsh vol-delete \$vol --pool \$pool; done
done
true"
  local left
  left=$(e2e_left_on_host "$L_DEAD") || e2e_fail loss "could not list the VMs and volumes of $L_DEAD_HOST"
  [[ -z $left ]] || e2e_fail loss "$L_DEAD_HOST still has: $left"
}

e2e_lost3_loss() {
  if ! e2e_broken lost3:loss; then
    e2e_lost3_destroy
  fi
  e2e_wait 300 e2e_lost3_only_survivors_answer || e2e_fail loss "after the loss ${L_KEEP[*]} must answer an etcd status, and $L_DEAD must not"
  e2e_lost3_kubeconfig
  e2e_lost3_checks
  e2e_lost3_members_are "${L_KEEP[@]}" "$L_DEAD" || e2e_fail loss "etcd must still list three members, the dead one among them"
  e2e_move_api loss "${L_ADDRS[@]}"
  e2e_wait 300 eval '[[ $(kubectl --request-timeout=30s get node "$L_DEAD" -o jsonpath="{.status.conditions[?(@.type==\"Ready\")].status}") =~ ^(False|Unknown)$ ]]' \
    || e2e_fail loss "$L_DEAD is still Ready after the loss"
}

# The member is dead and in the topology. Nothing is applied: the dry run shows whether sync would bootstrap, start or replace what it must not.
e2e_lost3_sync_dead() {
  if e2e_broken lost3:bootstrap; then
    e2e_adopter autark8s cluster tofu "$M_CLUSTER" -- taint module.cluster.module.talos_cluster.talos_cluster.this
  fi
  local dry=$E2E_WORK/sync-dead.log status=0
  e2e_runbook "autark8s cluster sync $M_CLUSTER" >"$dry" || status=$?
  cat "$dry"
  e2e_plain "$dry"
  ((status == 0)) || e2e_fail bootstrap "with $L_DEAD lost, sync's dry run fails: $(tail -n 3 "$dry.plain" | tr '\n' ' ' | cut -c1-300)"
  rg -q '^Plan: |nothing changed' "$dry.plain" || e2e_fail bootstrap "with $L_DEAD lost, sync printed no plan"
  rg -n '^Plan:|^dns: |will be (created|updated|destroyed|replaced)|must be replaced' "$dry.plain" || true
  ! rg -q 'talos_cluster\.this (is tainted, so it |)(must|will) be (replaced|created)' "$dry.plain" || e2e_fail bootstrap "with $L_DEAD lost, sync's plan bootstraps a new etcd (talos_cluster is created or replaced)"
  if rg -q "vm\[\"$L_DEAD\"\]\.libvirt_domain\.this (will be (created|updated)|must be replaced)" "$dry.plain"; then
    e2e_say "finding: with $L_DEAD lost and in the topology, sync's plan would make its VM again"
  else
    e2e_say "finding: with $L_DEAD lost and in the topology, sync's plan does not make its VM"
  fi
  rg "libvirt_domain\.this (will be|must be)" "$dry.plain" | rg -v "vm\[\"$L_DEAD\"\]" | sed 's/^/e2e: finding: another domain in that plan: /' || true
  e2e_say "finding: sync's plan, with $L_DEAD lost: $(rg '^Plan:|nothing changed' "$dry.plain" | head -n 1)"
}

e2e_lost3_remove_member() {
  local id
  id=$(e2e_adopter talosctl -n "${L_KEEP_IPS[0]}" etcd members | awk -v dead="$L_DEAD" 'NR > 1 && $3 == dead { print $2 }')
  [[ -n $id ]] || e2e_fail member "etcd lists no member named $L_DEAD"
  if ! e2e_broken lost3:member; then
    e2e_runbook "talosctl -n ${L_KEEP_IPS[0]} etcd members
talosctl -n ${L_KEEP_IPS[0]} etcd remove-member $id"
  fi
  e2e_wait 60 e2e_lost3_members_are "${L_KEEP[@]}" || e2e_fail member "etcd must list only ${L_KEEP[*]} after the removal"
  e2e_runbook "kubectl delete node $L_DEAD"
  e2e_move_api member "${L_ADDRS[@]}"
}

e2e_lost3_edit_topology() {
  DEAD=$L_DEAD NEW=$L_NEW HOST=$L_DEAD_HOST yq -i 'del(.node_pools.controlplane.nodes[strenv(DEAD)]) |
    .node_pools.controlplane.nodes[strenv(NEW)] = {"host": strenv(HOST), "vcpu": 2, "cpu_pool": "shared", "cpu_shares": 1024,
    "memory_mib": env(M_NEW_MEM_MIB), "storage_pool": "vms", "system_disk_gib": 20, "ip_last_octet": env(M_NEW_OCTET)}' "$E2E_PROJECT/$M_TOPOLOGY"
}

# What step 4.2 of the page answers no to in a plan, its colours taken off: each line it refuses, and each expected one that is missing.
e2e_lost3_plan_stops() {
  local plan=$1 new=$2 dead=$3 want
  rg 'talos_cluster\.this (is tainted, so it |)(must|will) be (replaced|created)' "$plan" || true
  rg '\.libvirt_(domain|volume)\..* (must|will) be (updated|replaced|destroyed)' "$plan" || true
  rg '\.vm\["[^"]+"\]\.libvirt_(domain|volume)\..* will be created' "$plan" | rg -vF "vm[\"$new\"]" || true
  for want in "vm[\"$new\"].libvirt_domain.this will be created" "vm[\"$new\"].libvirt_volume.system_controlplane[0] will be created" \
    "vm[\"$new\"].libvirt_volume.config_iso will be created" "talos_machine.this[\"$new\"] will be created" \
    "talos_machine.this[\"$dead\"] will be destroyed"; do
    rg -qF "$want" "$plan" || echo "missing: $want"
  done
}

e2e_lost3_replace() {
  e2e_lost3_edit_topology
  e2e_move_commit_topology 'Replace the lost control plane'
  if e2e_broken lost3:plan; then
    e2e_adopter autark8s cluster tofu "$M_CLUSTER" -- taint "module.host[\"small-host-2\"].module.vm[\"${L_KEEP[0]}\"].libvirt_domain.this"
  fi
  local dry=$E2E_WORK/sync-replace.log
  e2e_runbook "autark8s cluster sync $M_CLUSTER" >"$dry"
  cat "$dry"
  e2e_plain "$dry"
  ! rg -q '^dns: would ' "$dry.plain" || e2e_fail replace "the plan changes DNS, and the host of the control plane stays the same"
  local stops
  stops=$(e2e_lost3_plan_stops "$dry.plain" "$L_NEW" "$L_DEAD")
  [[ -z $stops ]] || e2e_fail replace "step 4.2 answers no to this plan: $(tr -s ' \n' ' ' <<<"$stops")"
  e2e_move_no_replace "$dry" replace
  e2e_move3_apply_join
  e2e_runbook "autark8s host configure $L_DEAD_HOST --apply"
}

e2e_lost3_joined() {
  local ip hosts addr
  e2e_wait 600 eval 'e2e_lost3_members_are "${L_KEEP[@]}" "$L_NEW" && kubectl --request-timeout=30s get node "$L_NEW"' \
    || e2e_fail joined "$L_NEW is not a voting etcd member and a node within 10 minutes, with $L_DEAD gone"
  e2e_runbook "talosctl -n ${L_KEEP_IPS[0]} etcd members
talosctl -n ${L_KEEP_IPS[0]},${L_KEEP_IPS[1]},$L_NEW_IP etcd status
kubectl wait node/$L_NEW --for=condition=Ready --timeout=5m
talosctl -n ${L_KEEP_IPS[0]},$M_WORKER_IP,${L_KEEP_IPS[1]},$L_NEW_IP get statichosts"
  e2e_wait 300 e2e_move_new_pods_ready || e2e_fail joined "$L_NEW's API server, controller manager and scheduler are not Ready"
  for ip in "${L_KEEP_IPS[0]}" "$M_WORKER_IP" "${L_KEEP_IPS[1]}" "$L_NEW_IP"; do
    hosts=$(e2e_adopter talosctl -n "$ip" get statichosts "$M_API" | awk 'NR > 1 { $1 = ""; print }')
    for addr in "${L_KEEP_IPS[@]}" "$L_NEW_IP"; do
      rg -q "$addr" <<<"$hosts" || e2e_fail joined "$ip does not list $addr for $M_API"
    done
    ! rg -q "$L_DEAD_IP" <<<"$hosts" || e2e_fail joined "$ip still lists $L_DEAD_IP for $M_API"
  done
  e2e_move3_proxies_are joined "$L_DEAD_HOST:$L_NEW" small-host-2:"${L_KEEP[0]}" small-host-3:"${L_KEEP[1]}"
  e2e_move_api joined "${L_ADDRS[@]}"
}

e2e_judge_lost3_etcd() {
  e2e_lost3_members_are "${L_KEEP[@]}" "$L_NEW" || e2e_fail etcd "etcd must have three voting members, ${L_KEEP[*]} and $L_NEW, and not $L_DEAD"
  [[ $(e2e_lost3_answering "${L_KEEP_IPS[@]}" "$L_NEW_IP") == 3 ]] || e2e_fail etcd "the three members do not all answer"
}

e2e_judge_lost3_nodes() {
  if e2e_broken lost3:nodes; then
    e2e_select_host small-host-2
    e2e_host_ssh virsh suspend small-worker-1
    kubectl --request-timeout=210s wait --for=condition=Ready=Unknown node/small-worker-1 --timeout=120s
  fi
  kubectl --request-timeout=30s get nodes
  kubectl --request-timeout=30s get nodes -o json | jq -e --argjson names "$(printf '%s\n' "$L_NEW" "${L_KEEP[@]}" small-worker-1 | jq -R . | jq -s .)" '
    ([.items[].metadata.name] | sort) == ($names | sort) and
    all(.items[]; any(.status.conditions[]; .type == "Ready" and .status == "True"))' >/dev/null \
    || e2e_fail nodes "the nodes must be ${L_KEEP[*]}, $L_NEW and small-worker-1, all Ready"
}

# The worker's Cilium agent has a backend for the API's Service address at each control plane that is there, and at no other.
e2e_judge_lost3_cilium() {
  local agent services backends want L_BREAK_BACKEND=''
  agent=$(kubectl --request-timeout=30s -n kube-system get pod -l k8s-app=cilium --field-selector spec.nodeName=small-worker-1 -o name)
  [[ -n $agent ]] || e2e_fail cilium "no Cilium agent runs on small-worker-1"
  if e2e_broken lost3:cilium; then
    L_BREAK_BACKEND=$L_DEAD_IP
  fi
  services=$(kubectl --request-timeout=30s -n kube-system exec "$agent" -c cilium-agent -- cilium-dbg service list) \
    || e2e_fail cilium "the worker's Cilium agent does not answer"
  backends=$(awk '/^[0-9]+ / { found = ($2 == "10.96.0.1:443/TCP") } found && /=>/ && /\(active\)/ { for (i = 1; i <= NF; i++) if ($i ~ /:6443\/TCP$/) { sub(/:6443\/TCP$/, "", $i); print $i } }' <<<"$services" | sort | paste -sd,)
  want=$(printf '%s\n' "${L_KEEP_IPS[@]}" "$L_NEW_IP" ${L_BREAK_BACKEND:+"$L_BREAK_BACKEND"} | sort | paste -sd,)
  e2e_say "finding: the worker's Cilium has backends $backends for 10.96.0.1:443"
  [[ -n $want && $backends == "$want" ]] || e2e_fail cilium "the worker's Cilium has backends [$backends] for 10.96.0.1:443, and the control planes are [$want]"
}

e2e_lost3_final() {
  e2e_judge_move_settled
  e2e_runbook "kubectl get nodes
kubectl -n flux-system get kustomizations"
  e2e_judge_lost3_etcd
  e2e_judge_lost3_nodes
  e2e_judge_move_flux
  e2e_judge_move3_pods
  e2e_judge_lost3_cilium
  e2e_judge_move_gone
}

e2e_lost3_stage() {
  e2e_lost3_names
  export TALOSCONFIG
  TALOSCONFIG=$(e2e_adopter autark8s cluster talosconfig "$M_CLUSTER")
  e2e_step lost-before "$E2E_WORK/lost-before.log" e2e_lost3_before
  e2e_step lost-loss "$E2E_WORK/lost-loss.log" e2e_lost3_loss
  e2e_step lost-sync "$E2E_WORK/lost-sync.log" e2e_lost3_sync_dead
  e2e_step lost-member "$E2E_WORK/lost-member.log" e2e_lost3_remove_member
  e2e_step lost-replace "$E2E_WORK/lost-replace.log" e2e_lost3_replace
  e2e_step lost-joined "$E2E_WORK/lost-joined.log" e2e_lost3_joined
  e2e_step lost-final "$E2E_WORK/lost-final.log" e2e_lost3_final
  rg 'finding:' "$E2E_WORK"/lost-*.log >&2 || true
  e2e_say "lost3: every step passed"
}
