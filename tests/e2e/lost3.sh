#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run after the cluster stage passes on the copy tests/e2e/three.sh made, with the first three hosts. It destroys the VM and
# the volumes of small-cp-1, the first control plane by name, on small-host and makes it again with one sync, by the commands of
# docs/runbooks/replace-a-control-plane-while-etcd-has-quorum.md, in the run's copy. The fault is made with virsh and is not a runbook step. Each
# runbook command runs as the adopter (e2e_runbook) and is printed first. The judgements of move.sh and move3.sh that hold for this run are theirs.

e2e_lost3_names() {
  e2e_move_names
  L_DEAD=small-cp-1 L_DEAD_HOST=small-host L_DEAD_IP=10.32.1.10
  L_KEEP=(small-cp-2 small-cp-3) L_KEEP_IPS=(10.32.1.12 10.32.1.13)
  L_ADDRS=("$(e2e_host_address 4)" "$(e2e_host_address 5)" "$(e2e_host_address 6)")
  export M_NEW=$L_DEAD
}

# The judgements of what the page's commands print: each prints why the page stops there, and nothing when it goes on.

# e2e_lost3_no_quorum <status a> <members a> <status b> <members b> <control plane...>: each of the two answers etcd status itself with no error,
# both name the same leader, it is one of the two, and both list exactly the control planes, all voting, under the same IDs.
e2e_lost3_no_quorum() {
  local status_a=$1 members_a=$2 status_b=$3 members_b=$4 a b want
  shift 4
  want=$(printf '%s false\n' "$@" | sort)
  a=$(e2e_lost3_status_row "$status_a") || echo "the first gave no clean etcd status"
  b=$(e2e_lost3_status_row "$status_b") || echo "the second gave no clean etcd status"
  if [[ -n $a && -n $b ]]; then
    [[ ${a%% *} != "${b%% *}" ]] || echo "both answers are from one member"
    [[ ${a##* } == "${b##* }" ]] || echo "they name different leaders: ${a##* } and ${b##* }"
    [[ ${a##* } == "${a%% *}" || ${a##* } == "${b%% *}" ]] || echo "the leader ${a##* } is neither of the two"
  fi
  [[ $(e2e_lost3_member_list "$members_a") == "$want" ]] || echo "the first does not list exactly $*, all voting"
  [[ $(e2e_lost3_member_list "$members_b") == "$want" ]] || echo "the second does not list exactly $*, all voting"
  [[ $(e2e_lost3_member_ids "$members_a") == "$(e2e_lost3_member_ids "$members_b")" ]] || echo "the two list different member IDs"
}

# "<hostname> <member id>" for each member of an etcd members table.
e2e_lost3_member_ids() {
  awk '$1 ~ /^[0-9.]+$/ { print $3, $2 }' <<<"$1" | sort
}

# "<member id> <leader id>" of the one row of an etcd status; fails on no row, more than one, no leader or an error.
e2e_lost3_status_row() {
  awk -F'  +' '$1 ~ /^[0-9.]+$/ { rows++; row = $2 " " $5; if ($5 !~ /^[0-9a-f]+$/ || $5 ~ /^0+$/ || $12 != "") bad = 1 }
    END { if (rows != 1 || bad) exit 1; print row }' <<<"$1"
}

# "<hostname> <learner>" for each member of an etcd members table.
e2e_lost3_member_list() {
  awk '$1 ~ /^[0-9.]+$/ { print $3, $NF }' <<<"$1" | sort
}

# e2e_lost3_not_whole <listing> <control plane>: the listing is one of the host's VMs and two of volumes, and none of them names the control plane.
e2e_lost3_not_whole() {
  awk -v dead="$2" '
    $1 == "Id" && $2 == "Name" { vms++ }
    $1 == "Name" && $2 == "Path" { pools++ }
    (($1 ~ /^[0-9]+$/ || $1 == "-") && $2 == dead) || index($1, dead "-") == 1 { print "left: " $0 }
    END { if (vms != 1 || pools != 2) print "not one list of VMs and two of volumes" }' <<<"$1"
}

# e2e_lost3_plan_refused <plan without colours> <host> <control plane>: what keeps step 2 from answering yes. The plan's changes must be the six
# of the page, no more and no fewer, with no DNS change.
e2e_lost3_plan_refused() {
  local plan=$1 vm="module.host[\"$2\"].module.vm[\"$3\"]" want got
  want=$(printf '%s\n' \
    "module.cluster.module.talos_cluster.terraform_data.vms will be updated in-place" \
    "$vm.libvirt_domain.this will be created" \
    "$vm.libvirt_volume.config_iso will be created" \
    "$vm.libvirt_volume.system_controlplane[0] will be created" \
    "$vm.terraform_data.config_iso will be replaced due to changes in replace_triggered_by" \
    "$vm.terraform_data.system_disk will be updated in-place" | LC_ALL=C sort)
  # OpenTofu's note of the loss is no change; a note about anything else is.
  got=$(sed -n 's/^  # \([a-z].*\)$/\1/p' "$plan" \
    | awk -v lost="$vm.libvirt_" '!(index($0, lost) == 1 && / has been deleted$/)' | LC_ALL=C sort)
  LC_ALL=C comm -13 <(echo "$want") <(echo "$got") | sed '/^$/d; s/^/unexpected: /'
  LC_ALL=C comm -23 <(echo "$want") <(echo "$got") | sed 's/^/missing: /'
  grep -q '^Plan: 4 to add, 2 to change, 1 to destroy\.' "$plan" || echo "the plan does not end 4 to add, 2 to change, 1 to destroy"
  grep -E '^(dns: )?would ' "$plan" || true
}

# e2e_lost3_not_replaced <members> <old member id> <control plane> <every control plane...>: exactly the control planes, all voting, the one that was
# lost under another ID than before, and the old ID under no name.
e2e_lost3_not_replaced() {
  local members=$1 old=$2 dead=$3 id
  shift 3
  [[ $(e2e_lost3_member_list "$members") == "$(printf '%s false\n' "$@" | sort)" ]] || echo "etcd does not list exactly $*, all voting"
  id=$(e2e_lost3_member_id "$members" "$dead")
  [[ -n $old && -n $id && $id != "$old" ]] || echo "$dead's member ID is ${id:-not listed}, and it was ${old:-not read}"
  ! e2e_lost3_member_ids "$members" | awk -v old="$old" -v dead="$dead" '$1 != dead && $2 == old { found = 1 } END { exit !found }' \
    || echo "another member has the old ID $old"
}

e2e_lost3_member_id() {
  awk -v name="$2" '$1 ~ /^[0-9.]+$/ && $3 == name { print $2 }' <<<"$1"
}

# Whether the control plane at the address answers an etcd status.
e2e_lost3_answers() {
  e2e_adopter timeout 20 talosctl -n "$1" etcd status 2>/dev/null | awk 'NR > 1 { rows++ } END { exit rows != 1 }'
}

# The two control planes that are left answer, and the lost one does not.
e2e_lost3_only_survivors_answer() {
  e2e_lost3_answers "${L_KEEP_IPS[0]}" && e2e_lost3_answers "${L_KEEP_IPS[1]}" && ! e2e_lost3_answers "$L_DEAD_IP"
}

# Step 1.2 of the page on the two addresses: prints why it stops. A command that fails or takes 30 seconds is no answer.
e2e_lost3_ask_quorum() {
  local -a ips=("$1" "$2") statuses members
  local i
  for i in 0 1; do
    statuses[i]=$(e2e_runbook "timeout 30 talosctl -n ${ips[i]} etcd status") || statuses[i]=''
    members[i]=$(e2e_runbook "timeout 30 talosctl -n ${ips[i]} etcd members") || members[i]=''
    printf '%s\n' "${statuses[i]}" "${members[i]}" >&2
  done
  e2e_lost3_no_quorum "${statuses[0]}" "${members[0]}" "${statuses[1]}" "${members[1]}" "$L_DEAD" "${L_KEEP[@]}"
}

# The name of etcd's leader, as the first control plane that is left sees it.
e2e_lost3_leader() {
  local id
  id=$(e2e_adopter talosctl -n "${L_KEEP_IPS[0]}" etcd status | awk 'NR > 1 { for (i = NF; i > 3; i--) if ($i == "true" || $i == "false") { print $(i - 4); break } }')
  e2e_adopter talosctl -n "${L_KEEP_IPS[0]}" etcd members | awk -v id="$id" 'NR > 1 && $2 == id { print $3 }'
}

# With every control plane running, the page's quorum check goes on for two of them, one the leader. --break quorum pauses the other of the two;
# the third stays up, so etcd keeps its quorum and the check stops on the silence alone.
e2e_lost3_before() {
  local -a names=("$L_DEAD" "${L_KEEP[@]}") ips=("$L_DEAD_IP" "${L_KEEP_IPS[@]}") hosts=(small-host small-host-2 small-host-3)
  local leader i l='' f stops
  e2e_layers_ready || e2e_fail before "every Flux layer must be Ready before the loss"
  e2e_nodes_ready || e2e_fail before "every node must be Ready before the loss"
  kubectl --request-timeout=30s -n default create configmap lost3-before
  kubectl --request-timeout=30s -n default get configmap lost3-before -o jsonpath='{.metadata.uid}' >"$E2E_WORK/lost3-uid"
  leader=$(e2e_lost3_leader)
  e2e_say "finding: before the loss, etcd's leader is $leader"
  for i in 0 1 2; do
    [[ ${names[i]} != "$leader" ]] || l=$i
  done
  [[ -n $l ]] || e2e_fail quorum "etcd names no leader among ${names[*]}"
  f=$(((l + 1) % 3))
  if e2e_broken lost3:quorum; then
    e2e_select_host "${hosts[f]}"
    e2e_host_ssh virsh suspend "${names[f]}"
  fi
  stops=$(e2e_lost3_ask_quorum "${ips[l]}" "${ips[f]}")
  [[ -z $stops ]] || e2e_fail quorum "the page stops at ${names[l]} and ${names[f]}: $(tr '\n' ';' <<<"$stops")"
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

# Step 1 of the page, after the loss.
e2e_lost3_loss() {
  local out stops
  if ! e2e_broken lost3:loss; then
    e2e_lost3_destroy
  fi
  e2e_wait 300 e2e_lost3_only_survivors_answer || e2e_fail loss "after the loss ${L_KEEP[*]} must answer an etcd status, and $L_DEAD must not"
  e2e_runbook 'export TALOSCONFIG=/dev/null
config="$(autark8s cluster talosconfig small)" &&
  export TALOSCONFIG="$config"
talosctl -n '"${L_KEEP_IPS[0]}"' etcd members' || e2e_fail loss "with $L_DEAD lost, step 1 gives no Talos credentials"
  stops=$(e2e_lost3_ask_quorum "${L_KEEP_IPS[0]}" "${L_KEEP_IPS[1]}")
  [[ -z $stops ]] || e2e_fail loss "the page stops: $(tr '\n' ';' <<<"$stops")"
  out=$(e2e_runbook "timeout 30 talosctl -n ${L_KEEP_IPS[0]} etcd members")
  e2e_lost3_member_id "$out" "$L_DEAD" >"$E2E_WORK/lost3-old-id"
  [[ -s $E2E_WORK/lost3-old-id ]] || e2e_fail loss "etcd lists no member named $L_DEAD"
  out=$(e2e_runbook "ssh root@${L_ADDRS[0]} 'virsh list --all && virsh vol-list images && virsh vol-list vms'") || e2e_fail loss "the host does not list its VMs and volumes"
  echo "$out"
  stops=$(e2e_lost3_not_whole "$out" "$L_DEAD")
  [[ -z $stops ]] || e2e_fail loss "the page stops: $(tr '\n' ';' <<<"$stops")"
  ! e2e_runbook "talosctl -n $L_DEAD_IP etcd status" || e2e_fail loss "$L_DEAD answers an etcd status after the loss"
  e2e_runbook "git log -1 --oneline
git status --short"
  e2e_move_api loss "${L_ADDRS[@]}"
  e2e_wait 300 eval '[[ $(kubectl --request-timeout=30s get node "$L_DEAD" -o jsonpath="{.status.conditions[?(@.type==\"Ready\")].status}") =~ ^(False|Unknown)$ ]]' \
    || e2e_fail loss "$L_DEAD is still Ready after the loss"
}

# What is left of the 5 minutes step 3 of the page gives from the apply's end.
e2e_lost3_left() {
  echo $(($(<"$E2E_WORK/lost3-deadline") - SECONDS))
}

# Step 2 of the page. The stage has no terminal: it judges the plan of the dry run, then applies once. A failed apply fails the run, with its log.
e2e_lost3_replace() {
  if e2e_broken lost3:plan; then
    e2e_adopter autark8s cluster tofu "$M_CLUSTER" -- taint "module.host[\"small-host-2\"].module.vm[\"${L_KEEP[0]}\"].libvirt_domain.this"
  fi
  local dry=$E2E_WORK/sync-replace.log stops
  e2e_runbook "autark8s cluster sync $M_CLUSTER" >"$dry"
  cat "$dry"
  e2e_plain "$dry"
  stops=$(e2e_lost3_plan_refused "$dry.plain" "$L_DEAD_HOST" "$L_DEAD")
  [[ -z $stops ]] || e2e_fail replace "step 2 answers no to this plan: $(tr -s ' \n' ' ' <<<"$stops")"
  e2e_runbook "autark8s cluster sync $M_CLUSTER --apply" || e2e_fail replace "the apply failed, and the page stops here"
  echo $((SECONDS + 300)) >"$E2E_WORK/lost3-deadline"
}

# Items 1 and 2 of the page's step 3, all within the 5 minutes.
e2e_lost3_joined() {
  local members stops
  e2e_wait "$(e2e_lost3_left)" eval '[[ -z $(e2e_lost3_not_replaced "$(e2e_adopter talosctl -n "${L_KEEP_IPS[0]}" etcd members)" "$(<"$E2E_WORK/lost3-old-id")" "$L_DEAD" "$L_DEAD" "${L_KEEP[@]}") ]]' || true
  members=$(e2e_runbook "talosctl -n ${L_KEEP_IPS[0]} etcd members")
  echo "$members"
  stops=$(e2e_lost3_not_replaced "$members" "$(<"$E2E_WORK/lost3-old-id")" "$L_DEAD" "$L_DEAD" "${L_KEEP[@]}")
  [[ -z $stops ]] || e2e_fail joined "5 minutes after the apply: $(tr '\n' ';' <<<"$stops")"
  e2e_runbook 'export KUBECONFIG=/dev/null
eval "$(autark8s cluster kubeconfig small)"
kubectl version' || e2e_fail joined "the replacement's kubeconfig does not reach the cluster"
  e2e_wait "$(e2e_lost3_left)" e2e_nodes_ready || e2e_fail joined "not every node is Ready 5 minutes after the apply"
  e2e_wait "$(e2e_lost3_left)" e2e_layers_ready || e2e_fail joined "not every Flux layer is Ready 5 minutes after the apply"
  e2e_wait "$(e2e_lost3_left)" e2e_move_new_pods_ready || e2e_fail joined "$L_DEAD's API server, controller manager and scheduler are not Ready"
  e2e_runbook "talosctl -n $L_DEAD_IP,${L_KEEP_IPS[0]},${L_KEEP_IPS[1]} etcd status
kubectl get nodes
kubectl -n flux-system get kustomizations"
  (($(e2e_lost3_left) >= 0)) || e2e_fail joined "the checks ended $((-$(e2e_lost3_left))) s after the 5 minutes"
  [[ $(kubectl --request-timeout=30s -n default get configmap lost3-before -o jsonpath='{.metadata.uid}') == "$(<"$E2E_WORK/lost3-uid")" ]] \
    || e2e_fail joined "the ConfigMap made before the loss is not there"
  # The page runs no host configure: the proxies are as they were.
  e2e_move3_proxies_are joined small-host:"$L_DEAD" small-host-2:"${L_KEEP[0]}" small-host-3:"${L_KEEP[1]}"
  e2e_move_api joined "${L_ADDRS[@]}"
}

e2e_judge_lost3_etcd() {
  [[ $(e2e_move_members "${L_KEEP_IPS[0]}") == "$(printf '%s false\n' "$L_DEAD" "${L_KEEP[@]}" | sort)" ]] || e2e_fail etcd "etcd must have three voting members, $L_DEAD and ${L_KEEP[*]}"
  local ip
  for ip in "$L_DEAD_IP" "${L_KEEP_IPS[@]}"; do
    e2e_lost3_answers "$ip" || e2e_fail etcd "$ip does not answer an etcd status"
  done
}

e2e_judge_lost3_nodes() {
  if e2e_broken lost3:nodes; then
    e2e_select_host small-host-2
    e2e_host_ssh virsh suspend small-worker-1
    kubectl --request-timeout=210s wait --for=condition=Ready=Unknown node/small-worker-1 --timeout=120s
  fi
  kubectl --request-timeout=30s get nodes
  kubectl --request-timeout=30s get nodes -o json | jq -e --argjson names "$(printf '%s\n' "$L_DEAD" "${L_KEEP[@]}" small-worker-1 | jq -R . | jq -s .)" '
    ([.items[].metadata.name] | sort) == ($names | sort) and
    all(.items[]; any(.status.conditions[]; .type == "Ready" and .status == "True"))' >/dev/null \
    || e2e_fail nodes "the nodes must be $L_DEAD, ${L_KEEP[*]} and small-worker-1, all Ready"
}

# The worker's Cilium agent has a backend for the API's Service address at each control plane that is there, and at no other.
e2e_judge_lost3_cilium() {
  local agent services backends want L_BREAK_BACKEND=''
  agent=$(kubectl --request-timeout=30s -n kube-system get pod -l k8s-app=cilium --field-selector spec.nodeName=small-worker-1 -o name)
  [[ -n $agent ]] || e2e_fail cilium "no Cilium agent runs on small-worker-1"
  if e2e_broken lost3:cilium; then
    L_BREAK_BACKEND=10.32.1.99
  fi
  services=$(kubectl --request-timeout=30s -n kube-system exec "$agent" -c cilium-agent -- cilium-dbg service list) \
    || e2e_fail cilium "the worker's Cilium agent does not answer"
  backends=$(awk '/^[0-9]+ / { found = ($2 == "10.96.0.1:443/TCP") } found && /=>/ && /\(active\)/ { for (i = 1; i <= NF; i++) if ($i ~ /:6443\/TCP$/) { sub(/:6443\/TCP$/, "", $i); print $i } }' <<<"$services" | sort | paste -sd,)
  want=$(printf '%s\n' "$L_DEAD_IP" "${L_KEEP_IPS[@]}" ${L_BREAK_BACKEND:+"$L_BREAK_BACKEND"} | sort | paste -sd,)
  e2e_say "finding: the worker's Cilium has backends $backends for 10.96.0.1:443"
  [[ -n $want && $backends == "$want" ]] || e2e_fail cilium "the worker's Cilium has backends [$backends] for 10.96.0.1:443, and the control planes are [$want]"
}

e2e_lost3_final() {
  e2e_judge_lost3_etcd
  e2e_judge_lost3_nodes
  e2e_judge_move_flux
  e2e_judge_move_settled
  e2e_judge_move3_pods
  e2e_judge_lost3_cilium
}

e2e_lost3_stage() {
  e2e_lost3_names
  export TALOSCONFIG
  TALOSCONFIG=$(e2e_adopter autark8s cluster talosconfig "$M_CLUSTER")
  e2e_step lost-before "$E2E_WORK/lost-before.log" e2e_lost3_before
  e2e_step lost-loss "$E2E_WORK/lost-loss.log" e2e_lost3_loss
  e2e_step lost-replace "$E2E_WORK/lost-replace.log" e2e_lost3_replace
  e2e_step lost-joined "$E2E_WORK/lost-joined.log" e2e_lost3_joined
  e2e_step lost-final "$E2E_WORK/lost-final.log" e2e_lost3_final
  rg 'finding:' "$E2E_WORK"/lost-*.log >&2 || true
  e2e_say "lost3: every step passed"
}
