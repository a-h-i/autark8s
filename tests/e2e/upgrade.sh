#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run for the upgrade stage, after three.sh. The copy's cluster is built at E2E_FROM, then upgraded to
# E2E_TO with `autark8s cluster upgrade`, and every judgement reads what the nodes and the API server's pods run.

E2E_FROM=v1.37.3
E2E_TO=v1.37.4

# The nodes and their addresses, as the copy's cluster file states them.
E2E_UPGRADE_CPS=(small-cp-1 small-cp-2 small-cp-3)
E2E_UPGRADE_NODES=("${E2E_UPGRADE_CPS[@]}" small-worker-1)

# What sync says of the gap between E2E_FROM on the nodes and E2E_TO in the file.
E2E_UPGRADE_DIFFERS="small runs Kubernetes $E2E_FROM and its file says $E2E_TO"
E2E_UPGRADE_WAYS="\`autark8s cluster upgrade small\` to bring the cluster to the file's version, or, where every node runs the same version, set kubernetes_version to it"
E2E_UPGRADE_LINE="$E2E_UPGRADE_DIFFERS, and a sync does not change what it runs. Run $E2E_UPGRADE_WAYS"

# A change of every node's machine config, and the file in /proc that shows it.
E2E_UPGRADE_PATCH=talos/small/patches/all/e2e-sysctl.yaml
E2E_UPGRADE_SYSCTL=/proc/sys/vm/max_map_count
E2E_UPGRADE_VALUE=262145

e2e_upgrade_address() {
  yq -er ".id as \$id | .node_pools[].nodes.\"$1\" | select(.) | \"10.32.\" + (\$id | tostring) + \".\" + (.ip_last_octet | tostring)" \
    "$E2E_PROJECT/topology/clusters/small.yaml"
}

e2e_upgrade_from() {
  V=$E2E_FROM yq -i '.kubernetes_version = strenv(V)' "$E2E_PROJECT/topology/clusters/small.yaml"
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
    address=$(e2e_upgrade_address "$node") || return 1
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

e2e_upgrade_restart_a_kubelet() {
  e2e_adopter talosctl -n "$(e2e_upgrade_address small-worker-1)" service kubelet restart
  e2e_wait 180 e2e_nodes_ready
}

e2e_judge_upgrade_sync() {
  local before out applied said
  before=$(e2e_upgrade_instances) || e2e_fail sync "the running components could not be read"
  V=$E2E_TO yq -i '.kubernetes_version = strenv(V)' "$E2E_PROJECT/topology/clusters/small.yaml"
  out=$(e2e_adopter autark8s cluster sync small --apply 2>&1) || {
    echo "$out"
    e2e_fail sync "sync failed"
  }
  echo "$out"
  out=$(sed 's/\x1b\[[0-9;]*m//g' <<<"$out")
  applied=$(grep -n -m 1 'Apply complete!' <<<"$out" | cut -d: -f1) || e2e_fail sync "OpenTofu must apply the bump"
  said=$(grep -nxF "$E2E_UPGRADE_LINE" <<<"$out" | cut -d: -f1) || e2e_fail sync "it must say that the upgrade is still to be run"
  [[ $said =~ ^[0-9]+$ ]] && ((said > applied)) || e2e_fail sync "it must say it once, after OpenTofu's output"
  if e2e_broken upgrade:sync; then
    e2e_upgrade_restart_a_kubelet
  fi
  sleep 60
  e2e_upgrade_run_at sync "$E2E_FROM"
  e2e_upgrade_kept sync "$before"
  out=$(e2e_adopter autark8s cluster sync small 2>&1) || {
    echo "$out"
    e2e_fail sync "the second sync failed"
  }
  echo "$out"
  grep -qF 'small matches its topology: nothing changed' <<<"$out" || e2e_fail sync "a second sync must have nothing to do"
  ! grep -qE 'small runs Kubernetes|read (the|which) Kubernetes version' <<<"$out" || e2e_fail sync "a sync with nothing to do must not speak of the upgrade"
}

e2e_upgrade_patch() {
  mkdir -p "$E2E_PROJECT/${E2E_UPGRADE_PATCH%/*}"
  printf 'apiVersion: v1alpha1\nkind: SysctlConfig\nparams:\n  vm.max_map_count: "%s"\n' "$E2E_UPGRADE_VALUE" >"$E2E_PROJECT/$E2E_UPGRADE_PATCH"
}

# e2e_upgrade_value <node>: the value the node runs with; it fails when the node can't be read.
e2e_upgrade_value() {
  local address
  address=$(e2e_upgrade_address "$1") || return 1
  e2e_adopter talosctl -n "$address" read "$E2E_UPGRADE_SYSCTL"
}

e2e_upgrade_patched() {
  [[ $(e2e_upgrade_value "$1") == "$E2E_UPGRADE_VALUE" ]]
}

e2e_upgrade_file_version() {
  V=$1 yq -i '.kubernetes_version = strenv(V)' "$E2E_PROJECT/topology/clusters/small.yaml"
}

# e2e_upgrade_refused <step> <node names> <sync argument...>: sync fails, naming the nodes it would give the file's version.
e2e_upgrade_refused() {
  local step=$1 names=$2 out
  shift 2
  if out=$(e2e_adopter autark8s cluster sync small "$@" 2>&1); then
    echo "$out"
    e2e_fail "$step" "sync must refuse"
  fi
  echo "$out"
  grep -qF "$E2E_UPGRADE_DIFFERS. This plan would give $names $E2E_TO at once, outside \`autark8s cluster upgrade\`. Before you sync, run $E2E_UPGRADE_WAYS" <<<"$out" \
    || e2e_fail "$step" "it must fail with the refusal that names $names"
}

e2e_judge_upgrade_config() {
  local before node value out
  before=$(e2e_upgrade_instances) || e2e_fail config "the running components could not be read"
  e2e_upgrade_patch
  if e2e_broken upgrade:config; then
    e2e_upgrade_file_version "$E2E_FROM"
  fi
  e2e_upgrade_refused config 'small-cp-1, small-cp-2, small-cp-3 and small-worker-1' --apply
  for node in "${E2E_UPGRADE_NODES[@]}"; do
    value=$(e2e_upgrade_value "$node") || e2e_fail config "$node could not be read"
    [[ $value != "$E2E_UPGRADE_VALUE" ]] || e2e_fail config "$node must not get the patch"
  done
  sleep 60
  e2e_upgrade_run_at config "$E2E_FROM"
  e2e_upgrade_kept config "$before"
  e2e_upgrade_file_version "$E2E_FROM"
  out=$(e2e_adopter autark8s cluster sync small 2>&1) || {
    echo "$out"
    e2e_fail config "with the file set back, a dry run must not be refused"
  }
  echo "$out"
  grep -qF 'pass --apply to make the change' <<<"$out" || e2e_fail config "the dry run must still show the patch as a change"
  e2e_upgrade_file_version "$E2E_TO"
  rm "$E2E_PROJECT/$E2E_UPGRADE_PATCH"
}

e2e_judge_upgrade_node() {
  local file=$E2E_PROJECT/topology/clusters/small.yaml
  cp "$file" "$E2E_WORK/small.yaml"
  yq -i '.node_pools.worker.nodes.small-worker-2 = .node_pools.worker.nodes.small-worker-1 |
    .node_pools.worker.nodes.small-worker-2.memory_mib = 512 | .node_pools.worker.nodes.small-worker-2.ip_last_octet = 14' "$file"
  if e2e_broken upgrade:node; then
    e2e_upgrade_file_version "$E2E_FROM"
  fi
  e2e_upgrade_refused node small-worker-2
  cp "$E2E_WORK/small.yaml" "$file"
}

e2e_judge_upgrade_after() {
  local out node
  if ! e2e_broken upgrade:after; then
    e2e_upgrade_patch
  fi
  out=$(e2e_adopter autark8s cluster sync small --apply 2>&1) || {
    echo "$out"
    e2e_fail after "a sync after the upgrade must go through"
  }
  echo "$out"
  ! grep -qE 'small runs Kubernetes|read (the|which) Kubernetes version' <<<"$out" || e2e_fail after "it must not speak of the upgrade"
  for node in "${E2E_UPGRADE_NODES[@]}"; do
    e2e_wait 60 e2e_upgrade_patched "$node" || e2e_fail after "$node must have the patch"
  done
  e2e_upgrade_run_at after "$E2E_TO"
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

# The CLI that runs the upgrade, and the talosctl it started.
e2e_upgrade_interrupt() {
  local log=$1 pid child status=0 first
  first=$(e2e_upgrade_address small-cp-1)
  # The script itself, not e2e_adopter: it execs, so $! is the command that the signal is for.
  "$E2E_ADOPTER" autark8s cluster upgrade small --apply >"$log" 2>&1 &
  pid=$!
  e2e_wait 900 grep -qF "< \"$first\": successfully updated" "$log" || {
    cat "$log"
    kill "$pid" 2>/dev/null || true
    e2e_fail interrupt "the first API server was not updated within 15 minutes"
  }
  child=$(pgrep -P "$pid" -x talosctl) || {
    cat "$log"
    e2e_fail interrupt "the command has no talosctl to stop"
  }
  if ! e2e_broken upgrade:interrupt; then
    kill -INT "$pid"
  fi
  wait "$pid" || status=$?
  cat "$log"
  ((status != 0)) || e2e_fail interrupt "an interrupted upgrade must fail"
  ! kill -0 "$child" 2>/dev/null || e2e_fail interrupt "talosctl $child still runs"
}

e2e_judge_upgrade_interrupt() {
  local log=$E2E_WORK/interrupted.log first
  e2e_upgrade_interrupt "$log"
  first=$(e2e_upgrade_address small-cp-1)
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

e2e_judge_upgrade_settled() {
  if e2e_broken upgrade:settled; then
    yq -i '.node_pools.worker.nodes.small-worker-1.vcpu += 1' "$E2E_PROJECT/topology/clusters/small.yaml"
  fi
  local out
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
  for step in sync config node dryrun interrupt resume again after settled; do
    e2e_step "upgrade-$step" "$E2E_WORK/upgrade-$step.log" "e2e_judge_upgrade_$step"
  done
  e2e_say "upgrade: every step passed"
}
