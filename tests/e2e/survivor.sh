#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run after the cluster stage passes on the copy tests/e2e/three.sh made, with the first three hosts. It loses two of three
# control planes, the first by name among them, restores the one that is left and makes the lost ones again with one sync, by the commands of
# docs/runbooks/control-plane-failure/restore-etcd-after-quorum-is-lost.md, in the run's copy. On the way it holds the page's gate and its rule for the sync's plan to
# what must stop the reader: a VM that is shut off, a disk without its VM, a host that doesn't answer, and plans no reader may apply.
# The faults are made with virsh and are no steps of the page. Each command of the page runs as the adopter (e2e_runbook) and is printed first.
# The snapshot holds the cluster's Secrets: it stays in the adopter's runtime folder, which goes with the run unless --keep.

# shellcheck disable=SC2034 # lost.sh, move.sh and quorum.sh read these.
e2e_survivor_names() {
  e2e_quorum_names
  e2e_move_names
  e2e_lost_names
  S_RUNNING=$Q_KEEP S_IP=$Q_KEEP_IP S_LOST=("${Q_STOPPED[@]}") S_LOST_HOSTS=("${Q_STOPPED_HOSTS[@]}")
  S_OBJECT=e2e-survivor-before S_SECRET=e2e-survivor-secret S_SECRET_VALUE=e2e-survivor-value S_CLOCK=e2e-survivor-clock
  S_TALOS=module.cluster.module.talos_cluster.talos_cluster.this
  S_CPS=(small-cp-1 small-cp-2 small-cp-3)
}

# The judgements of what the page's commands print: each prints why the page stops there, and nothing when it goes on.

# e2e_survivor_plan_refused <sync without colours> <vm=host>...: what keeps the page from answering yes. Each lost control plane gets a new VM and a new
# system disk, every VM and volume in the plan is created and is a lost one's, talos_cluster is neither made nor replaced, and nothing is destroyed or
# replaced but the lost ones' config ISO entry.
e2e_survivor_plan_refused() {
  local plan=$1 pair vm line known
  shift
  while IFS= read -r line; do
    known=false
    for pair in "$@"; do
      vm="module.host[\"${pair#*=}\"].module.vm[\"${pair%%=*}\"]"
      case $line in
        "$vm.libvirt_"*' will be created' | "$vm.terraform_data.config_iso must be replaced") known=true ;;
      esac
    done
    case $line in
      # OpenTofu's notes of what it found are no changes.
      *' has been deleted' | *' has changed') known=true ;;
      *.libvirt_*) ;;
      *' will be updated in-place') known=true ;;
    esac
    [[ $known == true ]] || echo "unexpected: $line"
  done < <(sed -n 's/^  # \([a-z].*\)$/\1/p' "$plan")
  for pair in "$@"; do
    vm="module.host[\"${pair#*=}\"].module.vm[\"${pair%%=*}\"]"
    grep -qF "$vm.libvirt_domain.this will be created" "$plan" || echo "missing: a new VM for ${pair%%=*}"
    grep -qF "$vm.libvirt_volume.system_controlplane[0] will be created" "$plan" || echo "missing: a new system disk for ${pair%%=*}"
  done
}

# e2e_survivor_gap <first> <last>: the ticks on stdin, one time in seconds a line, begin by <first>, reach <last> less 5, and never leave more than 5 s out.
# A paused VM's clock can stand still too, so the last tick is held to the runner's clock.
e2e_survivor_gap() {
  awk -v first="$1" -v last="$2" '
    NR == 1 && $1 > first { print "the first tick is " $1 - first " s after the loss" }
    NR > 1 && $1 - before > 5 { print "no tick for " $1 - before " s" }
    { before = $1 }
    END { if (!NR) print "no tick"; else if (last - before > 5) print "the last tick is " last - before " s old" }'
}

# The VMs and volumes of every host, and the member and raft index of the etcd that is left, to show that a stop left all as it was.
e2e_survivor_state() {
  local host
  for host in "${E2E_HOSTS[@]}"; do
    [[ " ${E2E_DEAD_HOST:-} " != *" $host "* ]] || continue
    e2e_select_host "$host"
    e2e_host_ssh 'virsh list --all; for p in $(virsh pool-list --all --name); do virsh vol-list "$p"; done' | awk -v host="$host" 'NF { $1 = $1; print host, $0 }' || return 1
  done
  e2e_adopter timeout 20 talosctl -n "$S_IP" etcd status | e2e_quorum_raft
}

e2e_survivor_pairs() {
  local i
  for i in "${!S_LOST[@]}"; do
    echo "${S_LOST[i]}=${S_LOST_HOSTS[i]}"
  done
}

# What the cluster holds just before the loss: an object, a Secret, a bound claim with its file, and a pod on the worker that says the time each second.
e2e_survivor_before() {
  e2e_wait 120 e2e_quorum_one_leader || e2e_fail before "the three control planes must name one leader before the loss"
  e2e_nodes_ready || e2e_fail before "every node must be Ready before the loss"
  e2e_layers_ready || e2e_fail before "every Flux layer must be Ready before the loss"
  e2e_lost_claim
  kubectl --request-timeout=30s apply -f - <<YAML
apiVersion: v1
kind: Pod
metadata: {name: $S_CLOCK, namespace: default}
spec:
  nodeName: small-worker-1
  automountServiceAccountToken: false
  restartPolicy: Never
  containers:
    - name: clock
      image: curlimages/curl:8.12.1
      command: [sh, -c, "while :; do date +%s; sleep 1; done"]
      securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}, seccompProfile: {type: RuntimeDefault}, runAsNonRoot: true, runAsUser: 100}
YAML
  e2e_wait 180 kubectl --request-timeout=30s -n default wait --for=condition=Ready "pod/$S_CLOCK" --timeout=10s || e2e_fail before "the pod that says the time did not start"
  local value=$S_SECRET_VALUE
  ! e2e_broken survivor:secret || value=another
  kubectl --request-timeout=30s -n default create secret generic "$S_SECRET" --from-literal=value="$value"
  e2e_broken survivor:object || kubectl --request-timeout=30s -n default create configmap "$S_OBJECT" --from-literal=a=b
  sleep 2
  date +%s >"$E2E_WORK/survivor-loss"
}

# Both VMs are cut off, and the one that is left says that there is no leader.
e2e_survivor_loss() {
  e2e_quorum_off 0 destroy
  e2e_quorum_off 1 destroy
  e2e_wait 120 e2e_quorum_no_leader || e2e_fail loss "with two gone, $S_RUNNING must say that there is no leader"
}

# The first of step 1 for `no leader`: a new snapshot in a folder that has none, with nothing in the cluster changed.
e2e_survivor_snapshot() {
  local file out='' before after
  rm -f "$TALOSCONFIG"
  e2e_runbook 'export TALOSCONFIG="$(autark8s cluster talosconfig small)"'
  [[ -s $TALOSCONFIG ]] || e2e_fail snapshot "cluster talosconfig did not make the talosconfig the run uses"
  file=$(e2e_adopter autark8s cluster runtime-folder small)/$Q_SNAPSHOT
  [[ ! -e $file ]] || e2e_fail snapshot "$file is there before the snapshot"
  before=$(e2e_survivor_state)
  if ! e2e_broken survivor:snapshot; then
    out=$(e2e_runbook 'folder="$(autark8s cluster runtime-folder small)" &&
  timeout 60 talosctl -n '"$S_IP"' etcd snapshot "$folder/'"$Q_SNAPSHOT"'"' 2>&1) || e2e_fail snapshot "no snapshot without a leader: $(tail -n 2 <<<"$out")"
  fi
  echo "$out"
  [[ -s $file && $out =~ hash\ [0-9a-f]+,\ revision\ [1-9][0-9]*,\ total\ keys\ [1-9] ]] || e2e_fail snapshot "the page stops: there is no snapshot, or no hash, revision and key count"
  after=$(e2e_survivor_state)
  [[ -n $before && $before == "$after" ]] || e2e_fail snapshot "the snapshot changed the cluster: $(diff <(echo "$before") <(echo "$after"))"
}

# What the page's gate names of the lost control planes, as e2e_step1_names prints it.
e2e_survivor_named() {
  local vm found=''
  for vm in "${S_LOST[@]}"; do
    { found+=$(e2e_step1_names "$vm" 3>&1 >&4)$'\n'; } 4>&2 || return 1
  done
  sed '/^$/d' <<<"$found" | sort
}

# e2e_survivor_dry <name>: a sync that applies nothing, its output in a file for the plan's rule. It says whether sync made a plan or failed.
e2e_survivor_dry() {
  local log=$E2E_WORK/sync-$1.log status=0
  e2e_runbook "autark8s cluster sync small" >"$log" 2>&1 || status=$?
  cat "$log"
  e2e_plain "$log"
  e2e_say "finding: sync with $1 ends with $status: $(grep -E '^Plan: |^  # [a-z]|^Error|nothing changed' "$log.plain" | tr -s ' ' | tr '\n' ';')"
}

# e2e_survivor_stops <name> <expected>: that sync's plan is refused, with a reason that holds the text. A sync without a plan shows nothing.
e2e_survivor_stops() {
  local log=$E2E_WORK/sync-$1.log.plain pairs stops
  mapfile -t pairs < <(e2e_survivor_pairs)
  grep -q '^Plan: ' "$log" || e2e_fail refuse "with $1, sync shows no plan"
  stops=$(e2e_survivor_plan_refused "$log" "${pairs[@]}")
  [[ $stops == *"$2"* ]] || e2e_fail refuse "with $1, the page must answer no for '$2', and says: ${stops:-yes}"
}

# What must stop the reader before the wipe. Nothing is applied, and what is left stays as it was.
e2e_survivor_refuse() {
  local i vm host unit before after found
  before=$(e2e_survivor_state)
  found=$(e2e_survivor_named) || e2e_fail refuse "a command of the gate failed on a host that answers"
  for i in 0 1; do
    [[ $found == *"${S_LOST_HOSTS[i]} VM shut off"* ]] || e2e_fail refuse "the gate must name ${S_LOST[i]}, shut off; it names: $found"
  done
  e2e_survivor_dry old-vms
  e2e_survivor_stops old-vms 'libvirt_domain.this will be updated in-place'

  # The host is silent for the length of one command: its server stands still, with nothing running on it.
  host=${S_LOST_HOSTS[1]}
  e2e_select_host "$host"
  unit=$(e2e_dev 30 server show "$(e2e_dev 30 server ls --namespace "$E2E_NS" --json | jq -er --arg host "$host" '.servers[] | select(.name == $host) | .id')" --json | jq -er .unit)
  systemctl --user kill -s STOP "$unit"
  found=0
  e2e_runbook "timeout 20 ssh root@$E2E_HOST_ADDRESS virsh list --all" || found=$?
  systemctl --user kill -s CONT "$unit"
  ((found != 0)) || e2e_fail refuse "the gate's command must fail on a host that doesn't answer"
  e2e_wait 120 e2e_host_ssh true || e2e_fail refuse "$host does not answer again"
  after=$(e2e_survivor_state)
  [[ -n $before && $before == "$after" ]] || e2e_fail refuse "a stop changed the cluster: $(diff <(echo "$before") <(echo "$after"))"

  for i in 0 1; do
    e2e_select_host "${S_LOST_HOSTS[i]}"
    e2e_host_ssh "virsh undefine ${S_LOST[i]} --nvram && virsh vol-delete ${S_LOST[i]}-config.iso --pool images"
  done
  before=$(e2e_survivor_state)
  found=$(e2e_survivor_named) || e2e_fail refuse "a command of the gate failed on a host that answers"
  [[ $found == "$(printf '%s\n' "${S_LOST_HOSTS[0]} volume ${S_LOST[0]}-system" "${S_LOST_HOSTS[1]} volume ${S_LOST[1]}-system" | sort)" ]] \
    || e2e_fail refuse "the gate must name the two disks that are left without a VM; it names: $found"
  e2e_survivor_dry old-disks
  e2e_survivor_stops old-disks 'missing: a new system disk'
  after=$(e2e_survivor_state)
  [[ -n $before && $before == "$after" ]] || e2e_fail refuse "a stop changed the cluster: $(diff <(echo "$before") <(echo "$after"))"
}

# Both are gone, and the gate goes on. --break gone leaves one disk.
e2e_survivor_gone() {
  local i found
  for i in 0 1; do
    if [[ $i == 1 ]] && e2e_broken survivor:gone; then continue; fi
    e2e_select_host "${S_LOST_HOSTS[i]}"
    e2e_host_ssh "virsh vol-delete ${S_LOST[i]}-system --pool vms"
  done
  found=$(e2e_survivor_named) || e2e_fail gone "a command of the gate failed on a host that answers"
  [[ -z $found ]] || e2e_fail gone "the page stops before the wipe: $found"
}

# Steps 2 and 3 of the page.
e2e_survivor_wipe() {
  e2e_runbook "talosctl -n $S_IP reset --graceful=false --reboot --system-labels-to-wipe=EPHEMERAL"
  e2e_wait 300 e2e_etcd_waits "$S_IP" || e2e_fail wipe "etcd must wait without data after the wipe, not $(e2e_etcd_shown "$S_IP")"
  e2e_runbook "talosctl -n $S_IP service etcd" || true
  e2e_runbook "talosctl -n $S_IP get etcdmembershipstatus" || true
  e2e_runbook "talosctl -n $S_IP get machinestatus"
}

e2e_survivor_etcd_healthy() {
  e2e_adopter timeout 20 talosctl -n "$S_IP" service etcd | awk '$1 == "STATE" { state = $2 } $1 == "HEALTH" { health = $2 } END { exit !(state == "Running" && health == "OK") }'
}

# The API answers five times, a second apart: each host's proxy learns by itself, within two seconds or so, that it is back.
# A kubectl waits 10 s for each silent address of the API's name, so one has a minute; e2e_survivor_recover holds all of it to the page's five.
e2e_survivor_api() {
  local _
  for _ in 1 2 3 4 5; do
    kubectl --request-timeout=60s get --raw /readyz || return 1
    sleep 1
  done
}

# Step 4 of the page, with a kubeconfig made after the recovery.
e2e_survivor_recover() {
  local start
  rm -f "$KUBECONFIG"
  if ! e2e_broken "$E2E_STAGE:recover"; then
    e2e_runbook 'folder="$(autark8s cluster runtime-folder small)" &&
  snapshot="$folder/'"$Q_SNAPSHOT"'" &&
  talosctl -n '"$S_IP"' bootstrap --recover-from="${snapshot:?set it to the file of step 1}"'
  fi
  e2e_wait 180 e2e_survivor_etcd_healthy || e2e_fail recover "etcd is not Running and healthy within 3 minutes ($(e2e_etcd_shown "$S_IP"))"
  e2e_runbook "talosctl -n $S_IP service etcd"
  e2e_runbook "talosctl -n $S_IP etcd members"
  [[ $(e2e_quorum_members "$S_IP") =~ ^$S_RUNNING\ [0-9a-f]+\ false$ ]] || e2e_fail recover "$S_RUNNING must be the only member after the recovery"
  e2e_runbook 'eval "$(autark8s cluster kubeconfig small)"'
  [[ -s $KUBECONFIG ]] || e2e_fail recover "cluster kubeconfig did not make the kubeconfig the run uses"
  start=$SECONDS
  e2e_wait 300 e2e_survivor_api && ((SECONDS - start <= 300)) || e2e_fail recover "the API does not answer within 5 minutes of the recovery"
  e2e_say "finding: the API had answered five times $((SECONDS - start)) s after its kubeconfig"
  e2e_runbook "kubectl get --raw /readyz"
}

# The worker's kubelet takes an exec: right after the recovery one can fail while the API already answers. It says how long that took.
e2e_survivor_exec() {
  local start=$SECONDS
  until kubectl --request-timeout=60s -n default exec "$L_CLAIM" -- true; do
    ((SECONDS - start < 120)) || e2e_fail exec "the worker takes no exec within 2 minutes of the recovery"
    sleep 1
  done
  ((SECONDS - start <= 120)) || e2e_fail exec "the worker takes no exec within 2 minutes of the recovery"
  e2e_say "finding: the worker took an exec $((SECONDS - start)) s after the API answered"
}

# What the survivor held is there.
e2e_judge_survivor_state() {
  kubectl --request-timeout=30s -n default get configmap "$S_OBJECT" || e2e_fail object "$S_OBJECT, made just before the loss, is not there"
  [[ $(kubectl --request-timeout=30s -n default get secret "$S_SECRET" -o jsonpath='{.data.value}' | base64 -d) == "$S_SECRET_VALUE" ]] \
    || e2e_fail secret "the Secret made before the loss is missing or has another value"
}

# The pod on the worker wrote the time each second, from before the loss until now. --break gap pauses the worker for half a minute.
e2e_judge_survivor_gap() {
  local now stops
  if e2e_broken survivor:gap; then
    e2e_select_host small-host-2
    e2e_host_ssh "virsh suspend small-worker-1 && sleep 30 && virsh resume small-worker-1"
    e2e_wait 120 kubectl --request-timeout=20s -n default logs "$S_CLOCK" --tail=1 || e2e_fail gap "the worker does not answer after its pause"
  fi
  now=$(date +%s)
  kubectl --request-timeout=60s -n default logs "$S_CLOCK" >"$E2E_WORK/ticks" || e2e_fail gap "the pod's log cannot be read"
  stops=$(e2e_survivor_gap "$(<"$E2E_WORK/survivor-loss")" "$now" <"$E2E_WORK/ticks")
  e2e_say "finding: the pod on the worker wrote $(wc -l <"$E2E_WORK/ticks") times in $((now - $(<"$E2E_WORK/survivor-loss"))) s since the loss"
  [[ -z $stops ]] || e2e_fail gap "the pod on the worker stood still: $(tr '\n' ';' <<<"$stops")"
}

# The sync that makes the lost ones again. Before it, a plan that replaces talos_cluster and one that replaces a system disk are refused, and not applied.
e2e_survivor_sync() {
  local pairs stops
  mapfile -t pairs < <(e2e_survivor_pairs)
  e2e_adopter autark8s cluster tofu small -- taint "$S_TALOS"
  e2e_survivor_dry tainted
  e2e_survivor_stops tainted "$S_TALOS"
  e2e_broken survivor:plan || e2e_adopter autark8s cluster tofu small -- untaint "$S_TALOS"
  e2e_survivor_dry lost
  stops=$(e2e_survivor_plan_refused "$E2E_WORK/sync-lost.log.plain" "${pairs[@]}")
  [[ -z $stops ]] || e2e_fail plan "the page answers no to this plan: $(tr '\n' ';' <<<"$stops")"
  sed "s/\(\"${S_LOST[0]}\".*system_controlplane\[0\]\) will be created/\1 must be replaced/" "$E2E_WORK/sync-lost.log.plain" >"$E2E_WORK/sync-disk.log.plain"
  e2e_survivor_stops disk 'system_controlplane[0] must be replaced'
  e2e_runbook "autark8s cluster sync small --apply" || e2e_fail sync "the apply failed, and the page stops here"
  date +%s >"$E2E_WORK/survivor-applied"
}

# etcd's members are the topology's control planes, and all of them vote. A new one is a learner at first.
e2e_survivor_voters() {
  [[ $(e2e_quorum_members "$S_IP" | awk '{ print $1, $3 }') == "$(printf '%s false\n' "${S_CPS[@]}")" ]]
}

# Step 5 of the page, item 1, within its 10 minutes. --break etcd pauses a new control plane before the members are asked.
e2e_judge_survivor_etcd() {
  local left
  if e2e_broken survivor:etcd; then
    e2e_select_host "${S_LOST_HOSTS[1]}"
    e2e_host_ssh virsh suspend "${S_LOST[1]}"
  fi
  left=$((600 - $(date +%s) + $(<"$E2E_WORK/survivor-applied")))
  e2e_wait "$left" e2e_quorum_one_leader || e2e_fail etcd "the control planes ${S_CPS[*]} do not all answer and name one leader within 10 minutes of the sync"
  left=$((600 - $(date +%s) + $(<"$E2E_WORK/survivor-applied")))
  e2e_wait "$left" e2e_survivor_voters || e2e_fail etcd "etcd must have exactly the voting members ${S_CPS[*]} within 10 minutes: $(e2e_quorum_members "$S_IP")"
  left=$((600 - $(date +%s) + $(<"$E2E_WORK/survivor-applied")))
  e2e_wait "$left" e2e_nodes_ready || e2e_fail etcd "a node is not Ready within 10 minutes of the sync"
  left=$((600 - $(date +%s) + $(<"$E2E_WORK/survivor-applied")))
  e2e_wait "$left" e2e_layers_ready || e2e_fail etcd "a Kustomization is not True within 10 minutes of the sync"
  e2e_say "finding: members, nodes and Kustomizations were whole $(($(date +%s) - $(<"$E2E_WORK/survivor-applied"))) s after the sync"
  e2e_runbook "talosctl -n $S_IP etcd members
talosctl -n $(IFS=, && echo "${Q_IPS[*]}") etcd status
kubectl get nodes
kubectl -n flux-system get kustomizations"
}

# Item 2: a new pod runs on the worker, whose kubelet and Cilium nobody restarted. --break pod pauses the worker.
e2e_judge_survivor_pod() {
  if e2e_broken survivor:pod; then
    e2e_select_host small-host-2
    e2e_host_ssh virsh suspend small-worker-1
  fi
  e2e_new_pod_starts small-worker-1 || e2e_fail pod "a new pod did not start on small-worker-1 within the page's time"
}

e2e_survivor_stage() {
  local step
  e2e_survivor_names
  export TALOSCONFIG
  TALOSCONFIG=$(e2e_adopter autark8s cluster talosconfig small)
  for step in before loss snapshot refuse gone wipe recover; do
    e2e_step "survivor-$step" "$E2E_WORK/survivor-$step.log" "e2e_survivor_$step"
  done
  e2e_step survivor-state "$E2E_WORK/survivor-state.log" e2e_judge_survivor_state
  e2e_step survivor-exec "$E2E_WORK/survivor-exec.log" e2e_survivor_exec
  e2e_step survivor-claim "$E2E_WORK/survivor-claim.log" e2e_judge_lost_claim
  e2e_step survivor-gap "$E2E_WORK/survivor-gap.log" e2e_judge_survivor_gap
  e2e_step survivor-sync "$E2E_WORK/survivor-sync.log" e2e_survivor_sync
  e2e_step survivor-etcd "$E2E_WORK/survivor-etcd.log" e2e_judge_survivor_etcd
  e2e_step survivor-pod "$E2E_WORK/survivor-pod.log" e2e_judge_survivor_pod
  e2e_step survivor-settled "$E2E_WORK/survivor-settled.log" e2e_judge_move_settled
  rg --no-filename 'finding:' "$E2E_WORK"/survivor-*.log >&2 || true
  e2e_say "survivor: every step passed"
}
