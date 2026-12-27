#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run for the stages that lose a host for good. After the cluster stage the power of small-host is cut and it never
# starts again; the cluster then comes back on the other hosts by the commands of docs/runbooks/remove-a-host-that-is-gone-for-good.md
# and, where the only control plane was on it, of the recovery page it leads to, in the run's copy. Each command of a page runs as the adopter
# (e2e_runbook) and is printed first. What the lost and rebuild stages do and judge the same way is theirs.
#   deadhost              small-host has small-cp-1, one of three control planes, and the worker; small-host-4 is spare
#   deadhost-snapshot     small-host has the only control plane and small-worker-2; small-host-2 has small-worker-1; small-host-3 is spare; a snapshot
#   deadhost-no-snapshot  small-host has the only control plane; small-host-2 has small-worker-1; small-host-3 is spare; no snapshot

e2e_deadhost_names() {
  D_DEAD=small-host D_CP=small-cp-1 D_CP_IP=10.32.1.10
  case $E2E_STAGE in
    deadhost)
      D_CP_HOST=small-host-4 D_LIVE=(small-host-2 small-host-3 small-host-4)
      D_CPS=(small-cp-1 small-cp-2 small-cp-3) D_CP_IPS=(10.32.1.10 10.32.1.12 10.32.1.13) D_CP_HOSTS=(small-host-4 small-host-2 small-host-3)
      D_MOVES=(small-cp-1=small-host-4 small-worker-1=small-host-2) D_DROP='' D_NODES='["small-cp-1","small-cp-2","small-cp-3","small-worker-1"]'
      ;;
    *)
      D_CP_HOST=small-host-3 D_LIVE=(small-host-2 small-host-3)
      D_CPS=(small-cp-1) D_CP_IPS=(10.32.1.10) D_CP_HOSTS=(small-host-3)
      D_MOVES=(small-cp-1=small-host-3) D_DROP='' D_NODES='["small-cp-1","small-worker-1"]'
      ;;
  esac
  [[ $E2E_STAGE != deadhost-snapshot ]] || D_DROP=small-worker-2
}

# The run's copy, before the host stage. In deadhost it follows e2e_three_project.
e2e_deadhost_project() {
  local file=$E2E_PROJECT/topology/clusters/small.yaml
  case $E2E_STAGE in
    deadhost)
      yq -i '.node_pools.controlplane.nodes.small-cp-1.memory_mib = 5120 | .node_pools.worker.nodes.small-worker-1.host = "small-host"' "$file"
      ;;
    deadhost-snapshot)
      e2e_extra_hosts
      yq -i '.node_pools.worker.nodes.small-worker-2 = {"host": "small-host", "vcpu": 2, "cpu_pool": "shared", "cpu_shares": 1024,
        "memory_mib": 6144, "storage_pool": "vms", "system_disk_gib": 20, "ip_last_octet": 12}' "$file"
      export E2E_NODES='["small-cp-1","small-worker-1","small-worker-2"]'
      ;;
    *) e2e_extra_hosts ;;
  esac
  git -C "$E2E_PROJECT" add -A
}

# The judgements of what the page's commands print: each prints why the page stops there, and nothing when it goes on.

# e2e_deadhost_plan_refused <sync without colours> <vm=host>...: what keeps the page from answering yes. The plan makes the moved VMs on their hosts
# and what a host new to the cluster needs, changes Talos in place, and does nothing else.
e2e_deadhost_plan_refused() {
  local plan=$1 move vm host line known
  shift
  while IFS= read -r line; do
    known=false
    case $line in
      'module.cluster.module.talos_cluster.'*' will be updated in-place') known=true ;;
    esac
    for move in "$@"; do
      vm=${move%%=*} host=${move#*=}
      case $line in
        "module.host[\"$host\"].module.vm[\"$vm\"]."*' will be created') known=true ;;
        "module.host[\"$host\"].libvirt_network.out will be created" | "module.host[\"$host\"].libvirt_volume.talos_iso will be created") known=true ;;
      esac
    done
    [[ $known == true ]] || echo "unexpected: $line"
  done < <(sed -n 's/^  # \([a-z].*\)$/\1/p' "$plan")
  for move in "$@"; do
    grep -qF "module.host[\"${move#*=}\"].module.vm[\"${move%%=*}\"].libvirt_domain.this will be created" "$plan" || echo "missing: ${move%%=*}'s VM on ${move#*=}"
  done
  grep -qE '^Plan: [0-9]+ to add, [0-9]+ to change, 0 to destroy\.' "$plan" || echo "the plan does not end 0 to destroy"
}

# e2e_deadhost_configure_refused <dry run without colours>: what keeps the page from answering yes to host configure.
e2e_deadhost_configure_refused() {
  local plans
  plans=$(awk '/"actions": |"erases": |"refusals": /' "$1")
  [[ -n $plans ]] || echo "no storage plan was shown"
  grep -v '\[\],\{0,1\}$' <<<"$plans" | sed '/^$/d; s/^ */the storage plan has /' || true
}

# e2e_deadhost_still_named <host>: each place of the project or of the cluster's state that still names the host.
e2e_deadhost_still_named() {
  local state found status=0
  found=$(git -C "$E2E_PROJECT" grep --untracked -nP "(?<![\\w-])$1(?![\\w-])" -- topology ansible/inventory tofu kubernetes autark8s.yaml) || status=$?
  ((status <= 1)) || echo "the project cannot be searched"
  printf '%s' "${found:+$found$'\n'}"
  state=$(e2e_adopter autark8s cluster tofu small -- state list) || echo "the state cannot be listed"
  [[ -n $state ]] || echo "the state is empty"
  grep -F "module.host[\"$1\"]" <<<"$state" || true
}

e2e_deadhost_server() {
  e2e_dev 30 server ls --namespace "$E2E_NS" --json | jq -er --arg host "$1" '.servers[] | select(.name == $host) | .id'
}

# What the cluster holds just before the loss, by the variant.
e2e_deadhost_before() {
  e2e_layers_ready || e2e_fail before "every Flux layer must be Ready before the loss"
  e2e_nodes_ready || e2e_fail before "every node must be Ready before the loss"
  case $E2E_STAGE in
    deadhost)
      e2e_broken deadhost:object || kubectl --request-timeout=30s -n default create configmap e2e-deadhost --from-literal=a=b
      ;;
    deadhost-snapshot) e2e_lost_snapshot ;;
    *) e2e_rebuild_before ;;
  esac
}

# The disaster: the server's power is cut, with its drives in it. A sync then fails, which is why the reader is on the page.
e2e_deadhost_off() {
  local id unit log=$E2E_WORK/sync-dead.log
  e2e_select_host "$D_DEAD"
  if ! e2e_broken "$E2E_STAGE:off"; then
    id=$(e2e_deadhost_server "$D_DEAD")
    unit=$(e2e_dev 30 server show "$id" --json | jq -er .unit)
    systemctl --user kill -s KILL "$unit"
    e2e_wait 60 eval '! systemctl --user is-active --quiet "$unit"' || e2e_fail off "the server $D_DEAD still runs"
  fi
  ! e2e_adopter timeout 30 ssh "root@$E2E_HOST_ADDRESS" true 2>/dev/null || e2e_fail off "$D_DEAD still answers"
  ! e2e_adopter autark8s cluster sync small >"$log" 2>&1 || e2e_fail off "a sync works with $D_DEAD off and listed"
  e2e_plain "$log"
  grep -q 'Unable to Connect to Libvirt' "$log.plain" || e2e_fail off "the sync failed, and not because $D_DEAD is off (log $log)"
}

# Steps 1 and 2 of the page, the command's questions answered on a terminal in the page's words.
e2e_deadhost_remove() {
  local host move answers=() log=$E2E_WORK/host-remove.log status=0 left
  for host in "${D_LIVE[@]}"; do
    e2e_select_host "$host"
    e2e_runbook "ssh root@$E2E_HOST_ADDRESS true" || e2e_fail remove "$host does not answer"
  done
  for move in "${D_MOVES[@]}"; do
    if [[ $move == "${D_MOVES[-1]}" ]] && e2e_broken "$E2E_STAGE:remove"; then
      answers+=("where does small/${move%%=*} go:" --destroy)
    else
      answers+=("where does small/${move%%=*} go:" "${move#*=}")
    fi
  done
  [[ -z $D_DROP ]] || answers+=("where does small/$D_DROP go:" --destroy)
  answers+=("is $D_DEAD off for good, and may it leave the project?" y)
  echo "$ autark8s host remove $D_DEAD"
  e2e_adopter python3 -P "$E2E_ROOT/tests/scripts/answer.py" "${answers[@]}" -- autark8s host remove "$D_DEAD" >"$log" 2>&1 || status=$?
  cat "$log"
  ((status == 0)) || e2e_fail remove "host remove ended with $status"
  grep -q "^$D_DEAD is out of the project" "$log" || e2e_fail remove "host remove does not say that $D_DEAD is out of the project"
  left=$(e2e_deadhost_still_named "$D_DEAD")
  [[ -z $left ]] || e2e_fail remove "$D_DEAD is still named: $left"
  for move in "${D_MOVES[@]}"; do
    [[ $(VM=${move%%=*} yq '.node_pools[].nodes | select(has(strenv(VM))) | .[strenv(VM)].host' "$E2E_PROJECT/topology/clusters/small.yaml") == "${move#*=}" ]] \
      || e2e_fail remove "${move%%=*} is not on ${move#*=} in the topology"
  done
  [[ -z $D_DROP ]] || ! grep -q "$D_DROP" "$E2E_PROJECT/topology/clusters/small.yaml" || e2e_fail remove "$D_DROP is still in the topology"
  e2e_runbook "autark8s cluster sync small --files-only
autark8s check" || e2e_fail remove "the project's checks fail without $D_DEAD"
  git -C "$E2E_PROJECT" add -A
  git -C "$E2E_PROJECT" -c user.name=e2e -c user.email=e2e@example.invalid commit -qm "Remove a host that is gone"
}

# Step 3 of the page, on the hosts it names; the others have nothing to change.
e2e_deadhost_configure() {
  local host log stops
  for host in "${D_LIVE[@]}"; do
    log=$E2E_WORK/configure-$host.log
    e2e_runbook "autark8s host configure $host" >"$log" 2>&1 || e2e_fail configure "the dry run on $host failed (log $log)"
    cat "$log"
    e2e_plain "$log"
    stops=$(e2e_deadhost_configure_refused "$log.plain")
    [[ -z $stops ]] || e2e_fail configure "the page answers no on $host: $stops"
    e2e_say "finding: on $host, host configure would change: $(awk '/^TASK / { task = $0 } /^changed: / { print task }' "$log.plain" | sort -u | tr -d '*' | tr '\n' ';')"
    if [[ " ${D_CP_HOSTS[*]} " == *" $host "* ]]; then
      e2e_runbook "autark8s host configure $host --apply"
    fi
  done
}

# The sync that makes the moved VMs: step 4 of the page, or the recovery page's.
e2e_deadhost_sync() {
  local dry=$E2E_WORK/sync-deadhost.log stops
  if e2e_broken "$E2E_STAGE:plan"; then
    e2e_adopter autark8s cluster tofu small -- taint module.cluster.module.talos_cluster.talos_cluster.this
  fi
  e2e_runbook "autark8s cluster sync small" >"$dry" || e2e_fail plan "the sync without $D_DEAD fails (log $dry)"
  cat "$dry"
  e2e_plain "$dry"
  e2e_say "finding: the plan: $(grep -E '^Plan: |^  # [a-z]|would ' "$dry.plain" | tr -s ' ' | tr '\n' ';')"
  stops=$(e2e_deadhost_plan_refused "$dry.plain" "${D_MOVES[@]}")
  [[ -z $stops ]] || e2e_fail plan "the page answers no to this plan: $(tr '\n' ';' <<<"$stops")"
  e2e_runbook "autark8s cluster sync small --apply" || e2e_fail sync "the apply failed, and the page stops here"
  local start=$SECONDS
  e2e_wait 420 e2e_deadhost_resolves || e2e_fail dns "the API's name still points at another host than ${D_CP_HOSTS[*]} 7 minutes after the sync"
  e2e_say "finding: the API's name pointed at the live hosts alone $((SECONDS - start)) s after the sync"
}

# The addresses the API's name must have, and whether it has just these.
e2e_deadhost_addresses() {
  local host
  for host in "${D_CP_HOSTS[@]}"; do
    e2e_select_host "$host"
    echo "$E2E_HOST_ADDRESS"
  done | sort
}

e2e_deadhost_resolves() {
  [[ $(getent ahostsv4 "$M_API" | awk '{ print $1 }' | sort -u) == "$(e2e_deadhost_addresses)" ]]
}

# The recovery page of a cluster that lost its only control plane; deadhost needs none.
e2e_deadhost_recover() {
  case $E2E_STAGE in
    deadhost-snapshot)
      e2e_wait 300 e2e_etcd_waits "$D_CP_IP" || e2e_fail recover "etcd must wait without data on the new VM ($(e2e_etcd_shown "$D_CP_IP"))"
      e2e_lost_recover
      e2e_judge_lost_scheduling
      e2e_runbook "flux reconcile kustomization apps"
      ;;
    deadhost-no-snapshot)
      e2e_rebuild_etcd
      e2e_rebuild_worker
      e2e_rebuild_flux
      ;;
  esac
}

# Step 1 of the recovery page, before the sync: no live host has anything of the control plane.
e2e_deadhost_step1() {
  e2e_step1_finds recover "$D_CP"
  if [[ $E2E_STAGE == deadhost-snapshot ]]; then
    e2e_lost_credentials
  else
    e2e_runbook 'export TALOSCONFIG="$(autark8s cluster talosconfig small)"'
  fi
}

# Step 5 of the page: the credentials, then what the cluster says.
e2e_deadhost_check() {
  rm -f "$KUBECONFIG" "$TALOSCONFIG"
  e2e_runbook 'eval "$(autark8s cluster kubeconfig small)"
export TALOSCONFIG="$(autark8s cluster talosconfig small)"' || e2e_fail check "the credentials cannot be made"
  [[ -s $KUBECONFIG && -s $TALOSCONFIG ]] || e2e_fail check "the credentials are not where the run's shell has them"
  local start=$SECONDS
  e2e_wait 600 e2e_deadhost_voting || e2e_fail etcd "etcd does not have the voting members ${D_CPS[*]} within 10 minutes"
  e2e_say "finding: etcd had its members $((SECONDS - start)) s after the credentials"
  e2e_wait 600 e2e_nodes_ready || e2e_fail nodes "not every node is Ready within 10 minutes"
  e2e_wait 600 e2e_layers_ready || e2e_fail flux "not every Flux layer is Ready within 10 minutes"
  e2e_say "finding: every node and layer was Ready $((SECONDS - start)) s after the credentials"
  e2e_runbook "talosctl -n $D_CP_IP etcd members
kubectl get nodes
kubectl -n flux-system get kustomizations"
}

# The end of step 5: the commit of step 2 is pushed, and Flux takes it.
e2e_deadhost_push() {
  e2e_git -C "$E2E_PROJECT" push -q "$(yq -er .repo.url "$E2E_PROJECT/autark8s.yaml")" HEAD:refs/heads/main
  e2e_wait 600 e2e_deadhost_pushed || e2e_fail push "Flux has not taken the pushed commit within 10 minutes"
}

e2e_deadhost_pushed() {
  [[ $(kubectl --request-timeout=30s -n flux-system get kustomization flux-system -o jsonpath='{.status.lastAppliedRevision}') == *"$(git -C "$E2E_PROJECT" rev-parse HEAD)" ]] && e2e_layers_ready
}

e2e_deadhost_voting() {
  [[ $(e2e_move_members "${D_CP_IPS[-1]}") == "$(printf '%s false\n' "${D_CPS[@]}" | sort)" ]]
}

e2e_judge_deadhost_etcd() {
  local i
  if e2e_broken "$E2E_STAGE:etcd"; then
    e2e_select_host "$D_CP_HOST"
    e2e_host_ssh virsh suspend "$D_CP"
  fi
  e2e_deadhost_voting || e2e_fail etcd "etcd must have the voting members ${D_CPS[*]}, and no other"
  for i in "${!D_CPS[@]}"; do
    e2e_lost3_answers "${D_CP_IPS[i]}" || e2e_fail etcd "${D_CPS[i]} does not answer an etcd status"
    e2e_select_host "${D_CP_HOSTS[i]}"
    [[ $(e2e_host_ssh virsh domstate "${D_CPS[i]}") == running ]] || e2e_fail etcd "${D_CPS[i]} does not run on ${D_CP_HOSTS[i]}"
  done
}

e2e_judge_deadhost_nodes() {
  if e2e_broken "$E2E_STAGE:nodes"; then
    e2e_select_host small-host-2
    e2e_host_ssh virsh suspend small-worker-1
    kubectl --request-timeout=210s wait --for=condition=Ready=Unknown node/small-worker-1 --timeout=120s
  fi
  kubectl --request-timeout=30s get nodes
  e2e_nodes_ready || e2e_fail nodes "the nodes must be $E2E_NODES, all Ready"
}

# The worker that was dropped is no node of the cluster.
e2e_judge_deadhost_dropped() {
  local answer
  if e2e_broken "$E2E_STAGE:dropped"; then
    printf 'apiVersion: v1\nkind: Node\nmetadata: {name: %s}\n' "$D_DROP" | kubectl --request-timeout=30s create -f -
  fi
  answer=$(kubectl --request-timeout=30s get node "$D_DROP" 2>&1 || true)
  [[ $answer == *NotFound* ]] || e2e_fail dropped "$D_DROP is still a node of the cluster, or the nodes cannot be read"
}

# The API's name has the addresses of the hosts with a control plane alone, each of these passes a connection on, and their proxies name just each other.
e2e_judge_deadhost_dns() {
  local got address i pairs=()
  got=$(getent ahostsv4 "$M_API" | awk '{ print $1 }' | sort -u)
  e2e_select_host "$D_DEAD"
  if e2e_broken "$E2E_STAGE:dns"; then
    got+=$'\n'$E2E_HOST_ADDRESS
  fi
  [[ $'\n'$got$'\n' != *$'\n'"$E2E_HOST_ADDRESS"$'\n'* ]] || e2e_fail dns "$M_API still points at the dead host"
  [[ $got == "$(e2e_deadhost_addresses)" ]] || e2e_fail dns "$M_API points at $(tr '\n' ' ' <<<"$got"), not at the hosts of the control planes"
  for address in $got; do
    e2e_move_api dns "$address"
  done
  for i in "${!D_CPS[@]}"; do
    pairs+=("${D_CP_HOSTS[i]}:${D_CPS[i]}")
  done
  e2e_move3_proxies_are dns "${pairs[@]}"
}

e2e_judge_deadhost_object() {
  kubectl --request-timeout=30s -n default get configmap e2e-deadhost || e2e_fail object "the ConfigMap made just before the loss is not there"
}

e2e_judge_deadhost_pods() {
  if e2e_broken "$E2E_STAGE:pods"; then
    kubectl --request-timeout=30s run e2e-bad --image=registry.invalid/none:1 --restart=Never
  fi
  e2e_judge_pods_stay 600 e2e_workloads_not_ready
}

e2e_deadhost_stage() {
  local step judges=(etcd nodes dns flux pods settled)
  e2e_move_names
  e2e_deadhost_names
  case $E2E_STAGE in
    deadhost) judges+=(object) ;;
    deadhost-snapshot)
      e2e_lost_names
      judges=(dropped "${judges[@]}" state secret claim)
      ;;
    *)
      e2e_rebuild_names
      judges+=(lost data)
      ;;
  esac
  export TALOSCONFIG
  TALOSCONFIG=$(e2e_adopter autark8s cluster talosconfig small)
  e2e_step dead-before "$E2E_WORK/dead-before.log" e2e_deadhost_before
  e2e_step dead-off "$E2E_WORK/dead-off.log" e2e_deadhost_off
  export E2E_DEAD_HOST=$D_DEAD E2E_NODES=$D_NODES E2E_DROPPED_WORKER=$D_DROP
  e2e_step dead-remove "$E2E_WORK/dead-remove.log" e2e_deadhost_remove
  e2e_step dead-configure "$E2E_WORK/dead-configure.log" e2e_deadhost_configure
  if [[ $E2E_STAGE != deadhost ]]; then
    e2e_step dead-step1 "$E2E_WORK/dead-step1.log" e2e_deadhost_step1
  fi
  e2e_step dead-sync "$E2E_WORK/dead-sync.log" e2e_deadhost_sync
  if [[ $E2E_STAGE != deadhost ]]; then
    e2e_step dead-recover "$E2E_WORK/dead-recover.log" e2e_deadhost_recover
  fi
  e2e_step dead-check "$E2E_WORK/dead-check.log" e2e_deadhost_check
  e2e_step dead-push "$E2E_WORK/dead-push.log" e2e_deadhost_push
  for step in "${judges[@]}"; do
    case $step in
      flux | settled) e2e_step "dead-$step" "$E2E_WORK/dead-$step.log" "e2e_judge_move_$step" ;;
      state | secret | claim) e2e_step "dead-$step" "$E2E_WORK/dead-$step.log" "e2e_judge_lost_$step" ;;
      lost | data) e2e_step "dead-$step" "$E2E_WORK/dead-$step.log" "e2e_judge_rebuild_$step" ;;
      *) e2e_step "dead-$step" "$E2E_WORK/dead-$step.log" "e2e_judge_deadhost_$step" ;;
    esac
  done
  rg 'finding:' "$E2E_WORK"/dead-*.log >&2 || true
  e2e_say "$E2E_STAGE: every step passed"
}
