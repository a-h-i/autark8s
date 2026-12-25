#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run after the cluster stage passes. It destroys the small cluster's only control plane, its VM and its volumes,
# and brings it back on the same host from an etcd snapshot, with the commands of docs/runbooks/recover-every-control-plane-with-a-snapshot.md,
# in the run's copy. The second server cannot hold a control plane of the first one's size beside the worker. Each runbook command
# runs as the adopter (e2e_runbook) and is printed first, so a step's log shows the commands in the order the page gives them.
# The snapshot holds the cluster's Secrets: it stays in the adopter's runtime folder, which goes with the run unless --keep.

# shellcheck disable=SC2034
e2e_lost_names() {
  L_CLUSTER=small L_CP=small-cp-1 L_CP_IP=10.32.1.10 L_HOST=small-host
  L_TOPOLOGY=topology/clusters/small.yaml
  L_BEFORE=e2e-lost-before L_AFTER=e2e-lost-after L_SECRET=e2e-lost-secret L_SECRET_VALUE=e2e-lost-value
  L_CLAIM=e2e-lost-claim L_FILE_VALUE="e2e-lost-file-$(date +%s%N)" L_WORKER=small-worker-1 L_WORKER_IP=10.32.1.11
}

# A volume claim on the worker, bound to a hostPath volume of the worker's disk, with a file written once from outside the pod.
e2e_lost_claim() {
  kubectl --request-timeout=30s apply -f - <<YAML
apiVersion: v1
kind: PersistentVolume
metadata: {name: $L_CLAIM}
spec:
  capacity: {storage: 1Gi}
  accessModes: [ReadWriteOnce]
  persistentVolumeReclaimPolicy: Retain
  storageClassName: $L_CLAIM
  hostPath: {path: /var/$L_CLAIM, type: DirectoryOrCreate}
  nodeAffinity:
    required:
      nodeSelectorTerms:
        - matchExpressions: [{key: kubernetes.io/hostname, operator: In, values: [small-worker-1]}]
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: $L_CLAIM, namespace: default}
spec:
  accessModes: [ReadWriteOnce]
  storageClassName: $L_CLAIM
  resources: {requests: {storage: 1Gi}}
---
apiVersion: v1
kind: Pod
metadata: {name: $L_CLAIM, namespace: default}
spec:
  nodeName: small-worker-1
  automountServiceAccountToken: false
  securityContext: {runAsUser: 0}
  containers:
    - name: writer
      image: curlimages/curl:8.12.1
      command: [sleep, "86400"]
      securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}, seccompProfile: {type: RuntimeDefault}}
      volumeMounts: [{name: data, mountPath: /data}]
  volumes: [{name: data, persistentVolumeClaim: {claimName: $L_CLAIM}}]
YAML
  e2e_wait 180 kubectl --request-timeout=30s -n default wait --for=condition=Ready "pod/$L_CLAIM" --timeout=10s || e2e_fail snapshot "the claim's pod did not start"
  kubectl --request-timeout=30s -n default exec "$L_CLAIM" -- sh -c "echo $L_FILE_VALUE >/data/file"
  [[ $(kubectl --request-timeout=30s -n default exec "$L_CLAIM" -- cat /data/file 2>/dev/null) == "$L_FILE_VALUE" ]] || e2e_fail snapshot "the claim's file was not written"
}

# The objects of the run: the first and the Secret exist at the snapshot, the second only after it. A break moves one to the other side.
e2e_lost_make() {
  case $1 in
    before)
      e2e_broken lost:object || kubectl --request-timeout=30s -n default create configmap "$L_BEFORE" --from-literal=a=b
      e2e_broken lost:secret || kubectl --request-timeout=30s -n default create secret generic "$L_SECRET" --from-literal=value="$L_SECRET_VALUE"
      ! e2e_broken lost:marker || kubectl --request-timeout=30s -n default create configmap "$L_AFTER" --from-literal=a=b
      ;;
    after)
      e2e_broken lost:marker || kubectl --request-timeout=30s -n default create configmap "$L_AFTER" --from-literal=a=b
      ! e2e_broken lost:object || kubectl --request-timeout=30s -n default create configmap "$L_BEFORE" --from-literal=a=b
      ! e2e_broken lost:secret || kubectl --request-timeout=30s -n default create secret generic "$L_SECRET" --from-literal=value="$L_SECRET_VALUE"
      ;;
  esac
}

e2e_lost_snapshot() {
  e2e_runbook 'export KUBECONFIG=/dev/null TALOSCONFIG=/dev/null
eval "$(autark8s cluster kubeconfig small)"
config="$(autark8s cluster talosconfig small)" &&
  export TALOSCONFIG="$config"'
  e2e_runbook 'talosctl -n '"$L_CP_IP"' etcd members
kubectl -n flux-system get kustomizations'
  [[ $(e2e_adopter talosctl -n "$L_CP_IP" etcd members | awk 'NR > 1 { print $3, $NF }') == "$L_CP false" ]] || e2e_fail snapshot "the cluster must start with one etcd member, $L_CP"
  e2e_layers_ready || e2e_fail snapshot "every Flux layer must be Ready before the snapshot"
  e2e_lost_claim
  e2e_lost_make before
  e2e_runbook "folder=\"\$(autark8s cluster runtime-folder $L_CLUSTER)\" &&
  talosctl -n $L_CP_IP etcd snapshot \"\$folder/etcd.snapshot\""
  e2e_adopter bash -c "folder=\"\$(autark8s cluster runtime-folder $L_CLUSTER)\" && test -s \"\$folder/etcd.snapshot\"" || e2e_fail snapshot "the snapshot is empty or missing"
  e2e_lost_make after
  e2e_lost_churn
}

# Writes the snapshot does not hold, so the restored etcd is behind what the worker's kubelet last saw.
e2e_lost_churn() {
  local i before
  before=$(kubectl --request-timeout=30s get --raw '/api/v1/namespaces/default/configmaps?limit=1' | jq -r .metadata.resourceVersion)
  for i in $(seq 1 1500); do
    printf 'apiVersion: v1\nkind: ConfigMap\nmetadata: {name: e2e-lost-churn-%s, namespace: default, labels: {e2e-lost-churn: "1"}}\n---\n' "$i"
  done | kubectl --request-timeout=300s apply -f - >/dev/null
  kubectl --request-timeout=300s -n default delete configmap -l e2e-lost-churn=1 >/dev/null
  e2e_say "finding: the API's revision moved from $before to $(kubectl --request-timeout=30s get --raw '/api/v1/namespaces/default/configmaps?limit=1' | jq -r .metadata.resourceVersion) after the snapshot"
}

# The disaster: the control plane's VM and its volumes are gone from its host. The host and its other VMs stay.
e2e_lost_destroy() {
  if ! e2e_broken lost:down; then
    e2e_destroy_vm "$L_HOST" "$L_CP"
  fi
  e2e_step1_finds down "$L_CP"
  ! kubectl --request-timeout=20s get --raw /readyz >/dev/null 2>&1 || e2e_fail down "the API still answers with the control plane gone"
  e2e_lost_credentials
}

# The page's step 1: the shell is set up from the project, and the snapshot is looked at. A failed mint or a missing snapshot stops the stage here.
e2e_lost_credentials() {
  local mint="autark8s cluster talosconfig $L_CLUSTER"
  ! e2e_broken lost:mint || mint=false
  rm -f "$TALOSCONFIG"
  e2e_runbook 'export KUBECONFIG=/dev/null TALOSCONFIG=/dev/null
config="$('"$mint"')" &&
  export TALOSCONFIG="$config"'
  [[ -s $TALOSCONFIG ]] || e2e_fail down "cluster talosconfig did not make the talosconfig the run uses"
  if e2e_broken lost:nosnapshot; then
    e2e_adopter bash -c "folder=\"\$(autark8s cluster runtime-folder $L_CLUSTER)\" && rm -f \"\$folder/etcd.snapshot\""
  fi
  e2e_runbook 'snapshot=
if folder="$(autark8s cluster runtime-folder '"$L_CLUSTER"')"; then
  snapshot="$folder/etcd.snapshot"
  test -f "$snapshot" && test -r "$snapshot" && test -s "$snapshot" && ls -l "$snapshot" || echo "STOP: no snapshot"
else
  echo "STOP: no runtime folder"
fi'
  e2e_adopter bash -c "folder=\"\$(autark8s cluster runtime-folder $L_CLUSTER)\" && test -f \"\$folder/etcd.snapshot\" && test -r \"\$folder/etcd.snapshot\" && test -s \"\$folder/etcd.snapshot\"" || e2e_fail down "the snapshot is missing or unreadable: the stage stops before sync"
}

# Nothing is applied: the dry run shows whether sync would bootstrap an empty etcd, and what it makes again.
e2e_lost_sync_dry() {
  if e2e_broken lost:bootstrap; then
    e2e_adopter autark8s cluster tofu "$L_CLUSTER" -- taint module.cluster.module.talos_cluster.talos_cluster.this
  fi
  local dry=$E2E_WORK/sync-lost.log
  e2e_runbook "autark8s cluster sync $L_CLUSTER" >"$dry"
  cat "$dry"
  e2e_plain "$dry"
  rg -q '^Plan: ' "$dry.plain" || e2e_fail bootstrap "sync printed no plan"
  rg -q "module\.host\[\"$L_HOST\"\]\.module\.vm\[\"$L_CP\"\]\.libvirt_domain\.this will be created" "$dry.plain" || e2e_fail bootstrap "the plan does not make $L_CP's VM again"
  rg -q "module\.host\[\"$L_HOST\"\]\.module\.vm\[\"$L_CP\"\]\.libvirt_volume\.system_controlplane\[0\] will be created" "$dry.plain" || e2e_fail bootstrap "the plan does not make $L_CP's system volume again"
  rg -q "module\.host\[\"$L_HOST\"\]\.module\.vm\[\"$L_CP\"\]\.libvirt_volume\.config_iso will be created" "$dry.plain" || e2e_fail bootstrap "the plan does not make $L_CP's config ISO again"
  rg -q '^Note: Objects have changed outside of OpenTofu' "$dry.plain" || e2e_fail bootstrap "sync's refresh did not find the VM and its volumes gone"
  if rg -q '^ *# [^ ]*talos_cluster\.this .*(replaced|created)' "$dry.plain"; then
    e2e_fail bootstrap "sync's plan bootstraps a new etcd (talos_cluster is created or replaced)"
  fi
  e2e_say "finding: sync's plan makes the VM and its volumes again, and leaves talos_cluster alone:"
  rg -n '^Plan:|will be (created|updated|destroyed|replaced)|would change' "$dry.plain" || true
}

e2e_lost_sync_apply() {
  e2e_runbook "autark8s cluster sync $L_CLUSTER --apply"
  e2e_wait 300 e2e_etcd_waits "$L_CP_IP" || e2e_fail bootstrap "etcd must wait without data on the new VM: sync's apply did not bootstrap it, and it did not start by itself ($(e2e_etcd_state "$L_CP_IP" || true))"
  e2e_runbook "talosctl -n $L_CP_IP service etcd" || true
  e2e_runbook "talosctl -n $L_CP_IP get etcdmembershipstatus" || true
}

e2e_lost_recover() {
  e2e_recover_etcd lost "$L_CLUSTER" "$L_CP_IP" "$L_CP" "$L_WORKER_IP"
}

e2e_judge_lost_nodes() {
  if e2e_broken lost:nodes; then
    e2e_select_host small-host-2
    e2e_host_ssh virsh suspend small-worker-1
    kubectl --request-timeout=210s wait --for=condition=Ready=Unknown node/small-worker-1 --timeout=120s
  fi
  e2e_wait 300 e2e_nodes_ready || e2e_fail nodes "both nodes must be Ready after the recovery"
}

e2e_judge_lost_pods() {
  local restarts
  e2e_list_failed_pods
  e2e_wait 600 e2e_workloads_ready || e2e_fail pods "a workload is not at its wanted count, or a pod is not ready, 10 minutes after the recovery"
  restarts=$(e2e_container_restarts)
  sleep 60
  [[ $(e2e_container_restarts) == "$restarts" ]] && e2e_workloads_ready || e2e_fail pods "a pod restarted or stopped being ready in the minute after the workloads were ready"
  e2e_runbook "kubectl get pods -A"
}

e2e_judge_lost_scheduling() {
  if e2e_broken lost:scheduling; then
    kubectl --request-timeout=30s cordon "$L_WORKER"
  fi
  e2e_new_pod_starts "$L_WORKER" || e2e_fail scheduling "a new pod did not start on $L_WORKER after the recovery"
}

e2e_judge_lost_flux() {
  e2e_runbook "flux reconcile kustomization apps
kubectl -n flux-system get kustomizations"
  e2e_wait 600 e2e_layers_ready || e2e_fail flux "the Flux layers did not become Ready after the recovery"
  if e2e_broken lost:flux; then
    flux --timeout=5m suspend kustomization apps
  fi
  e2e_layers_ready || e2e_fail flux "a layer is suspended or not Ready"
}

# What existed at the snapshot is back, and what came after is gone.
e2e_judge_lost_state() {
  kubectl --request-timeout=30s -n default get configmap "$L_BEFORE" >/dev/null 2>&1 || e2e_fail object "$L_BEFORE, made before the snapshot, is not back"
  local answer
  answer=$(kubectl --request-timeout=30s -n default get configmap "$L_AFTER" 2>&1 || true)
  [[ $answer == *NotFound* ]] || e2e_fail marker "$L_AFTER, made after the snapshot, is still there or could not be read"
}

# Only the Secret the run made from a value it knows is read.
e2e_judge_lost_secret() {
  [[ $(kubectl --request-timeout=30s -n default get secret "$L_SECRET" -o jsonpath='{.data.value}' 2>/dev/null | base64 -d) == "$L_SECRET_VALUE" ]] \
    || e2e_fail secret "the Secret made before the snapshot is missing or does not decrypt to its value"
}

# The claim's data is on the worker's disk, outside etcd: the claim is bound and its file is there.
e2e_judge_lost_claim() {
  if e2e_broken lost:claim; then
    kubectl --request-timeout=30s -n default exec "$L_CLAIM" -- rm /data/file
  fi
  [[ $(kubectl --request-timeout=30s -n default get pvc "$L_CLAIM" -o jsonpath='{.status.phase}') == Bound ]] || e2e_fail claim "the volume claim is not bound"
  [[ $(kubectl --request-timeout=30s -n default exec "$L_CLAIM" -- cat /data/file 2>/dev/null) == "$L_FILE_VALUE" ]] || e2e_fail claim "the claim's file is missing or changed"
}

e2e_judge_lost_sync() {
  if e2e_broken lost:sync; then
    yq -i '.node_pools.worker.nodes.small-worker-1.vcpu = 3' "$E2E_PROJECT/$L_TOPOLOGY"
  fi
  e2e_runbook "autark8s cluster sync $L_CLUSTER
kubectl get pvc -A" | tee "$E2E_WORK/sync-after.log"
  e2e_plain "$E2E_WORK/sync-after.log"
  rg -q "^$L_CLUSTER matches its topology: nothing changed$" "$E2E_WORK/sync-after.log.plain" || e2e_fail sync "a sync after the recovery changes something"
}

e2e_lost_stage() {
  local step
  e2e_lost_names
  export TALOSCONFIG
  TALOSCONFIG=$(e2e_adopter autark8s cluster talosconfig "$L_CLUSTER")
  e2e_step lost-snapshot "$E2E_WORK/lost-snapshot.log" e2e_lost_snapshot
  e2e_step lost-destroy "$E2E_WORK/lost-destroy.log" e2e_lost_destroy
  e2e_step lost-sync-dry "$E2E_WORK/lost-sync-dry.log" e2e_lost_sync_dry
  cat "$E2E_WORK/lost-sync-dry.log" >&2
  e2e_step lost-sync-apply "$E2E_WORK/lost-sync-apply.log" e2e_lost_sync_apply
  e2e_step lost-recover "$E2E_WORK/lost-recover.log" e2e_lost_recover
  for step in nodes pods scheduling flux state secret claim sync; do
    e2e_step "lost-$step" "$E2E_WORK/lost-$step.log" "e2e_judge_lost_$step"
  done
  e2e_say "lost: every step passed"
}
