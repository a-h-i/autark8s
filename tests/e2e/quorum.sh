#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run after the cluster stage passes on the copy tests/e2e/three.sh made, with the first three hosts. It shuts off two of
# three control planes, the first by name among them, and starts them again by the commands of docs/troubleshooting/control-plane-vm-stopped.md.
# Then it shuts them off again, wipes and recovers the one that is left, and judges that the page's step 1 stops the reader both times.
# The snapshot holds the cluster's Secrets: it stays in the adopter's runtime folder, which goes with the run unless --keep.

e2e_quorum_names() {
  Q_KEEP=small-cp-2 Q_KEEP_IP=10.32.1.12
  Q_STOPPED=(small-cp-1 small-cp-3) Q_STOPPED_HOSTS=(small-host small-host-3)
  Q_IPS=(10.32.1.10 10.32.1.12 10.32.1.13) Q_OBJECT=e2e-quorum-before Q_SNAPSHOT=etcd-small-cp-2.snapshot
}

# "<hostname> <ID> <learner>" for each member etcd lists to the node at the address.
e2e_quorum_members() {
  e2e_adopter timeout 20 talosctl -n "$1" etcd members 2>/dev/null | awk 'NR > 1 && NF { print $3, $2, $NF }' | sort
}

# The leader's ID as each row of an `etcd status` on stdin gives it: the field four before LEARNER, since IN USE holds a space.
e2e_quorum_leaders() {
  awk 'NR > 1 { for (i = NF; i > 4; i--) if ($i == "true" || $i == "false") { print $(i - 4); break } }'
}

# e2e_quorum_whole <address>...: the `etcd status` on stdin has one row for each address and no other, all with one leader and nothing under ERRORS.
e2e_quorum_whole() {
  local status
  status=$(cat)
  [[ $(awk 'NR > 1 && NF { print $1 }' <<<"$status" | sort) == "$(printf '%s\n' "$@" | sort)" ]] || return 1
  [[ $(e2e_quorum_leaders <<<"$status" | sort -u) =~ ^[0-9a-f]{16}$ && ! ${BASH_REMATCH[0]} =~ ^0+$ ]] || return 1
  awk 'NR > 1 && NF { for (i = NF; i > 4; i--) if ($i == "true" || $i == "false") break; if (i != NF - 2) exit 1 }' <<<"$status"
}

# Every control plane answers the page's command, and all name the same leader, without an error.
e2e_quorum_one_leader() {
  e2e_adopter timeout 20 talosctl -n "$(IFS=, && echo "${Q_IPS[*]}")" etcd status 2>/dev/null | e2e_quorum_whole "${Q_IPS[@]}"
}

# e2e_quorum_verdict <vm> <service> <membership> <status> <members>: what step 1 of the page tells the reader, from the four outputs of a control plane that runs.
e2e_quorum_verdict() {
  local vm=$1 service=$2 membership=$3 status=$4 members=$5 leader
  if e2e_etcd_no_data "$service" "$membership"; then
    echo "stop: no data"
    return
  fi
  leader=$(e2e_quorum_leaders <<<"$status")
  if [[ $status == *"etcdserver: no leader"* ]]; then
    echo "ask: no leader"
  elif [[ $leader =~ ^[0-9a-f]{16}$ && ! $leader =~ ^0+$ ]] && awk 'NR == 1 { ok = $1 == "NODE" } NR > 1 && NF { n++ } END { exit !(ok && n) }' <<<"$members"; then
    if awk -v vm="$vm" 'NR > 1 && $3 == vm { found = 1 } END { exit !found }' <<<"$members"; then
      echo "go on: listed"
    else
      echo "stop: not listed"
    fi
  else
    echo "unknown"
  fi
}

# e2e_quorum_step1 <step> <address> <verdict> <vm>...: step 1 of the page, on this control plane that runs, leads the reader to the verdict for each VM.
e2e_quorum_step1() {
  local step=$1 ip=$2 want=$3 service membership status members got vm
  shift 3
  service=$(e2e_runbook "talosctl -n $ip service etcd" 2>&1 || true)
  membership=$(e2e_runbook "talosctl -n $ip get etcdmembershipstatus" 2>&1 || true)
  status=$(e2e_runbook "timeout 20 talosctl -n $ip etcd status" 2>&1 || true)
  members=$(e2e_runbook "timeout 20 talosctl -n $ip etcd members" 2>&1 || true)
  printf '%s\n' "$service" "$membership" "$status" "$members"
  for vm in "$@"; do
    got=$(e2e_quorum_verdict "$vm" "$(tail -n +2 <<<"$service")" "$(tail -n +2 <<<"$membership")" "$(tail -n +2 <<<"$status")" "$(tail -n +2 <<<"$members")")
    e2e_say "finding: step 1 on $ip for $vm: $got"
    [[ $got == "$want" ]] || e2e_fail "$step" "step 1 of the page on $ip must say '$want' for $vm, and says '$got'"
  done
}

e2e_quorum_no_leader() {
  e2e_adopter timeout 20 talosctl -n "$Q_KEEP_IP" etcd status 2>&1 | rg -q 'etcdserver: no leader'
}

e2e_quorum_before() {
  e2e_wait 120 e2e_quorum_one_leader || e2e_fail before "the three control planes must name one leader before the loss"
  e2e_quorum_members "$Q_KEEP_IP" >"$E2E_WORK/members.before"
  cat "$E2E_WORK/members.before"
  [[ $(awk '$3 == "false" { print $1 }' "$E2E_WORK/members.before" | paste -sd' ') == "small-cp-1 small-cp-2 small-cp-3" ]] || e2e_fail before "etcd must start with three voting members"
  kubectl --request-timeout=30s -n default create configmap "$Q_OBJECT" --from-literal=a=b
}

# e2e_quorum_off <index> <virsh command>: one control plane's VM is shut off and stays defined, with its disk.
e2e_quorum_off() {
  e2e_select_host "${Q_STOPPED_HOSTS[$1]}"
  e2e_host_ssh virsh "$2" "${Q_STOPPED[$1]}"
  e2e_wait 180 eval '[[ $(e2e_host_ssh virsh domstate "${Q_STOPPED['"$1"']}") == "shut off"* ]]' || e2e_fail loss "${Q_STOPPED[$1]} is not shut off"
}

# One is shut down cleanly while etcd keeps quorum, then the other is cut off.
e2e_quorum_loss() {
  e2e_quorum_off 0 shutdown
  e2e_wait 60 eval '[[ $(e2e_adopter timeout 20 talosctl -n "$Q_KEEP_IP" etcd status | e2e_quorum_leaders) =~ [1-9a-f] ]]' || e2e_fail loss "with one stopped, etcd must still name a leader"
  e2e_quorum_step1 loss "$Q_KEEP_IP" "go on: listed" "${Q_STOPPED[0]}"
  e2e_quorum_step1 loss "${Q_IPS[2]}" "go on: listed" "${Q_STOPPED[0]}"
  e2e_broken quorum:loss || e2e_quorum_off 1 destroy
  e2e_wait 120 e2e_quorum_no_leader || e2e_fail loss "with two stopped, $Q_KEEP must say that there is no leader"
  e2e_quorum_step1 loss "$Q_KEEP_IP" "ask: no leader" "${Q_STOPPED[@]}"
}

# The restore page's snapshot of the control plane that is left, into a folder that has none.
e2e_quorum_snapshot() {
  local file out before after
  file=$(e2e_adopter autark8s cluster runtime-folder small)/$Q_SNAPSHOT
  [[ ! -e $file ]] || e2e_fail snapshot "$file is there before the snapshot"
  before=$(e2e_adopter talosctl -n "$Q_KEEP_IP" etcd status | tail -n +2)
  if ! e2e_broken quorum:snapshot; then
    out=$(e2e_runbook 'folder="$(autark8s cluster runtime-folder small)" &&
  timeout 60 talosctl -n '"$Q_KEEP_IP"' etcd snapshot "$folder/'"$Q_SNAPSHOT"'"' 2>&1) || e2e_fail snapshot "no snapshot without a leader: $(tail -n 2 <<<"$out")"
    echo "$out"
    [[ $out =~ hash\ [0-9a-f]+,\ revision\ [1-9][0-9]*,\ total\ keys\ [1-9] ]] || e2e_fail snapshot "the command printed no hash, revision and key count"
  fi
  [[ -s $file ]] || e2e_fail snapshot "there is no snapshot in the runtime folder"
  after=$(e2e_adopter talosctl -n "$Q_KEEP_IP" etcd status | tail -n +2)
  [[ $(e2e_quorum_raft <<<"$before") == "$(e2e_quorum_raft <<<"$after")" ]] || e2e_fail snapshot "the snapshot changed etcd: $before, then $after"
}

# "<member> <raft index>" of an `etcd status` row on stdin.
e2e_quorum_raft() {
  awk '{ for (i = NF; i > 3; i--) if ($i == "true" || $i == "false") { print $2, $(i - 3); break } }'
}

# Step 2 of the page, and the commands of both recovery pages, on the stopped VMs.
e2e_quorum_look() {
  local i vm host out want
  for i in 0 1; do
    vm=${Q_STOPPED[i]} host=${Q_STOPPED_HOSTS[i]}
    e2e_step1_finds look "$vm" "$host VM shut off" "$host volume $vm-config.iso" "$host volume $vm-system"
    e2e_select_host "$host"
    want=(reason=shutdown reason=destroyed)
    out=$(e2e_runbook "ssh root@$E2E_HOST_ADDRESS \"grep -a 'shutting down' /var/log/libvirt/qemu/$vm.log | tail -n 1\"")
    echo "$out"
    [[ $out == *"shutting down, ${want[i]}"* ]] || e2e_fail look "the log of $vm must end with ${want[i]}"
  done
}

e2e_quorum_start() {
  local i out
  for i in 0 1; do
    if [[ $i == 1 ]] && e2e_broken quorum:start; then continue; fi
    e2e_select_host "${Q_STOPPED_HOSTS[i]}"
    e2e_runbook "ssh root@$E2E_HOST_ADDRESS virsh start ${Q_STOPPED[i]}"
  done
  e2e_wait 420 e2e_quorum_one_leader || e2e_fail start "the three control planes do not all answer and name one leader without an error within 7 minutes"
  out=$(e2e_runbook "talosctl -n $(IFS=, && echo "${Q_IPS[*]}") etcd status")
  echo "$out"
  tail -n +2 <<<"$out" | e2e_quorum_whole "${Q_IPS[@]}" || e2e_fail start "the page's status must show the three control planes with one leader and no error"
  e2e_runbook "talosctl -n $Q_KEEP_IP etcd members"
  e2e_quorum_members "$Q_KEEP_IP" | diff "$E2E_WORK/members.before" - || e2e_fail start "the members are not the three of before the loss, by name and ID"
  e2e_wait 300 kubectl --request-timeout=20s -n default get configmap "$Q_OBJECT" || e2e_fail start "the object made just before the loss is not there"
  e2e_wait 300 e2e_nodes_ready || e2e_fail start "a node is not Ready within 5 minutes"
}

# The two are shut off again, and the one that is left is wiped as the restore page does: etcd waits, and the page stops the reader.
e2e_quorum_begun() {
  e2e_quorum_off 0 destroy
  e2e_quorum_off 1 destroy
  e2e_wait 120 e2e_quorum_no_leader || e2e_fail begun "with two stopped again, $Q_KEEP must say that there is no leader"
  if ! e2e_broken quorum:begun; then
    e2e_runbook "talosctl -n $Q_KEEP_IP reset --graceful=false --reboot --system-labels-to-wipe=EPHEMERAL"
    e2e_wait 300 e2e_etcd_waits "$Q_KEEP_IP" || e2e_fail begun "etcd must wait without data after the wipe"
  fi
  e2e_quorum_step1 begun "$Q_KEEP_IP" "stop: no data" "${Q_STOPPED[@]}"
}

# The one that is left is recovered from its snapshot and leads alone: the page stops the reader, and both old VMs are still off.
e2e_quorum_alone() {
  local i
  if ! e2e_broken quorum:alone; then
    e2e_runbook 'folder="$(autark8s cluster runtime-folder small)" &&
  talosctl -n '"$Q_KEEP_IP"' bootstrap --recover-from="$folder/'"$Q_SNAPSHOT"'"'
    e2e_wait 300 eval '[[ $(e2e_quorum_members "$Q_KEEP_IP") == "$Q_KEEP "*" false" ]]' || e2e_fail alone "$Q_KEEP must be the only member after the recovery"
  fi
  e2e_quorum_step1 alone "$Q_KEEP_IP" "stop: not listed" "${Q_STOPPED[@]}"
  for i in 0 1; do
    e2e_select_host "${Q_STOPPED_HOSTS[i]}"
    [[ $(e2e_host_ssh virsh domstate "${Q_STOPPED[i]}") == "shut off"* ]] || e2e_fail alone "${Q_STOPPED[i]} runs, and nothing may have started it"
  done
}

e2e_quorum_stage() {
  local step
  e2e_quorum_names
  export TALOSCONFIG
  TALOSCONFIG=$(e2e_adopter autark8s cluster talosconfig small)
  for step in before loss snapshot look start begun alone; do
    e2e_step "quorum-$step" "$E2E_WORK/quorum-$step.log" "e2e_quorum_$step"
  done
  rg --no-filename 'finding:' "$E2E_WORK"/quorum-*.log >&2 || true
  e2e_say "quorum: every step passed"
}
