#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run for the upgrade stage, after three.sh. The copy's cluster is built at E2E_BUILT, taken to
# E2E_FROM by `autark8s cluster sync`, which upgrades first, then to E2E_TO with `autark8s cluster upgrade`, and every
# judgement reads what the nodes and the API server's pods run.

E2E_BUILT=v1.36.8
E2E_FROM=v1.37.3
E2E_TO=v1.37.4

# The nodes of the cluster.
E2E_UPGRADE_CPS=(small-cp-1 small-cp-2 small-cp-3)
E2E_UPGRADE_NODES=("${E2E_UPGRADE_CPS[@]}" small-worker-1)

e2e_upgrade_from() {
  V=$E2E_BUILT yq -i '.kubernetes_version = strenv(V)' "$E2E_PROJECT/topology/clusters/small.yaml"
  git -C "$E2E_PROJECT" add -A
}

# e2e_upgrade_expected <version>: the lines e2e_upgrade_versions prints when everything runs that version.
e2e_upgrade_expected() {
  local node component
  {
    for node in "${E2E_UPGRADE_NODES[@]}"; do
      echo "$node kubelet $1"
    done
    for node in "${E2E_UPGRADE_CPS[@]}"; do
      for component in kube-apiserver kube-controller-manager kube-scheduler; do
        echo "$node $component $1"
      done
    done
  } | sort
}

# "<node> <component> <version>" for each node's kubelet and each control plane's static pod, from two lists of the API's.
e2e_upgrade_lines() {
  local nodes=$1 pods=$2
  {
    jq -r '.items[] | "\(.metadata.name) kubelet \(.status.nodeInfo.kubeletVersion)"' <<<"$nodes"
    jq -r '.items[] | select(any(.metadata.ownerReferences[]?; .kind == "Node")) |
      "\(.spec.nodeName) \(.spec.containers[0].name) \(.spec.containers[0].image | split(":") | last)"' <<<"$pods"
  } | sort
}

e2e_upgrade_versions() {
  local nodes pods
  nodes=$(kubectl --request-timeout=30s get nodes -o json) || return 1
  pods=$(kubectl --request-timeout=30s -n kube-system get pods -o json) || return 1
  e2e_upgrade_lines "$nodes" "$pods"
}

e2e_upgrade_at() {
  [[ $(e2e_upgrade_versions) == "$(e2e_upgrade_expected "$1")" ]]
}

# e2e_upgrade_run_at <step> <version>: everything runs that version within 3 minutes.
e2e_upgrade_run_at() {
  e2e_wait 180 e2e_upgrade_at "$2" || {
    e2e_upgrade_versions || true
    e2e_fail "$1" "every kubelet, API server, controller manager and scheduler must run $2"
  }
}

# One line for each component that runs: a static pod's container and its restarts, and each node's kubelet process.
e2e_upgrade_instances() {
  local node address pids
  kubectl --request-timeout=30s -n kube-system get pods -o json | jq -er '.items[] | select(any(.metadata.ownerReferences[]?; .kind == "Node")) |
    "\(.metadata.name) \(.status.containerStatuses[0].containerID) \(.status.containerStatuses[0].restartCount)"' | sort || return 1
  for node in "${E2E_UPGRADE_NODES[@]}"; do
    address=$(e2e_node_address "$node") || return 1
    pids=$(e2e_adopter talosctl -n "$address" service kubelet) || return 1
    # The events come newest first, so the first start names the process that runs.
    pids=$(sed -n 's/.*Started task kubelet (PID \([0-9]*\)).*/\1/p' <<<"$pids" | head -n 1)
    [[ $pids =~ ^[0-9]+$ ]] || return 1
    echo "$node kubelet $pids"
  done
}

# e2e_upgrade_kept <step> <before>: no component restarted since <before> was read.
e2e_upgrade_kept() {
  local now
  now=$(e2e_upgrade_instances) || e2e_fail "$1" "the running components could not be read"
  diff <(echo "$2") <(echo "$now") || e2e_fail "$1" "no Kubernetes component may restart"
}

# e2e_upgrade_unready <pods as JSON>: the static pods that are not Ready.
e2e_upgrade_unready() {
  jq -r '.items[] | select(any(.metadata.ownerReferences[]?; .kind == "Node")) |
    select(any(.status.conditions[]?; .type == "Ready" and .status == "True") | not) | .metadata.name' <<<"$1"
}

# Every static pod is Ready, and no component restarted within a minute.
e2e_upgrade_rests() {
  local before after pods
  before=$(e2e_upgrade_instances) || return 1
  sleep 60
  pods=$(kubectl --request-timeout=30s -n kube-system get pods -o json) || return 1
  [[ -z $(e2e_upgrade_unready "$pods") ]] || return 1
  after=$(e2e_upgrade_instances) || return 1
  [[ $before == "$after" ]]
}

# e2e_upgrade_listed <output> <from> <to>: what the list of a sync that upgrades every node and changes its config lacks, or has too much.
e2e_upgrade_listed() {
  local line
  for line in " 1. etcd snapshot, saved encrypted in the current folder" "      create small-<time>.snap.zst.age" " 2. Kubernetes $2 -> $3, one component and one node at a time    after 1" \
    "      change the config of small-cp-1, small-cp-2, small-cp-3 and small-worker-1" \
    "What needs a step that fails is held, and the rest goes on."; do
    grep -qxF -- "$line" <<<"$1" || echo "missing: $line"
  done
  ! grep -qE '^ > update |^Plan: |will be updated in-place' <<<"$1" || echo "it shows what a tool prints"
}

e2e_upgrade_restart_a_kubelet() {
  e2e_adopter talosctl -n "$(e2e_node_address small-worker-1)" service kubelet restart
  e2e_wait 180 e2e_nodes_ready
}

# The sysctl that the patch of the first sync sets, as each node has it.
e2e_upgrade_watches() {
  local node address value
  for node in "${E2E_UPGRADE_NODES[@]}"; do
    address=$(e2e_node_address "$node") || return 1
    value=$(e2e_adopter talosctl -n "$address" read /proc/sys/fs/inotify/max_user_watches) || return 1
    echo "$node $value"
  done
}

# e2e_upgrade_patched <yes|no>: the patch of the first sync is on every node, or on none.
e2e_upgrade_patched() {
  local read set
  read=$(e2e_upgrade_watches) || return 1
  set=$(grep -c ' 1234567$' <<<"$read" || true)
  if [[ $1 == yes ]]; then ((set == ${#E2E_UPGRADE_NODES[@]})); else ((set == 0)); fi
}

# A sync without --apply, with a patch of every node and the file a minor ahead, lists the upgrade and the patch.
e2e_judge_upgrade_preview() {
  local before out faults args=()
  before=$(e2e_upgrade_instances) || e2e_fail preview "the running components could not be read"
  V=$E2E_FROM yq -i '.kubernetes_version = strenv(V)' "$E2E_PROJECT/topology/clusters/small.yaml"
  printf 'machine:\n  sysctls:\n    fs.inotify.max_user_watches: "1234567"\n' >"$E2E_PROJECT/talos/small/patches/all/e2e-first.yaml"
  if e2e_broken upgrade:preview; then
    args=(--apply)
  fi
  out=$(e2e_adopter autark8s cluster sync small "${args[@]}" 2>&1) || {
    echo "$out"
    e2e_fail preview "the sync failed"
  }
  echo "$out"
  faults=$(e2e_upgrade_listed "$out" "$E2E_BUILT" "$E2E_FROM")
  [[ -z $faults ]] || e2e_fail preview "the list is not that of an upgrade and a patch: $faults"
  grep -qF "dry run: nothing changed: small still runs Kubernetes $E2E_BUILT; pass --apply to make the change" <<<"$out" \
    || e2e_fail preview "it must say that nothing changed"
  e2e_upgrade_run_at preview "$E2E_BUILT"
  e2e_upgrade_kept preview "$before"
  e2e_upgrade_patched no || e2e_fail preview "the patch must not be applied"
}

# e2e_upgrade_traced <step> <trace> <pattern>...: only its owner can read the trace, and the patterns match lines of it in this order.
e2e_upgrade_traced() {
  local step=$1 trace=$2 pattern from=1 at
  shift 2
  [[ -n $(find "$trace" -perm 600) ]] || e2e_fail "$step" "only its owner may read the trace"
  for pattern in "$@"; do
    at=$(tail -n "+$from" "$trace" | grep -nEm 1 -- "$pattern" | cut -d: -f1) || true
    [[ -n $at ]] || e2e_fail "$step" "the trace has no line, after line $((from - 1)), with: $pattern"
    from=$((from + at))
  done
}

e2e_judge_upgrade_cutoff() {
  local log=$E2E_WORK/cutoff.log trace=$E2E_WORK/cutoff.trace first
  e2e_upgrade_interrupt cutoff "$log" command sync --trace "$trace"
  first=$(e2e_node_address small-cp-1)
  grep -qE "^  small-cp-1 \($first\): kube-apiserver" "$log" || e2e_fail cutoff "it must list what is done on each node"
  grep -qF "the upgrade carries on from there once " "$log" || e2e_fail cutoff "it must say when the upgrade can carry on"
  e2e_upgrade_ended cutoff "$log" " 1. done          etcd snapshot, saved encrypted in the current folder" " 2. FAILED        Kubernetes $E2E_BUILT -> $E2E_FROM, one component and one node at a time" " 3. not started   Machines" \
    "To go on: run \`autark8s cluster upgrade small\`, then \`autark8s cluster sync small\`. The sync lists only what is left."
  [[ $(e2e_upgrade_versions | grep -c "kubelet $E2E_BUILT") == 4 ]] || e2e_fail cutoff "the interrupt must come before the kubelets"
  e2e_upgrade_patched no || e2e_fail cutoff "the patch must not be applied"
  e2e_upgrade_traced cutoff "$trace" ' read:$' "runs kubelet $E2E_BUILT" ' plan:$' ' step kubernetes: running$' ": talosctl .*upgrade-k8s .*--to $E2E_FROM\$" \
    ' ended: (signal|exit status [1-9])' ' step kubernetes: failed: ' ' step vms: not started' ' sync ended: '
}

# e2e_upgrade_ended <step> <log> <line>...: the log has each line.
e2e_upgrade_ended() {
  local step=$1 log=$2 line
  shift 2
  for line in "$@"; do
    grep -qxF -- "$line" "$log" || e2e_fail "$step" "the end must say: $line"
  done
}

# An upgrade whose talosctl dies, with a file to write: the file is written after it, and the machines are held.
e2e_judge_upgrade_failed() {
  local log=$E2E_WORK/failed.log trace=$E2E_WORK/failed.trace file=$E2E_PROJECT/kubernetes/small/cluster-vars.yaml rendered
  rendered=$(<"$file")
  echo '# e2e: a stale line' >>"$file"
  e2e_upgrade_interrupt failed "$log" talosctl sync --trace "$trace"
  e2e_upgrade_ended failed "$log" "small: 2 of 4 changes done" " 1. done     etcd snapshot, saved encrypted in the current folder" " 2. FAILED   Kubernetes $E2E_BUILT -> $E2E_FROM, one component and one node at a time" \
    " 3. done     Files: 1 written" " 4. held     Machines, by 2" \
    "Commit the files, and push them once the machines are made: Flux applies what is pushed." \
    "To go on: fix what failed, then run \`autark8s cluster upgrade small\`, then \`autark8s cluster sync small\`. The sync lists only what is left."
  [[ $(<"$file") == "$rendered" ]] || e2e_fail failed "the file must be written"
  [[ $(e2e_upgrade_versions | grep -c "kubelet $E2E_BUILT") == 4 ]] || e2e_fail failed "the upgrade must fail before the kubelets"
  e2e_upgrade_patched no || e2e_fail failed "the patch must not be applied"
  e2e_upgrade_traced failed "$trace" ' plan:$' ' step kubernetes: running$' ": talosctl .*upgrade-k8s .*--to $E2E_FROM\$" ' step kubernetes: failed: ' \
    ' step files: running$' ' step files: done$' ' step vms: held$' ' sync ended: '
}

e2e_judge_upgrade_carried() {
  local out trace=$E2E_WORK/carried.trace
  if ! e2e_broken upgrade:carried; then
    out=$(e2e_adopter autark8s cluster sync small --apply --trace "$trace" 2>&1) || {
      echo "$out"
      e2e_fail carried "the next sync failed"
    }
    echo "$out"
    grep -qF "upgraded small to Kubernetes $E2E_FROM: now the plan's changes" <<<"$out" \
      || e2e_fail carried "it must say that the upgrade is done and the plan follows"
  fi
  e2e_upgrade_run_at carried "$E2E_FROM"
  e2e_upgrade_patched yes || e2e_fail carried "the patch must be on every node"
  e2e_upgrade_traced carried "$trace" ' read:$' "runs kubelet $E2E_BUILT" ' plan:$' ": talosctl .*upgrade-k8s .*--to $E2E_FROM\$" \
    ' worked out after the upgrade, not read again:$' "runs kubelet $E2E_FROM" ' step kubernetes: done$' ': tofu .* apply ' ' step vms: done$' ' sync ended well$'
}

# A bump alone within a minor, without --apply: the sync lists the upgrade it would run, and with --verbose shows each component's change.
# The patch of the step before restarts the control planes, so this one starts once they rest.
e2e_judge_upgrade_sync() {
  local before out faults
  e2e_wait 900 e2e_upgrade_rests || e2e_fail sync "the control planes do not come to rest after the step before"
  before=$(e2e_upgrade_instances) || e2e_fail sync "the running components could not be read"
  V=$E2E_TO yq -i '.kubernetes_version = strenv(V)' "$E2E_PROJECT/topology/clusters/small.yaml"
  out=$(e2e_adopter autark8s cluster sync small 2>&1) || {
    echo "$out"
    e2e_fail sync "the sync failed"
  }
  echo "$out"
  if e2e_broken upgrade:sync; then
    e2e_upgrade_restart_a_kubelet
  fi
  faults=$(e2e_upgrade_listed "$out" "$E2E_FROM" "$E2E_TO")
  [[ -z $faults ]] || e2e_fail sync "the list is not that of an upgrade: $faults"
  out=$(e2e_adopter autark8s cluster sync small --verbose 2>&1) || {
    echo "$out"
    e2e_fail sync "the sync with --verbose failed"
  }
  echo "$out"
  grep -qF " 2. Kubernetes $E2E_FROM -> $E2E_TO, one component and one node at a time    after 1" <<<"$out" || e2e_fail sync "with --verbose it must list the upgrade too"
  e2e_upgrade_changes "$out" || e2e_fail sync "the dry run must show each component's change on each node"
  sleep 60
  e2e_upgrade_run_at sync "$E2E_FROM"
  e2e_upgrade_kept sync "$before"
}

# A patch that changes every node's machine config.
e2e_upgrade_patch() {
  printf 'machine:\n  sysctls:\n    vm.max_map_count: "262144"\n' >"$E2E_PROJECT/talos/small/patches/all/e2e-skew.yaml"
}

# Every sync here is a dry run, so a guard that lets one through changes nothing.
e2e_judge_upgrade_skew() {
  local before out status=0 cluster=$E2E_PROJECT/topology/clusters/small.yaml moved
  before=$(e2e_upgrade_instances) || e2e_fail skew "the running components could not be read"
  if ! e2e_broken upgrade:skew; then
    e2e_upgrade_patch
  fi
  out=$(e2e_adopter autark8s cluster sync small 2>&1) || {
    echo "$out"
    e2e_fail skew "a change within a minor must not be refused"
  }
  echo "$out"
  moved="this plan also moves small-cp-1, small-cp-2, small-cp-3 and small-worker-1 from Kubernetes $E2E_FROM to $E2E_TO, all at once"
  grep -qF "$moved" <<<"$out" || e2e_fail skew "it must say which nodes the plan moves to the file's version"

  V=v1.36.8 yq -i '.kubernetes_version = strenv(V)' "$cluster"
  out=$(e2e_adopter autark8s cluster sync small 2>&1) || status=$?
  rm "$E2E_PROJECT/talos/small/patches/all/e2e-skew.yaml"
  echo "$out"
  ((status == 1)) || e2e_fail skew "a change across a minor must be refused"
  grep -qF "small runs Kubernetes $E2E_FROM and its file says v1.36.8, another minor." <<<"$out" \
    || e2e_fail skew "the refusal must name what the nodes run"

  status=0
  out=$(e2e_adopter autark8s cluster sync small 2>&1) || status=$?
  V=$E2E_TO yq -i '.kubernetes_version = strenv(V)' "$cluster"
  echo "$out"
  ((status == 1)) || e2e_fail skew "a version behind the nodes with nothing else changed must be refused"
  grep -qF "small runs Kubernetes $E2E_FROM and its file says v1.36.8. This plan changes no node, so it would not take them back." <<<"$out" \
    || e2e_fail skew "the refusal must say that the plan takes no node back"
  grep -qF "set kubernetes_version to $E2E_FROM (the newest the nodes run), then sync again." <<<"$out" \
    || e2e_fail skew "the refusal must name the way on"
  e2e_upgrade_run_at skew "$E2E_FROM"
  e2e_upgrade_kept skew "$before"
}

# e2e_upgrade_changes <output>: the dry run names each component's change on each node, and nothing else.
e2e_upgrade_changes() {
  local from=${E2E_FROM#v} to=${E2E_TO#v} component expected=''
  for component in kube-apiserver kube-controller-manager kube-scheduler; do
    expected+=$(printf ' > update %s: %s -> %s\n' "$component" "$from" "$to" "$component" "$from" "$to" "$component" "$from" "$to")$'\n'
  done
  expected+=$(printf ' > update kubelet: %s -> %s\n' "$from" "$to" "$from" "$to" "$from" "$to" "$from" "$to")
  [[ $(grep '^ > update ' <<<"$1" | sort) == "$(sort <<<"$expected")" ]]
}

e2e_judge_upgrade_dryrun() {
  local out args=()
  if e2e_broken upgrade:dryrun; then
    args=(--apply)
  fi
  out=$(e2e_adopter autark8s cluster upgrade small "${args[@]}" 2>&1) || {
    echo "$out"
    e2e_fail dryrun "the dry run failed"
  }
  echo "$out"
  e2e_upgrade_run_at dryrun "$E2E_FROM"
  e2e_upgrade_changes "$out" || e2e_fail dryrun "the dry run must show each component's change on each node"
  grep -qF "dry run: small's Kubernetes version is unchanged; pass --apply to make the change" <<<"$out" \
    || e2e_fail dryrun "it must say that the version is unchanged and name --apply"
}

# e2e_upgrade_interrupt <step> <log> <command|talosctl> <sync|upgrade>: interrupts the CLI that runs the upgrade, or kills the talosctl it
# started. Both have ended afterwards.
e2e_upgrade_interrupt() {
  local step=$1 log=$2 stopped=$3 command=$4 pid child status=0 want=130 first
  shift 4
  first=$(e2e_node_address small-cp-1)
  # The script itself, not e2e_adopter: it execs, so $! is the command that the signal is for.
  "$E2E_ADOPTER" autark8s cluster "$command" small --apply "$@" >"$log" 2>&1 &
  pid=$!
  e2e_wait 900 grep -qF "< \"$first\": successfully updated" "$log" || {
    cat "$log"
    kill "$pid" 2>/dev/null || true
    e2e_fail "$step" "the first API server was not updated within 15 minutes"
  }
  child=$(pgrep -P "$pid" -x talosctl) || {
    cat "$log"
    e2e_fail "$step" "the command has no talosctl to stop"
  }
  [[ $stopped == command ]] || want=1
  if ! e2e_broken "upgrade:$step"; then
    if [[ $stopped == command ]]; then kill -INT "$pid"; else kill -KILL "$child"; fi
  fi
  wait "$pid" || status=$?
  cat "$log"
  ((status == want)) || e2e_fail "$step" "it must exit $want, not $status"
  ! kill -0 "$child" 2>/dev/null || e2e_fail "$step" "talosctl $child still runs"
}

e2e_judge_upgrade_interrupt() {
  local log=$E2E_WORK/interrupted.log first
  e2e_upgrade_interrupt interrupt "$log" command upgrade
  first=$(e2e_node_address small-cp-1)
  grep -qE "^  small-cp-1 \($first\): kube-apiserver" "$log" || e2e_fail interrupt "it must list what is done on each node"
  grep -qF 'run `autark8s cluster upgrade small` again: it carries on from there once ' "$log" \
    || e2e_fail interrupt "it must say that running it again carries on"
  [[ $(e2e_upgrade_versions | grep -c "kubelet $E2E_FROM") == 4 ]] || e2e_fail interrupt "the interrupt must come before the kubelets"
}

e2e_judge_upgrade_resume() {
  local out
  if ! e2e_broken upgrade:resume; then
    out=$(e2e_adopter autark8s cluster upgrade small --apply 2>&1) || {
      echo "$out"
      e2e_fail resume "the second run failed"
    }
    echo "$out"
    [[ $(tail -n 2 <<<"$out") == "all 4 nodes of small are Ready on Kubernetes $E2E_TO
upgraded small to Kubernetes $E2E_TO: run \`autark8s cluster sync small\` next" ]] \
      || e2e_fail resume "its last lines must confirm the nodes and name the sync"
  fi
  e2e_upgrade_run_at resume "$E2E_TO"
}

e2e_judge_upgrade_again() {
  local before out
  before=$(e2e_upgrade_instances) || e2e_fail again "the running components could not be read"
  if e2e_broken upgrade:again; then
    V=$E2E_FROM yq -i '.kubernetes_version = strenv(V)' "$E2E_PROJECT/topology/clusters/small.yaml"
  fi
  out=$(e2e_adopter autark8s cluster upgrade small --apply 2>&1) || {
    echo "$out"
    e2e_fail again "a run with nothing left to do failed"
  }
  echo "$out"
  ! grep -q '^ > update ' <<<"$out" || e2e_fail again "a cluster on the file's version has nothing to update"
  sleep 60
  e2e_upgrade_kept again "$before"
}

# A sync after the upgrade writes the version to the config ISOs and restarts nothing; the one after it changes nothing.
e2e_judge_upgrade_settled() {
  local before out
  before=$(e2e_upgrade_instances) || e2e_fail settled "the running components could not be read"
  e2e_adopter autark8s cluster sync small --apply
  e2e_upgrade_kept settled "$before"
  if e2e_broken upgrade:settled; then
    yq -i '.node_pools.worker.nodes.small-worker-1.vcpu += 1' "$E2E_PROJECT/topology/clusters/small.yaml"
  fi
  out=$(e2e_adopter autark8s cluster sync small 2>&1) || {
    echo "$out"
    e2e_fail settled "sync failed"
  }
  echo "$out"
  grep -qF 'small matches its topology: nothing changed' <<<"$out" || e2e_fail settled "a sync after the upgrade must change nothing"
}

e2e_upgrade_stage() {
  local step
  export TALOSCONFIG
  TALOSCONFIG=$(e2e_adopter autark8s cluster talosconfig small)
  for step in preview cutoff failed carried sync skew dryrun interrupt resume again settled; do
    e2e_step "upgrade-$step" "$E2E_WORK/upgrade-$step.log" "e2e_judge_upgrade_$step"
  done
  e2e_say "upgrade: every step passed"
}
