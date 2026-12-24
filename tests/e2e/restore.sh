#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run after the cluster stage passes. It destroys the etcd data of the small cluster's only control plane and
# restores it from a snapshot with the commands of docs/runbooks/restore-etcd-after-quorum-is-lost.md, in the run's copy. Each runbook
# command runs as the adopter (e2e_runbook) and is printed first, so a step's log shows the commands in the order the page gives them.
# The snapshot holds the cluster's Secrets: it stays in the adopter's runtime folder, which goes with the run unless --keep.

e2e_restore_names() {
  R_CLUSTER=small R_CP=small-cp-1 R_CP_IP=10.32.1.10 R_WORKER=small-worker-1 R_WORKER_IP=10.32.1.11
  R_BEFORE=e2e-restore-before R_AFTER=e2e-restore-after R_SECRET=e2e-restore-secret R_SECRET_VALUE=e2e-restore-value
}

# The state of etcd's service on the control plane: Running, Preparing, ...
e2e_restore_etcd_state() {
  e2e_adopter talosctl -n "$R_CP_IP" service etcd | awk '$1 == "STATE" { print $2 }'
}

# The objects of the run: the first and the Secret exist at the snapshot, the second only after it. A break moves one to the other side.
e2e_restore_make() {
  case $1 in
    before)
      e2e_broken restore:object || kubectl --request-timeout=30s -n default create configmap "$R_BEFORE" --from-literal=a=b
      e2e_broken restore:secret || kubectl --request-timeout=30s -n default create secret generic "$R_SECRET" --from-literal=value="$R_SECRET_VALUE"
      ! e2e_broken restore:marker || kubectl --request-timeout=30s -n default create configmap "$R_AFTER" --from-literal=a=b
      ;;
    after)
      e2e_broken restore:marker || kubectl --request-timeout=30s -n default create configmap "$R_AFTER" --from-literal=a=b
      ! e2e_broken restore:object || kubectl --request-timeout=30s -n default create configmap "$R_BEFORE" --from-literal=a=b
      ! e2e_broken restore:secret || kubectl --request-timeout=30s -n default create secret generic "$R_SECRET" --from-literal=value="$R_SECRET_VALUE"
      ;;
  esac
}

e2e_restore_snapshot() {
  e2e_runbook 'export KUBECONFIG=/dev/null TALOSCONFIG=/dev/null
eval "$(autark8s cluster kubeconfig small)"
config="$(autark8s cluster talosconfig small)" &&
  export TALOSCONFIG="$config"'
  e2e_runbook 'talosctl -n '"$R_CP_IP"' etcd members
kubectl -n flux-system get kustomizations'
  [[ $(e2e_adopter talosctl -n "$R_CP_IP" etcd members | awk 'NR > 1 { print $3, $NF }') == "$R_CP false" ]] || e2e_fail snapshot "the cluster must start with one etcd member, $R_CP"
  e2e_layers_ready || e2e_fail snapshot "every Flux layer must be Ready before the snapshot"
  e2e_restore_make before
  e2e_runbook "folder=\"\$(autark8s cluster runtime-folder $R_CLUSTER)\" &&
  talosctl -n $R_CP_IP etcd snapshot \"\$folder/etcd.snapshot\""
  e2e_adopter bash -c "folder=\"\$(autark8s cluster runtime-folder $R_CLUSTER)\" && test -s \"\$folder/etcd.snapshot\"" || e2e_fail snapshot "the snapshot is empty or missing"
  e2e_restore_make after
}

# The page's step 1, before the wipe: the shell is set up from the project, and the snapshot is looked at. A failed mint or a missing snapshot stops the stage before the reset.
e2e_restore_credentials() {
  local mint="autark8s cluster talosconfig $R_CLUSTER"
  ! e2e_broken restore:mint || mint=false
  rm -f "$TALOSCONFIG"
  e2e_runbook 'export KUBECONFIG=/dev/null TALOSCONFIG=/dev/null
config="$('"$mint"')" &&
  export TALOSCONFIG="$config"'
  [[ -s $TALOSCONFIG ]] || e2e_fail down "cluster talosconfig did not make the talosconfig the run uses"
  if e2e_broken restore:nosnapshot; then
    e2e_adopter bash -c "folder=\"\$(autark8s cluster runtime-folder $R_CLUSTER)\" && rm -f \"\$folder/etcd.snapshot\""
  fi
  e2e_runbook 'snapshot=
if folder="$(autark8s cluster runtime-folder '"$R_CLUSTER"')"; then
  snapshot="$folder/etcd.snapshot"
  test -f "$snapshot" && test -r "$snapshot" && test -s "$snapshot" && ls -l "$snapshot" || echo "STOP: no snapshot"
else
  echo "STOP: no runtime folder"
fi'
  e2e_adopter bash -c "folder=\"\$(autark8s cluster runtime-folder $R_CLUSTER)\" && test -f \"\$folder/etcd.snapshot\" && test -r \"\$folder/etcd.snapshot\" && test -s \"\$folder/etcd.snapshot\"" || e2e_fail down "the snapshot is missing or unreadable: the stage stops before the reset"
}

e2e_restore_wipe() {
  e2e_restore_credentials
  if ! e2e_broken restore:down; then
    e2e_runbook "talosctl -n $R_CP_IP reset --graceful=false --reboot --system-labels-to-wipe=EPHEMERAL"
  fi
  e2e_wait 300 eval '[[ $(e2e_restore_etcd_state) == Preparing ]]' || e2e_fail down "etcd must be Preparing after its data is wiped, not $(e2e_restore_etcd_state || true)"
  e2e_runbook "talosctl -n $R_CP_IP service etcd"
  ! kubectl --request-timeout=20s get --raw /readyz >/dev/null 2>&1 || e2e_fail down "the API still answers with etcd down"
}

# etcd is down. Nothing is applied: the dry run shows whether sync would bootstrap a second etcd.
e2e_restore_sync_down() {
  if e2e_broken restore:bootstrap; then
    e2e_adopter autark8s cluster tofu "$R_CLUSTER" -- taint module.cluster.module.talos_cluster.talos_cluster.this
  fi
  local dry=$E2E_WORK/sync-down.log
  e2e_runbook "autark8s cluster sync $R_CLUSTER" >"$dry"
  cat "$dry"
  e2e_plain "$dry"
  rg -q "^Plan: |^$R_CLUSTER matches its topology: nothing changed$" "$dry.plain" || e2e_fail bootstrap "sync printed neither a plan nor that the cluster matches its topology"
  if rg -q '^ *# [^ ]*talos_cluster\.this .*(replaced|created)' "$dry.plain"; then
    e2e_fail bootstrap "with etcd down, sync's plan bootstraps a new etcd (talos_cluster is created or replaced)"
  fi
  if rg -q "^$R_CLUSTER matches its topology: nothing changed$" "$dry.plain"; then
    e2e_say "finding: with etcd down, sync's plan changes nothing"
  else
    e2e_say "finding: with etcd down, sync's plan changes something, but not talos_cluster:"
    rg -n '^Plan:|will be (created|updated|destroyed|replaced)' "$dry.plain" || true
  fi
}

e2e_restore_recover() {
  e2e_recover_etcd restore "$R_CLUSTER" "$R_CP_IP" "$R_CP" "$R_WORKER_IP"
}

e2e_judge_restore_nodes() {
  if e2e_broken restore:nodes; then
    e2e_select_host small-host-2
    e2e_host_ssh virsh suspend small-worker-1
    kubectl --request-timeout=210s wait --for=condition=Ready=Unknown node/small-worker-1 --timeout=120s
  fi
  e2e_wait 300 e2e_nodes_ready || e2e_fail nodes "both nodes must be Ready after the recovery"
}

e2e_judge_restore_pods() {
  local restarts
  e2e_list_failed_pods
  e2e_wait 600 e2e_workloads_ready || e2e_fail pods "a workload is not at its wanted count, or a pod is not ready, 10 minutes after the recovery"
  restarts=$(e2e_container_restarts)
  sleep 60
  [[ $(e2e_container_restarts) == "$restarts" ]] && e2e_workloads_ready || e2e_fail pods "a pod restarted or stopped being ready in the minute after the pods were ready"
  e2e_runbook "kubectl get pods -A"
}

e2e_judge_restore_scheduling() {
  e2e_new_pod_starts "$R_WORKER" || e2e_fail scheduling "a new pod did not start on $R_WORKER after the recovery"
}

e2e_judge_restore_flux() {
  e2e_runbook "flux reconcile kustomization apps
kubectl -n flux-system get kustomizations"
  e2e_wait 600 e2e_layers_ready || e2e_fail flux "the Flux layers did not become Ready after the recovery"
  if e2e_broken restore:flux; then
    flux --timeout=5m suspend kustomization apps
  fi
  e2e_layers_ready || e2e_fail flux "a layer is suspended or not Ready"
}

# What existed at the snapshot is back, and what came after is gone.
e2e_judge_restore_state() {
  kubectl --request-timeout=30s -n default get configmap "$R_BEFORE" >/dev/null 2>&1 || e2e_fail object "$R_BEFORE, made before the snapshot, is not back"
  local answer
  answer=$(kubectl --request-timeout=30s -n default get configmap "$R_AFTER" 2>&1 || true)
  [[ $answer == *NotFound* ]] || e2e_fail marker "$R_AFTER, made after the snapshot, is still there or could not be read"
}

# Only the Secret the run made from a value it knows is read.
e2e_judge_restore_secret() {
  [[ $(kubectl --request-timeout=30s -n default get secret "$R_SECRET" -o jsonpath='{.data.value}' 2>/dev/null | base64 -d) == "$R_SECRET_VALUE" ]] \
    || e2e_fail secret "the Secret made before the snapshot is missing or does not decrypt to its value"
}

e2e_judge_restore_sync() {
  if e2e_broken restore:sync; then
    yq -i '.node_pools.worker.nodes.small-worker-1.vcpu = 3' "$E2E_PROJECT/topology/clusters/small.yaml"
  fi
  e2e_runbook "autark8s cluster sync $R_CLUSTER" | tee "$E2E_WORK/sync-after.log"
  e2e_plain "$E2E_WORK/sync-after.log"
  rg -q "^$R_CLUSTER matches its topology: nothing changed$" "$E2E_WORK/sync-after.log.plain" || e2e_fail sync "a sync after the restore changes something"
}

e2e_restore_stage() {
  local step
  e2e_restore_names
  export TALOSCONFIG
  TALOSCONFIG=$(e2e_adopter autark8s cluster talosconfig "$R_CLUSTER")
  e2e_step restore-snapshot "$E2E_WORK/restore-snapshot.log" e2e_restore_snapshot
  e2e_step restore-wipe "$E2E_WORK/restore-wipe.log" e2e_restore_wipe
  e2e_step restore-sync-down "$E2E_WORK/restore-sync-down.log" e2e_restore_sync_down
  cat "$E2E_WORK/restore-sync-down.log" >&2
  e2e_step restore-recover "$E2E_WORK/restore-recover.log" e2e_restore_recover
  for step in nodes pods scheduling flux state secret sync; do
    e2e_step "restore-$step" "$E2E_WORK/restore-$step.log" "e2e_judge_restore_$step"
  done
  e2e_say "restore: every step passed"
}
