#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run after the cluster stage passes. It destroys the small cluster's only control plane, or with --three all three, VMs and volumes,
# and brings them back on the same hosts from an etcd snapshot, with the commands of docs/runbooks/recover-every-control-plane-with-a-snapshot.md,
# in the run's copy. The second server cannot hold a control plane of the first one's size beside the worker. Each runbook command
# runs as the adopter (e2e_runbook) and is printed first, so a step's log shows the commands in the order the page gives them.
# The snapshot holds the cluster's Secrets: it stays in the adopter's runtime folder, which goes with the run unless --keep.

# shellcheck disable=SC2034
e2e_lost_names() {
  e2e_lost_cps
  L_CLUSTER=small L_CP_IP=10.32.1.10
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

# The disaster: every control plane's VM and volumes are gone from its host. The hosts and their other VMs stay.
e2e_lost_destroy() {
  local i
  for i in "${!E2E_CPS[@]}"; do
    e2e_broken "$E2E_STAGE:down" || e2e_destroy_vm "${E2E_CP_HOSTS[i]}" "${E2E_CPS[i]}"
  done
  for i in "${!E2E_CPS[@]}"; do
    e2e_step1_finds down "${E2E_CPS[i]}"
  done
  ! kubectl --request-timeout=20s get --raw /readyz >/dev/null 2>&1 || e2e_fail down "the API still answers with every control plane gone"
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

# Nothing is applied: the dry run shows whether sync would bootstrap an empty etcd, and what it makes again.
e2e_lost_sync_dry() {
  if e2e_broken "$E2E_STAGE:bootstrap"; then
    e2e_adopter autark8s cluster tofu "$L_CLUSTER" -- taint module.cluster.module.talos_cluster.talos_cluster.this
  fi
  local dry=$E2E_WORK/sync-lost.log i vm pairs stops
  e2e_runbook "autark8s cluster sync $L_CLUSTER" >"$dry"
  cat "$dry"
  e2e_plain "$dry"
  rg -q '^Plan: ' "$dry.plain" || e2e_fail bootstrap "sync printed no plan"
  for i in "${!E2E_CPS[@]}"; do
    vm="module.host[\"${E2E_CP_HOSTS[i]}\"].module.vm[\"${E2E_CPS[i]}\"]"
    rg -qF "$vm.libvirt_volume.config_iso will be created" "$dry.plain" || e2e_fail bootstrap "the plan does not make ${E2E_CPS[i]}'s config ISO again"
  done
  rg -q '^Note: Objects have changed outside of OpenTofu' "$dry.plain" || e2e_fail bootstrap "sync's refresh did not find the VM and its volumes gone"
  e2e_no_new_etcd "$dry.plain" bootstrap
  mapfile -t pairs < <(for i in "${!E2E_CPS[@]}"; do echo "${E2E_CPS[i]}=${E2E_CP_HOSTS[i]}"; done)
  stops=$(e2e_survivor_plan_refused "$dry.plain" "${pairs[@]}")
  [[ -z $stops ]] || e2e_fail bootstrap "the page answers no to this plan: $(tr '\n' ';' <<<"$stops")"
  e2e_say "finding: sync's plan makes the VMs and their volumes again, and leaves talos_cluster alone:"
  rg -n '^Plan:|will be (created|updated|destroyed|replaced)|would change' "$dry.plain" || true
}

e2e_lost_sync_apply() {
  e2e_runbook "autark8s cluster sync $L_CLUSTER --apply"
  e2e_wait 300 e2e_etcd_waits "$L_CP_IP" || e2e_fail bootstrap "etcd must wait without data on the new VM: sync's apply did not bootstrap it, and it did not start by itself ($(e2e_etcd_shown "$L_CP_IP"))"
  e2e_runbook "talosctl -n $L_CP_IP service etcd" || true
  e2e_runbook "talosctl -n $L_CP_IP get etcdmembershipstatus" || true
}

e2e_lost_recover() {
  e2e_recover_etcd "$E2E_STAGE" "$L_CLUSTER" "$L_CP_IP" "${E2E_CPS[*]}" "$L_WORKER_IP"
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
  [[ $E2E_THREE != true ]] || e2e_step lost-join "$E2E_WORK/lost-join.log" e2e_judge_etcd
  for step in nodes pods scheduling flux state secret claim sync; do
    e2e_step "lost-$step" "$E2E_WORK/lost-$step.log" "e2e_judge_lost_$step"
  done
  e2e_say "lost: every step passed"
}
