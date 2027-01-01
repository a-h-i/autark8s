#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run for --dead: a cluster of three control planes loses quorum, or all of them, and some were on servers whose power is cut for good.
# It takes the dead hosts out by the commands of docs/runbooks/remove-a-host-that-is-gone-for-good.md and goes on with the page that one leads to, in the
# run's copy. The commands and judgements are those of deadhost.sh, survivor.sh, lost.sh and rebuild.sh; here is what differs with a dead host.
#   survivor --dead moved    small-host and small-host-3 die with small-cp-1 and small-cp-3; both move to small-host-4, new to the cluster
#   survivor --dead dropped  the same two die, and both control planes are dropped
#   survivor --dead mixed    small-host dies with small-cp-1, which moves to small-host-4; small-cp-3 is lost with its disk on a host that answers
#   lost|rebuild --three --dead moved  small-host dies with small-cp-1, which moves to small-host-4; the other two are lost on hosts that answer

# shellcheck disable=SC2034 # deadhost.sh, lost.sh, quorum.sh and survivor.sh read these.
e2e_deadquorum_names() {
  e2e_move_names
  D_CP=small-cp-1 D_CP_IP=10.32.1.10 D_CP_HOST=small-host-4 D_DROP=''
  N_LOST=() N_DROPS=() N_STAYS=(small-cp-2=small-host-2 small-worker-1=small-host-2)
  case $E2E_STAGE-$E2E_DEAD in
    survivor-moved)
      N_DEAD=(small-host small-host-3) D_LIVE=(small-host-2 small-host-4)
      N_MOVES=(small-cp-1=small-host-4 small-cp-3=small-host-4)
      D_CPS=(small-cp-1 small-cp-2 small-cp-3) D_CP_IPS=(10.32.1.10 10.32.1.12 10.32.1.13) D_CP_HOSTS=(small-host-4 small-host-2 small-host-4)
      ;;
    survivor-mixed)
      N_DEAD=(small-host) D_LIVE=(small-host-2 small-host-3 small-host-4)
      N_MOVES=(small-cp-1=small-host-4) N_LOST=(small-cp-3=small-host-3)
      D_CPS=(small-cp-1 small-cp-2 small-cp-3) D_CP_IPS=(10.32.1.10 10.32.1.12 10.32.1.13) D_CP_HOSTS=(small-host-4 small-host-2 small-host-3)
      ;;
    survivor-dropped)
      N_DEAD=(small-host small-host-3) D_LIVE=(small-host-2)
      N_MOVES=() N_DROPS=(small-cp-1 small-cp-3)
      D_CPS=(small-cp-2) D_CP_IPS=(10.32.1.12) D_CP_HOSTS=(small-host-2)
      ;;
    *)
      N_DEAD=(small-host) D_LIVE=(small-host-2 small-host-3 small-host-4)
      N_MOVES=(small-cp-1=small-host-4) N_LOST=(small-cp-2=small-host-2 small-cp-3=small-host-3)
      D_CPS=(small-cp-1 small-cp-2 small-cp-3) D_CP_IPS=(10.32.1.10 10.32.1.12 10.32.1.13) D_CP_HOSTS=(small-host-4 small-host-2 small-host-3)
      ;;
  esac
}

# e2e_deadquorum_plan_refused <sync without colours> <moved vm=host, with spaces> <lost vm=host, with spaces> <dropped vm, with spaces>: what keeps the
# pages from answering yes. The plan makes each moved and each lost control plane and what a host new to the cluster needs, changes Talos in place,
# replaces only the lost ones' config ISO entry, forgets each dropped one's machine, and does nothing else. Once one is dropped, the config ISO entry of each VM
# that stays (N_STAYS) must be replaced too.
e2e_deadquorum_plan_refused() {
  local plan=$1 pair vm line known machine gone
  local -a moves lost drops stays=()
  read -ra moves <<<"$2"
  read -ra lost <<<"$3"
  read -ra drops <<<"$4"
  ((${#drops[@]} == 0)) || stays=("${N_STAYS[@]}")
  while IFS= read -r line; do
    known=false
    case $line in
      'module.cluster.module.talos_cluster.'*' will be updated in-place') known=true ;;
    esac
    for pair in "${drops[@]}"; do
      [[ $line != "module.cluster.module.talos_cluster.talos_machine.this[\"$pair\"] will be destroyed" ]] || known=true
    done
    for pair in "${stays[@]}"; do
      [[ $line != "module.host[\"${pair#*=}\"].module.vm[\"${pair%%=*}\"].terraform_data.config_iso must be replaced" ]] || known=true
    done
    for pair in "${moves[@]}"; do
      case $line in
        "module.host[\"${pair#*=}\"].module.vm[\"${pair%%=*}\"]."*' will be created') known=true ;;
        "module.host[\"${pair#*=}\"].libvirt_network.out will be created" | "module.host[\"${pair#*=}\"].libvirt_volume.talos_iso will be created") known=true ;;
      esac
    done
    for pair in "${lost[@]}"; do
      vm="module.host[\"${pair#*=}\"].module.vm[\"${pair%%=*}\"]"
      case $line in
        "$vm.libvirt_"*' will be created' | "$vm.libvirt_"*' has been deleted' | "$vm.terraform_data.config_iso must be replaced") known=true ;;
      esac
    done
    [[ $known == true ]] || echo "unexpected: $line"
  done < <(sed -n 's/^  # \([a-z].*\)$/\1/p' "$plan")
  for pair in "${moves[@]}" "${lost[@]}"; do
    vm="module.host[\"${pair#*=}\"].module.vm[\"${pair%%=*}\"]"
    grep -qF "$vm.libvirt_domain.this will be created" "$plan" || echo "missing: a new VM for ${pair%%=*}"
    grep -qF "$vm.libvirt_volume.system_controlplane[0] will be created" "$plan" || echo "missing: a new system disk for ${pair%%=*}"
  done
  for pair in "${drops[@]}"; do
    machine="module.cluster.module.talos_cluster.talos_machine.this[\"$pair\"] will be destroyed"
    grep -qF "$machine" "$plan" || echo "missing: $machine"
  done
  for pair in "${stays[@]}"; do
    machine="module.host[\"${pair#*=}\"].module.vm[\"${pair%%=*}\"].terraform_data.config_iso must be replaced"
    grep -qF "$machine" "$plan" || echo "missing: $machine"
  done
  gone=$((${#lost[@]} + ${#drops[@]} + ${#stays[@]}))
  grep -qE "^Plan: [0-9]+ to add, [0-9]+ to change, $gone to destroy\." "$plan" || echo "the plan does not end $gone to destroy"
}

# The disaster: the power of each dead server is cut, and the control planes on hosts that answer are gone with their disks.
e2e_deadquorum_off() {
  for D_DEAD in "${N_DEAD[@]}"; do
    e2e_deadhost_off
  done
}

# Step 2 of the page, for each dead host in turn. --break dead leaves the last one in the project.
e2e_deadquorum_remove() {
  local pair file=$E2E_PROJECT/topology/clusters/small.yaml
  for D_DEAD in "${N_DEAD[@]}"; do
    if [[ $D_DEAD == "${N_DEAD[-1]}" ]] && e2e_broken "$E2E_STAGE:dead"; then continue; fi
    D_MOVES=() D_DROP=''
    for pair in "${N_MOVES[@]}"; do
      [[ $(VM=${pair%%=*} yq '.node_pools.controlplane.nodes[strenv(VM)].host' "$file") != "$D_DEAD" ]] || D_MOVES+=("$pair")
    done
    for pair in "${N_DROPS[@]}"; do
      [[ $(VM=$pair yq '.node_pools.controlplane.nodes[strenv(VM)].host' "$file") != "$D_DEAD" ]] || D_DROP=$pair
    done
    e2e_deadhost_remove
  done
}

# e2e_deadquorum_timed <seconds> <command>: runs a command of the page and holds it to the page's time for it.
e2e_deadquorum_timed() {
  local start end
  start=$(date +%s%N)
  timeout "$1" "$E2E_ADOPTER" bash -euo pipefail -c "$2" || e2e_fail reach "within $1 s this did not reach the control plane that is left: $2"
  end=$(date +%s%N)
  e2e_say "finding: $(((end - start) / 1000000)) ms: $2"
}

# While the API's name still points at the dead hosts, the pages' commands reach the control plane at the address, each time.
e2e_deadquorum_reach() {
  local ip=$1 host command _
  local -a commands=("talosctl -n $ip service etcd" "talosctl -n $ip get etcdmembershipstatus" "talosctl -n $ip get machinestatus" "talosctl -n $ip etcd members")
  for host in "${N_DEAD[@]}"; do
    e2e_select_host "$host"
    getent ahostsv4 "$M_API" | grep -q "^$E2E_HOST_ADDRESS " || e2e_fail reach "$M_API no longer points at $host: this shows nothing"
    e2e_say "finding: a connection to $host: $(curl -s --max-time 40 -o /dev/null -w '%{errormsg} after %{time_total} s' "http://$E2E_HOST_ADDRESS:6443/" || true)"
  done
  for _ in 1 2 3; do
    for command in "${commands[@]}"; do
      e2e_deadquorum_timed 60 "$command"
    done
    e2e_deadquorum_timed 300 'autark8s cluster kubeconfig small >/dev/null'
    e2e_deadquorum_timed 300 'kubectl get --raw /readyz'
  done
}

# The page's yes to the sync, with the hosts gone. --break plan taints talos_cluster; --break dead meets the dead host that is still listed.
e2e_deadquorum_sync() {
  local dry=$E2E_WORK/sync-deadquorum.log stops
  if e2e_broken "$E2E_STAGE:plan" || e2e_broken "$E2E_STAGE:bootstrap"; then
    e2e_adopter autark8s cluster tofu small -- taint module.cluster.module.talos_cluster.talos_cluster.this
  fi
  if ! e2e_runbook "autark8s cluster sync small --verbose" >"$dry" 2>&1; then
    e2e_plain "$dry"
    e2e_fail plan "the sync fails: $(grep -m 1 -A 4 'Error: ' "$dry.plain" | tr -s ' \n' ' ')"
  fi
  cat "$dry"
  e2e_plain "$dry"
  e2e_say "finding: the plan: $(grep -E '^Plan: |^  # [a-z]|would |could not read' "$dry.plain" | tr -s ' ' | tr '\n' ';')"
  stops=$(e2e_deadquorum_plan_refused "$dry.plain" "${N_MOVES[*]}" "${N_LOST[*]}" "${N_DROPS[*]}")
  [[ -z $stops ]] || e2e_fail plan "the page answers no to this plan: $(tr '\n' ';' <<<"$stops")"
  if ((${#N_DROPS[@]})); then
    e2e_deadquorum_boots >"$E2E_WORK/boots" || e2e_fail running "the boot IDs of the nodes that stay cannot be read before the sync"
  fi
  e2e_runbook "autark8s cluster sync small --apply" || e2e_fail sync "the apply failed, and the page stops here"
  date +%s >"$E2E_WORK/survivor-applied"
}

# The boot ID of each node that stays, which is another one after any restart.
e2e_deadquorum_boots() {
  local ip id
  for ip in "$S_IP" 10.32.1.11; do
    id=$(e2e_adopter timeout 20 talosctl -n "$ip" read /proc/sys/kernel/random/boot_id) && [[ $id =~ ^[0-9a-f-]{36}$ ]] || return 1
    echo "$ip $id"
  done
}

# The sync that wrote the config ISOs of the nodes that stay restarted none of them.
e2e_deadquorum_running() {
  local after
  after=$(e2e_deadquorum_boots) || e2e_fail running "the boot IDs of the nodes that stay cannot be read"
  [[ $after == "$(<"$E2E_WORK/boots")" ]] || e2e_fail running "a node that stays has restarted since the sync: $(diff "$E2E_WORK/boots" - <<<"$after")"
  e2e_say "finding: no node that stays has restarted since before the sync: $(tr '\n' ';' <<<"$after")"
}

# The nodes of the control planes that were dropped are deleted, as the page says. --break dropped leaves them.
e2e_deadquorum_dropped() {
  local vm answer
  for vm in "${N_DROPS[@]}"; do
    e2e_broken "$E2E_STAGE:dropped" || e2e_runbook "kubectl delete node $vm"
  done
  for vm in "${N_DROPS[@]}"; do
    answer=$(kubectl --request-timeout=60s get node "$vm" 2>&1 || true)
    echo "$answer"
    [[ $'\n'$answer != *$'\n'"$vm "* ]] || e2e_fail dropped "$vm is still a node of the cluster"
    [[ $answer == *NotFound* ]] || e2e_fail dropped "the nodes cannot be read"
    ! grep -q "$vm" "$E2E_PROJECT/topology/clusters/small.yaml" || e2e_fail dropped "$vm is still in the topology"
  done
}

# The API's name has the addresses of the hosts with a control plane alone, and each passes a connection on.
e2e_deadquorum_dns() {
  local host address
  e2e_wait 420 eval '[[ $(getent ahostsv4 "$M_API" | awk "{ print \$1 }" | sort -u) == "$(e2e_deadhost_addresses | sort -u)" ]]' \
    || e2e_fail dns "$M_API points at $(getent ahostsv4 "$M_API" | awk '{ print $1 }' | sort -u | tr '\n' ' ')and not at the hosts of the control planes alone"
  for address in $(e2e_deadhost_addresses | sort -u); do
    e2e_move_api dns "$address"
  done
  for host in "${N_DEAD[@]}"; do
    [[ -z $(e2e_deadhost_still_named "$host") ]] || e2e_fail dns "$host is still named: $(e2e_deadhost_still_named "$host")"
  done
}

# What survivor.sh reads once the dead hosts are out: where the lost control planes are now, and which control planes and nodes there must be.
# shellcheck disable=SC2034 # quorum.sh, survivor.sh and cluster.sh read these.
e2e_deadquorum_after() {
  S_LOST_HOSTS=("$D_CP_HOST" "$D_CP_HOST")
  [[ $E2E_DEAD != mixed ]] || S_LOST_HOSTS[1]=small-host-3
  Q_IPS=("${D_CP_IPS[@]}") S_CPS=("${D_CPS[@]}")
  E2E_NODES=$(printf '%s\n' "${D_CPS[@]}" small-worker-1 | jq -R . | jq -sc .)
}

# The control plane on a host that answers is gone with its disk, and the page's gate names nothing there.
e2e_deadquorum_lose_one() {
  local pair=${N_LOST[0]}
  e2e_destroy_vm "${pair#*=}" "${pair%%=*}"
  e2e_step1_finds loss "${pair%%=*}"
}

e2e_deadquorum_survivor() {
  local step
  e2e_survivor_names
  e2e_deadquorum_names
  export TALOSCONFIG
  TALOSCONFIG=$(e2e_adopter autark8s cluster talosconfig small)
  e2e_step survivor-before "$E2E_WORK/survivor-before.log" e2e_survivor_before
  e2e_step survivor-off "$E2E_WORK/survivor-off.log" e2e_deadquorum_off
  export E2E_DEAD_HOST="${N_DEAD[*]}"
  [[ $E2E_DEAD != mixed ]] || e2e_step survivor-lose "$E2E_WORK/survivor-lose.log" e2e_deadquorum_lose_one
  e2e_wait 120 e2e_quorum_no_leader || e2e_fail loss "with two gone, $S_RUNNING must say that there is no leader"
  e2e_step survivor-snapshot "$E2E_WORK/survivor-snapshot.log" e2e_survivor_snapshot
  e2e_step survivor-remove "$E2E_WORK/survivor-remove.log" e2e_deadquorum_remove
  e2e_step survivor-configure "$E2E_WORK/survivor-configure.log" e2e_deadhost_configure
  e2e_deadquorum_after
  e2e_step survivor-gone "$E2E_WORK/survivor-gone.log" e2e_deadquorum_gate
  for step in wipe recover; do
    e2e_step "survivor-$step" "$E2E_WORK/survivor-$step.log" "e2e_survivor_$step"
  done
  e2e_step survivor-reach "$E2E_WORK/survivor-reach.log" e2e_deadquorum_reach "$S_IP"
  e2e_step survivor-state "$E2E_WORK/survivor-state.log" e2e_judge_survivor_state
  e2e_step survivor-exec "$E2E_WORK/survivor-exec.log" e2e_survivor_exec
  e2e_step survivor-claim "$E2E_WORK/survivor-claim.log" e2e_judge_lost_claim
  e2e_step survivor-gap "$E2E_WORK/survivor-gap.log" e2e_judge_survivor_gap
  e2e_step survivor-sync "$E2E_WORK/survivor-sync.log" e2e_deadquorum_sync
  [[ $E2E_DEAD != dropped ]] || e2e_step survivor-dropped "$E2E_WORK/survivor-dropped.log" e2e_deadquorum_dropped
  e2e_step survivor-etcd "$E2E_WORK/survivor-etcd.log" e2e_judge_survivor_etcd
  e2e_step survivor-pod "$E2E_WORK/survivor-pod.log" e2e_judge_survivor_pod
  [[ $E2E_DEAD != dropped ]] || e2e_step survivor-running "$E2E_WORK/survivor-running.log" e2e_deadquorum_running
  e2e_step survivor-dns "$E2E_WORK/survivor-dns.log" e2e_deadquorum_dns
  e2e_step survivor-settled "$E2E_WORK/survivor-settled.log" e2e_judge_move_settled
  rg --no-filename 'finding:' "$E2E_WORK"/survivor-*.log >&2 || true
  e2e_say "survivor --dead $E2E_DEAD: every step passed"
}

# The restore page's gate goes on: no host that is left has anything of a lost control plane.
e2e_deadquorum_gate() {
  local found
  found=$(e2e_survivor_named) || e2e_fail gone "a command of the gate failed on a host that answers"
  [[ -z $found ]] || e2e_fail gone "the page stops before the wipe: $found"
}

# The two control planes on hosts that answer are gone too; step 1 of the recovery page then names nothing.
# shellcheck disable=SC2034 # e2e_lose_cps reads these.
e2e_deadquorum_lose() {
  local -a E2E_CPS=(small-cp-2 small-cp-3) E2E_CP_HOSTS=(small-host-2 small-host-3)
  e2e_lose_cps
}

e2e_deadquorum_step1() {
  local cp
  for cp in "${D_CPS[@]}"; do
    e2e_step1_finds recover "$cp"
  done
  if [[ $E2E_STAGE == lost ]]; then
    e2e_lost_credentials
  else
    e2e_runbook 'export TALOSCONFIG="$(autark8s cluster talosconfig small)"'
  fi
}

e2e_deadquorum_all() {
  local step steps
  "e2e_${E2E_STAGE}_names"
  e2e_deadquorum_names
  export TALOSCONFIG
  TALOSCONFIG=$(e2e_adopter autark8s cluster talosconfig small)
  if [[ $E2E_STAGE == lost ]]; then
    e2e_step lost-snapshot "$E2E_WORK/lost-snapshot.log" e2e_lost_snapshot
  else
    e2e_step rebuild-before "$E2E_WORK/rebuild-before.log" e2e_rebuild_before
  fi
  e2e_step dead-off "$E2E_WORK/dead-off.log" e2e_deadquorum_off
  export E2E_DEAD_HOST="${N_DEAD[*]}"
  e2e_step dead-lose "$E2E_WORK/dead-lose.log" e2e_deadquorum_lose
  e2e_step dead-remove "$E2E_WORK/dead-remove.log" e2e_deadquorum_remove
  e2e_step dead-configure "$E2E_WORK/dead-configure.log" e2e_deadhost_configure
  e2e_step dead-step1 "$E2E_WORK/dead-step1.log" e2e_deadquorum_step1
  e2e_step dead-sync "$E2E_WORK/dead-sync.log" e2e_deadquorum_sync
  if [[ $E2E_STAGE == lost ]]; then
    e2e_wait 300 e2e_etcd_waits "$D_CP_IP" || e2e_fail bootstrap "etcd must wait without data on the new VM ($(e2e_etcd_shown "$D_CP_IP"))"
    e2e_step lost-recover "$E2E_WORK/lost-recover.log" e2e_lost_recover
    steps='nodes pods scheduling flux state secret claim'
  else
    e2e_step rebuild-etcd "$E2E_WORK/rebuild-etcd.log" e2e_rebuild_etcd
    steps='nodes flux pods lost data'
  fi
  e2e_step "$E2E_STAGE-join" "$E2E_WORK/$E2E_STAGE-join.log" e2e_judge_etcd join
  if [[ $E2E_STAGE == rebuild ]]; then
    e2e_step rebuild-worker "$E2E_WORK/rebuild-worker.log" e2e_rebuild_worker
    e2e_step rebuild-flux-bootstrap "$E2E_WORK/rebuild-flux-bootstrap.log" e2e_rebuild_flux
  fi
  for step in $steps; do
    e2e_step "$E2E_STAGE-$step" "$E2E_WORK/$E2E_STAGE-$step.log" "e2e_judge_${E2E_STAGE}_$step"
  done
  e2e_step dead-dns "$E2E_WORK/dead-dns.log" e2e_deadquorum_dns
  e2e_step "$E2E_STAGE-sync" "$E2E_WORK/$E2E_STAGE-sync.log" "e2e_judge_${E2E_STAGE}_sync"
  rg --no-filename 'finding:' "$E2E_WORK"/{dead,lost,rebuild}-*.log >&2 || true
  e2e_say "$E2E_STAGE --three --dead $E2E_DEAD: every step passed"
}
