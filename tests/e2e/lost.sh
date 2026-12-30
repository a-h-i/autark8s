#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run after the cluster stage passes. It destroys the small cluster's only control plane, or with --three all three, VMs and volumes,
# and brings them back on the same hosts from an etcd snapshot, with the commands of docs/runbooks/control-plane-failure/recover-every-control-plane-with-a-snapshot.md,
# in the run's copy. The second server cannot hold a control plane of the first one's size beside the worker. Each runbook command
# runs as the adopter (e2e_runbook) and is printed first, so a step's log shows the commands in the order the page gives them.
# With --one-left broken the second control plane by name is left with a broken etcd, and the commands are those of
# docs/runbooks/control-plane-failure/restore-etcd-after-quorum-is-lost.md: that one is wiped and recovered, and then sync makes the other two again.
# The snapshot holds the cluster's Secrets: it stays in the adopter's runtime folder, which goes with the run unless --keep.

# shellcheck disable=SC2034,SC2153 # B_* are of rebuild.sh.
e2e_lost_names() {
  e2e_lost_cps
  L_CLUSTER=small L_CP_IP=10.32.1.10
  L_LOST=("${E2E_CPS[@]}") L_LOST_HOSTS=("${E2E_CP_HOSTS[@]}")
  if [[ -n ${E2E_ONE_LEFT:-} ]]; then
    e2e_rebuild_names
    L_CP_IP=$B_CP_IP L_LOST=("${B_LOST[@]}") L_LOST_HOSTS=("${B_LOST_HOSTS[@]}")
  fi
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
      e2e_broken "$E2E_STAGE:object" || kubectl --request-timeout=30s -n default create configmap "$L_BEFORE" --from-literal=a=b
      e2e_broken "$E2E_STAGE:secret" || kubectl --request-timeout=30s -n default create secret generic "$L_SECRET" --from-literal=value="$L_SECRET_VALUE"
      ! e2e_broken "$E2E_STAGE:marker" || kubectl --request-timeout=30s -n default create configmap "$L_AFTER" --from-literal=a=b
      ;;
    after)
      e2e_broken "$E2E_STAGE:marker" || kubectl --request-timeout=30s -n default create configmap "$L_AFTER" --from-literal=a=b
      ! e2e_broken "$E2E_STAGE:object" || kubectl --request-timeout=30s -n default create configmap "$L_BEFORE" --from-literal=a=b
      ! e2e_broken "$E2E_STAGE:secret" || kubectl --request-timeout=30s -n default create secret generic "$L_SECRET" --from-literal=value="$L_SECRET_VALUE"
      ;;
  esac
}

e2e_lost_snapshot() {
  e2e_runbook 'eval "$(autark8s cluster kubeconfig small)"
export TALOSCONFIG="$(autark8s cluster talosconfig small)"
talosctl -n '"$L_CP_IP"' etcd members
kubectl -n flux-system get kustomizations'
  e2e_voters "$L_CP_IP" "${E2E_CPS[@]}" || e2e_fail snapshot "the cluster must start with these voting etcd members: ${E2E_CPS[*]}"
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

e2e_lost_destroy() {
  local -a E2E_CPS=("${L_LOST[@]}") E2E_CP_HOSTS=("${L_LOST_HOSTS[@]}")
  e2e_lose_cps
  e2e_lost_credentials
}

# The page's step 1: the shell is set up from the project, and the snapshot is looked at. A failed mint or a missing snapshot stops the stage here.
e2e_lost_credentials() {
  local mint="autark8s cluster talosconfig $L_CLUSTER"
  ! e2e_broken "$E2E_STAGE:mint" || mint=false
  rm -f "$TALOSCONFIG"
  e2e_runbook 'export TALOSCONFIG="$('"$mint"')"'
  [[ -s $TALOSCONFIG ]] || e2e_fail down "cluster talosconfig did not make the talosconfig the run uses"
  if e2e_broken "$E2E_STAGE:nosnapshot"; then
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

e2e_lost_sync_dry() {
  local -a E2E_CPS=("${L_LOST[@]}") E2E_CP_HOSTS=("${L_LOST_HOSTS[@]}")
  e2e_lost_cps_plan "$E2E_WORK/sync-lost.log"
}

e2e_lost_sync_apply() {
  e2e_runbook "autark8s cluster sync $L_CLUSTER --apply"
  [[ -z ${E2E_ONE_LEFT:-} ]] || return 0
  e2e_wait 300 e2e_etcd_waits "$L_CP_IP" || e2e_fail bootstrap "etcd must wait without data on the new VM: sync's apply did not bootstrap it, and it did not start by itself ($(e2e_etcd_shown "$L_CP_IP"))"
  e2e_runbook "talosctl -n $L_CP_IP service etcd" || true
  e2e_runbook "talosctl -n $L_CP_IP get etcdmembershipstatus" || true
}

# e2e_lost_recover [<part>]: the procedure, or with --one-left its steps before the sync (e2e_recover_start) or after it (e2e_recover_rest).
e2e_lost_recover() {
  "${1:-e2e_recover_etcd}" "$E2E_STAGE" "$L_CLUSTER" "$L_CP_IP" "${E2E_CPS[*]}" "$L_WORKER_IP"
}

e2e_judge_lost_nodes() {
  if e2e_broken "$E2E_STAGE:nodes"; then
    e2e_select_host small-host-2
    e2e_host_ssh virsh suspend small-worker-1
    kubectl --request-timeout=210s wait --for=condition=Ready=Unknown node/small-worker-1 --timeout=120s
  fi
  e2e_wait 300 e2e_nodes_ready || e2e_fail nodes "every node must be Ready after the recovery"
}

e2e_judge_lost_pods() {
  e2e_list_failed_pods
  # Hubble Relay connects again 30 s after the Cilium restart ended its connection, and counts as Ready for some seconds of them.
  sleep 45
  e2e_judge_pods_stay 600 e2e_workloads_not_ready gone
  e2e_runbook "kubectl get pods -A"
}

e2e_judge_lost_scheduling() {
  if e2e_broken "$E2E_STAGE:scheduling"; then
    kubectl --request-timeout=30s cordon "$L_WORKER"
  fi
  e2e_new_pod_starts "$L_WORKER" || e2e_fail scheduling "a new pod did not start on $L_WORKER after the recovery"
}

e2e_judge_lost_flux() {
  e2e_runbook "flux reconcile kustomization apps
kubectl -n flux-system get kustomizations"
  e2e_wait 600 e2e_layers_ready || e2e_fail flux "the Flux layers did not become Ready after the recovery"
  if e2e_broken "$E2E_STAGE:flux"; then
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
  if e2e_broken "$E2E_STAGE:claim"; then
    kubectl --request-timeout=30s -n default exec "$L_CLAIM" -- rm /data/file
  fi
  [[ $(kubectl --request-timeout=30s -n default get pvc "$L_CLAIM" -o jsonpath='{.status.phase}') == Bound ]] || e2e_fail claim "the volume claim is not bound"
  [[ $(kubectl --request-timeout=30s -n default exec "$L_CLAIM" -- cat /data/file 2>/dev/null) == "$L_FILE_VALUE" ]] || e2e_fail claim "the claim's file is missing or changed"
}

e2e_judge_lost_sync() {
  if e2e_broken "$E2E_STAGE:sync"; then
    yq -i '.node_pools.worker.nodes.small-worker-1.vcpu = 3' "$E2E_PROJECT/$L_TOPOLOGY"
  fi
  e2e_runbook "autark8s cluster sync $L_CLUSTER
kubectl get pvc -A" | tee "$E2E_WORK/sync-after.log"
  e2e_plain "$E2E_WORK/sync-after.log"
  rg -q "^$L_CLUSTER matches its topology: nothing changed$" "$E2E_WORK/sync-after.log.plain" || e2e_fail sync "a sync after the recovery changes something"
}

e2e_lost_stage() {
  local step recover=()
  e2e_lost_names
  export TALOSCONFIG
  TALOSCONFIG=$(e2e_adopter autark8s cluster talosconfig "$L_CLUSTER")
  e2e_step lost-snapshot "$E2E_WORK/lost-snapshot.log" e2e_lost_snapshot
  e2e_step lost-destroy "$E2E_WORK/lost-destroy.log" e2e_lost_destroy
  if [[ -n ${E2E_ONE_LEFT:-} ]]; then
    e2e_step lost-left "$E2E_WORK/lost-left.log" e2e_rebuild_left
    e2e_step lost-recover "$E2E_WORK/lost-recover.log" e2e_lost_recover e2e_recover_start
    recover=(e2e_recover_rest)
  fi
  e2e_step lost-sync-dry "$E2E_WORK/lost-sync-dry.log" e2e_lost_sync_dry
  cat "$E2E_WORK/lost-sync-dry.log" >&2
  e2e_step lost-sync-apply "$E2E_WORK/lost-sync-apply.log" e2e_lost_sync_apply
  e2e_step "lost-recover${recover:+-rest}" "$E2E_WORK/lost-recover${recover:+-rest}.log" e2e_lost_recover "${recover[@]}"
  [[ $E2E_THREE != true ]] || e2e_step lost-join "$E2E_WORK/lost-join.log" e2e_judge_etcd join
  for step in nodes pods scheduling flux state secret claim sync; do
    e2e_step "lost-$step" "$E2E_WORK/lost-$step.log" "e2e_judge_lost_$step"
  done
  e2e_say "lost: every step passed"
}
