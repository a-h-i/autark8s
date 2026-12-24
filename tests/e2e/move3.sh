#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run after the cluster stage passes on the copy tests/e2e/three.sh made. It moves the control plane small-cp-1 of
# small-host to small-cp-4 on small-host-4, the cluster's fourth host, with the commands of docs/runbooks/move-a-control-plane.md, in the
# run's copy: the new control plane joins first and the old one leaves after it, so etcd has three voting members at every sample of
# e2e_move3_poll. The steps the move stage's commands share are move.sh's. Each runbook command runs as the adopter (e2e_runbook).

e2e_move3_names() {
  e2e_move_names
  M_NEW=small-cp-4 M_NEW_HOST=small-host-4 M_NEW_IP=10.32.1.14
  export M_NEW_OCTET=14 M_NEW_MEM_MIB=6144
  M_KEEP=(small-cp-2 small-cp-3) M_KEEP_IPS=(10.32.1.12 10.32.1.13)
  M_ADDRS=("$(e2e_host_address 4)" "$(e2e_host_address 5)" "$(e2e_host_address 6)") M_NEW_ADDR=$(e2e_host_address 7)
  M_AFTER_ADDRS="${M_ADDRS[1]} ${M_ADDRS[2]} $M_NEW_ADDR"
  M_QUORUM=$E2E_WORK/quorum.log
}

# How many voting members answer an etcd status, each asked on its own so that a node that does not answer costs ten seconds, not the call.
e2e_move3_sample() {
  local ip dir
  dir=$(mktemp -d)
  for ip in "$M_OLD_IP" "${M_KEEP_IPS[@]}" "$M_NEW_IP"; do
    e2e_adopter timeout 10 talosctl -n "$ip" etcd status >"$dir/$ip" 2>/dev/null &
  done
  wait
  cat "$dir"/* | awk 'NR > 0 && $1 ~ /^[0-9.]+$/ { for (i = NF; i > 3; i--) if ($i == "true" || $i == "false") { if ($i == "false") voting++; break } } END { print voting + 0 }'
  rm -rf "$dir"
}

# Samples until the run is gone: a sample below three is taken again once, since a talosctl call can fail on its own.
e2e_move3_poll() {
  local run=$1 voting
  while kill -0 "$run" 2>/dev/null; do
    voting=$(e2e_move3_sample || true)
    if ((${voting:-0} < 3)); then
      sleep 2
      voting=$(e2e_move3_sample || true)
    fi
    echo "$SECONDS ${voting:-0}" >>"$M_QUORUM"
    sleep 4
  done
}

e2e_move3_members_are() {
  local want="" name
  for name in "$@"; do
    want+="$name false"$'\n'
  done
  [[ $(e2e_move_members "${M_KEEP_IPS[0]}") == "${want%$'\n'}" ]]
}

e2e_move3_raft_close() {
  e2e_move_raft_indexes "$1" | awk 'NR == 1 { low = high = $1 } { if ($1 < low) low = $1; if ($1 > high) high = $1 } END { exit !(NR == 4 && high - low <= 10) }'
}

e2e_move3_before() {
  e2e_runbook 'eval "$(autark8s cluster kubeconfig small)"
export TALOSCONFIG="$(autark8s cluster talosconfig small)"
talosctl -n '"$M_OLD_IP"' etcd members
kubectl -n flux-system get kustomizations
kubectl get pods -A -o wide --field-selector spec.nodeName='"$M_OLD"
  e2e_move3_members_are "$M_OLD" "${M_KEEP[@]}" || e2e_fail before "the cluster must start with three voting etcd members, $M_OLD and ${M_KEEP[*]}"
  e2e_layers_ready || e2e_fail before "every Flux layer must be Ready before the move"
  e2e_nodes_ready || e2e_fail before "every node must be Ready before the move"
  e2e_move_api before "${M_ADDRS[@]}"
}

e2e_move3_proxy() {
  local host
  e2e_runbook "autark8s host configure $M_NEW_HOST"
  e2e_runbook "autark8s host configure $M_NEW_HOST --apply"
  for host in small-host small-host-2 small-host-3; do
    e2e_runbook "autark8s host configure $host --apply"
  done
}

# The new host is no host of the cluster until this commit: its file is the only thing the project holds of it.
e2e_move3_edit_topology_add() {
  M_NEW_HOST=$M_NEW_HOST yq -i '.hosts += [strenv(M_NEW_HOST)]' "$E2E_PROJECT/$M_TOPOLOGY"
  e2e_move_edit_topology_add
}

e2e_move3_join() {
  if e2e_broken "$E2E_STAGE:replace"; then
    e2e_adopter autark8s cluster tofu "$M_CLUSTER" -- taint module.cluster.module.talos_cluster.talos_cluster.this
  fi
  e2e_move3_edit_topology_add
  e2e_move_commit_topology 'Add the fourth control plane and its host'
  e2e_move3_proxy
  local dry=$E2E_WORK/sync-join.log
  e2e_runbook "autark8s cluster sync $M_CLUSTER" >"$dry"
  cat "$dry"
  e2e_plain "$dry"
  rg -q "would change $M_API A .*$M_NEW_ADDR" "$dry.plain" || e2e_fail join "the DNS plan does not add $M_NEW_HOST's address to the API name"
  rg -q "module\.cluster\.module\.talos_cluster\.talos_machine\.this\[\"$M_NEW\"\] will be created" "$dry.plain" || e2e_fail join "the plan does not create $M_NEW's Talos machine"
  rg -q "module\.host\[\"$M_NEW_HOST\"\]\.module\.vm\[\"$M_NEW\"\]\.libvirt_domain\.this will be created" "$dry.plain" || e2e_fail join "the plan does not create $M_NEW's domain"
  rg -q "module\.host\[\"$M_NEW_HOST\"\][^ ]*\.libvirt_network\.out will be created" "$dry.plain" || e2e_fail join "the plan does not make the cluster's network on $M_NEW_HOST, which runs no node of it yet"
  rg -q "module\.host\[\"$M_NEW_HOST\"\][^ ]*\.libvirt_volume\.talos_iso will be created" "$dry.plain" || e2e_fail join "the plan does not put the Talos ISO on $M_NEW_HOST"
  e2e_move_no_replace "$dry" join
  e2e_move3_apply_join
}

# The apply configures the new node while its VM boots, and fails with "connection refused" when that takes longer than the provider waits: the runbook says to wait and apply again.
e2e_move3_apply_join() {
  local apply=$E2E_WORK/apply-join.log
  if e2e_runbook "autark8s cluster sync $M_CLUSTER --apply" >"$apply" 2>&1; then
    cat "$apply"
    return
  fi
  cat "$apply"
  sed 's/\x1b\[[0-9;]*m//g; s/[│╷╵]//g' "$apply" | tr '\n' ' ' | rg -q "$M_NEW_IP:50000: connect: connection refused" \
    || e2e_fail join "the apply failed, and not because $M_NEW was still booting"
  e2e_say "finding: the first apply failed with connection refused while $M_NEW was booting; applying again after a minute"
  sleep 60
  e2e_runbook "autark8s cluster sync $M_CLUSTER --apply"
}

# The new host runs the new control plane, as the host's first node of the cluster.
e2e_judge_move3_newhost() {
  e2e_select_host "$M_NEW_HOST"
  if e2e_broken "$E2E_STAGE:newhost"; then
    e2e_host_ssh virsh destroy "$M_NEW"
  fi
  [[ $(e2e_host_ssh "virsh domstate $M_NEW") == running ]] || e2e_fail newhost "$M_NEW is not running on $M_NEW_HOST"
}

e2e_move3_joined() {
  local ip hosts addr
  e2e_judge_move3_newhost
  e2e_wait 600 eval 'e2e_move3_members_are "$M_OLD" "${M_KEEP[@]}" "$M_NEW" && kubectl --request-timeout=30s get node "$M_NEW"' \
    || e2e_fail joined "$M_NEW is not a voting etcd member and a node within 10 minutes"
  e2e_runbook "talosctl -n $M_OLD_IP etcd members
talosctl -n $M_OLD_IP,${M_KEEP_IPS[0]},${M_KEEP_IPS[1]},$M_NEW_IP etcd status
kubectl wait node/$M_NEW --for=condition=Ready --timeout=5m
talosctl -n $M_OLD_IP,$M_WORKER_IP,${M_KEEP_IPS[0]},${M_KEEP_IPS[1]},$M_NEW_IP get statichosts
curl -sk --resolve $M_API:6443:$M_NEW_ADDR https://$M_API:6443/version -w '%{http_code}\n'"
  e2e_move3_members_are "$M_OLD" "${M_KEEP[@]}" "$M_NEW" || e2e_fail joined "etcd must have four voting members, $M_OLD, ${M_KEEP[*]} and $M_NEW, and no learner"
  e2e_wait 60 e2e_move3_raft_close "$M_OLD_IP,${M_KEEP_IPS[0]},${M_KEEP_IPS[1]},$M_NEW_IP" || e2e_fail joined "the four members do not answer at the same raft index, give or take a few"
  e2e_wait 300 e2e_move_new_pods_ready || e2e_fail joined "$M_NEW's API server, controller manager and scheduler are not Ready"
  for ip in $M_OLD_IP $M_WORKER_IP "${M_KEEP_IPS[@]}" $M_NEW_IP; do
    hosts=$(e2e_adopter talosctl -n "$ip" get statichosts "$M_API" | awk 'NR > 1 { $1 = ""; print }')
    for addr in $M_OLD_IP "${M_KEEP_IPS[@]}" $M_NEW_IP; do
      rg -q "$addr" <<<"$hosts" || e2e_fail joined "$ip does not list $addr for $M_API"
    done
  done
  e2e_move3_proxies_are joined small-host:"$M_OLD" small-host-2:"${M_KEEP[0]}" small-host-3:"${M_KEEP[1]}" "$M_NEW_HOST:$M_NEW"
  e2e_move_api joined "${M_ADDRS[@]}" "$M_NEW_ADDR"
}

# e2e_move3_proxies_are <step> <host:control plane>...: each host's proxy has its own control plane as its server and every other listed host as a backup.
e2e_move3_proxies_are() {
  local step=$1 pair host cp other want
  shift
  for pair in "$@"; do
    host=${pair%%:*} cp=${pair#*:}
    want=$cp
    for other in "$@"; do
      [[ ${other%%:*} == "$host" ]] || want+=$'\n'"${other%%:*} backup"
    done
    e2e_select_host "$host"
    [[ $(e2e_move_proxy_servers) == "$(LC_ALL=C sort -u <<<"$want")" ]] \
      || e2e_fail "$step" "the proxy on $host must have $cp as its server and the other hosts as backups: $(e2e_move_proxy_servers | tr '\n' ',')"
  done
}

e2e_move3_snapshot() {
  e2e_runbook "folder=\"\$(autark8s cluster runtime-folder $M_CLUSTER)\" &&
  talosctl -n ${M_KEEP_IPS[0]} etcd snapshot \"\$folder/$M_SNAPSHOT\""
  e2e_adopter bash -c "folder=\"\$(autark8s cluster runtime-folder $M_CLUSTER)\" && test -s \"\$folder/$M_SNAPSHOT\"" || e2e_fail snapshot "the snapshot is empty or missing"
}

e2e_move3_reset() {
  e2e_runbook "talosctl -n $M_OLD_IP reset --wait=false"
  e2e_wait 600 eval 'e2e_move3_members_are "${M_KEEP[@]}" "$M_NEW"' || e2e_fail reset "etcd must have three voting members, ${M_KEEP[*]} and $M_NEW, after the reset"
  e2e_wait 300 eval '[[ $(e2e_move_domain_state) == "shut off" ]]' || e2e_fail reset "$M_OLD's VM is not shut off after its reset"
  e2e_runbook "talosctl -n ${M_KEEP_IPS[0]} etcd members
ssh root@${M_ADDRS[0]} virsh domstate $M_OLD
kubectl delete node $M_OLD"
  e2e_move_api reset "${M_ADDRS[@]}" "$M_NEW_ADDR"
}

e2e_move3_proxies_after() {
  local host
  e2e_wait 420 eval '[[ $(getent ahostsv4 "$M_API" | awk "{ print \$1 }" | sort -u | paste -sd,) == "$(printf "%s\n" $M_AFTER_ADDRS | sort | paste -sd,)" ]]' \
    || e2e_fail proxies "the API name still resolves to another set of addresses than the three hosts that keep a control plane after its TTL"
  e2e_runbook "autark8s host configure $M_OLD_HOST --apply"
  for host in small-host-2 small-host-3 "$M_NEW_HOST"; do
    e2e_runbook "autark8s host configure $host --apply"
  done
  e2e_select_host "$M_OLD_HOST"
  [[ $(e2e_host_ssh 'systemctl is-active haproxy; test -e /etc/haproxy/haproxy.cfg && echo config' || true) == inactive ]] \
    || e2e_fail proxies "$M_OLD_HOST still runs HAProxy or keeps its config"
  e2e_move3_proxies_are proxies small-host-2:"${M_KEEP[0]}" small-host-3:"${M_KEEP[1]}" "$M_NEW_HOST:$M_NEW"
  if e2e_broken "$E2E_STAGE:api"; then
    e2e_select_host "$M_NEW_HOST"
    e2e_host_ssh systemctl stop haproxy
  fi
  e2e_move_api api "${M_ADDRS[1]}" "${M_ADDRS[2]}" "$M_NEW_ADDR"
}

# etcd had three voting members that answered at every sample since before the join. --break quorum stops a member for 45 seconds.
e2e_judge_move3_quorum() {
  if e2e_broken "$E2E_STAGE:quorum"; then
    e2e_select_host small-host-3
    e2e_host_ssh virsh suspend "${M_KEEP[1]}"
    sleep 45
    e2e_host_ssh virsh resume "${M_KEEP[1]}"
    sleep 40
  fi
  awk -v now="$SECONDS" '{ if (NR == 1 || $2 < low) low = $2; if (NR > 1 && $1 - last > gap) gap = $1 - last; last = $1 }
    END { print NR " samples, fewest voting members " low ", longest gap " gap " s"; exit !(NR >= 20 && low >= 3 && gap <= 60 && now - last <= 60) }' "$M_QUORUM" \
    || e2e_fail quorum "etcd had fewer than three voting members answering at a sample, or the sampler stopped ($(awk '$2 < 3 { n++ } END { print n + 0 }' "$M_QUORUM") of $(wc -l <"$M_QUORUM") samples below three)"
}

e2e_judge_move3_etcd() {
  if e2e_broken "$E2E_STAGE:etcd"; then
    e2e_select_host small-host-3
    e2e_host_ssh virsh suspend "${M_KEEP[1]}"
  fi
  e2e_move3_members_are "${M_KEEP[@]}" "$M_NEW" || e2e_fail etcd "etcd must have three voting members, ${M_KEEP[*]} and $M_NEW"
  [[ $(e2e_adopter timeout 60 talosctl -n "${M_KEEP_IPS[0]},${M_KEEP_IPS[1]},$M_NEW_IP" etcd status 2>/dev/null | awk 'NR > 1' | wc -l) == 3 ]] \
    || e2e_fail etcd "the three members do not all answer"
}

e2e_judge_move3_nodes() {
  if e2e_broken "$E2E_STAGE:nodes"; then
    e2e_select_host small-host-2
    e2e_host_ssh virsh suspend small-worker-1
    kubectl --request-timeout=210s wait --for=condition=Ready=Unknown node/small-worker-1 --timeout=120s
  fi
  kubectl --request-timeout=30s get nodes
  kubectl --request-timeout=30s get nodes -o json | jq -e --arg new "$M_NEW" '
    ([.items[].metadata.name] | sort) == ["small-cp-2", "small-cp-3", $new, "small-worker-1"] and
    all(.items[]; any(.status.conditions[]; .type == "Ready" and .status == "True"))' >/dev/null \
    || e2e_fail nodes "the nodes must be small-cp-2, small-cp-3, $M_NEW and small-worker-1, all Ready"
}

# The pods that are not ready and are not a finished Job's, one per line; "kubectl-failed" when the API gives no answer.
e2e_pods_not_ready() {
  local pods
  pods=$(kubectl --request-timeout=30s get pods -A -o json) || {
    echo kubectl-failed
    return
  }
  jq -r '.items[] | select(.status.phase != "Succeeded") | select((any(.status.conditions[]?; .type == "Ready" and .status == "True")) | not)
    | .metadata.namespace + "/" + .metadata.name' <<<"$pods" || echo jq-failed
}

# One line per container: its pod's UID, its name and its restart count.
e2e_pods_restarts() {
  kubectl --request-timeout=30s get pods -A -o json | jq -r '.items[] | .metadata.uid as $uid | .status.containerStatuses[]? | "\($uid) \(.name) \(.restartCount)"' | sort
}

# The containers of the first list that restarted by the second.
e2e_pods_restarted() {
  join -j1 <(awk '{ print $1 "/" $2, $3 }' <<<"$1" | sort) <(awk '{ print $1 "/" $2, $3 }' <<<"$2" | sort) | awk '$3 > $2 { print $1 }'
}

# Every pod that is not a finished Job's is ready, and stays so for a minute with no container restarting.
e2e_judge_move3_pods() {
  local before after unready
  if e2e_broken "$E2E_STAGE:pods"; then
    kubectl --request-timeout=30s run e2e-bad --image=registry.invalid/none:1 --restart=Never
  fi
  e2e_wait 300 eval '[[ -z $(e2e_pods_not_ready) ]]' || e2e_fail pods "pods are not ready after the move: $(e2e_pods_not_ready | tr '\n' ' ')"
  before=$(e2e_pods_restarts)
  for _ in 1 2 3 4 5 6; do
    sleep 10
    unready=$(e2e_pods_not_ready)
    [[ -z $unready ]] || e2e_fail pods "a pod stopped being ready within a minute: $(tr '\n' ' ' <<<"$unready")"
  done
  after=$(e2e_pods_restarts)
  [[ -n $after ]] || e2e_fail pods "the pods' restarts could not be read"
  [[ -z $(e2e_pods_restarted "$before" "$after") ]] || e2e_fail pods "a container restarted within the minute: $(e2e_pods_restarted "$before" "$after" | tr '\n' ' ')"
}

e2e_judge_move3_dns() {
  local records
  records=$(e2e_adopter autark8s cluster tofu "$M_CLUSTER" -- output dns_records)
  [[ $(rg -o '"value" = "[^"]+"' <<<"$records" | sort | paste -sd,) == "$(for a in $M_AFTER_ADDRS; do echo "\"value\" = \"$a\""; done | sort | paste -sd,)" ]] \
    || e2e_fail dns "dns_records must hold only the addresses of $M_AFTER_ADDRS"
}

e2e_move3_final() {
  e2e_judge_move3_quorum
  e2e_judge_move_settled
  e2e_runbook "kubectl get nodes
kubectl -n flux-system get kustomizations
autark8s cluster tofu $M_CLUSTER -- output dns_records"
  e2e_judge_move3_etcd
  e2e_judge_move3_nodes
  e2e_judge_move_flux
  e2e_judge_move3_pods
  e2e_judge_move_gone
  e2e_judge_move3_dns
}

e2e_move3_stage() {
  e2e_move3_names
  export TALOSCONFIG
  TALOSCONFIG=$(e2e_adopter autark8s cluster talosconfig "$M_CLUSTER")
  e2e_move3_poll "$$" &
  E2E_POLLER=$!
  export E2E_POLLER
  e2e_step move-before "$E2E_WORK/move-before.log" e2e_move3_before
  e2e_step move-join "$E2E_WORK/move-join.log" e2e_move3_join
  rg '^e2e: finding' "$E2E_WORK/move-join.log" >&2 || true
  e2e_step move-joined "$E2E_WORK/move-joined.log" e2e_move3_joined
  e2e_step move-snapshot "$E2E_WORK/move-snapshot.log" e2e_move3_snapshot
  e2e_step move-reset "$E2E_WORK/move-reset.log" e2e_move3_reset
  e2e_step move-hazard "$E2E_WORK/move-hazard.log" e2e_move_hazard
  cat "$E2E_WORK/move-hazard.log" >&2
  e2e_step move-leave "$E2E_WORK/move-leave.log" e2e_move_leave
  e2e_step move-proxies "$E2E_WORK/move-proxies.log" e2e_move3_proxies_after
  e2e_step move-final "$E2E_WORK/move-final.log" e2e_move3_final
  rg 'samples, fewest voting members' "$E2E_WORK/move-final.log" >&2 || true
  e2e_say "move3: every step passed"
}
