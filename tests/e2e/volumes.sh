#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run. The run's copy gives the worker a data disk on a drive of its own, so `cluster sync` lists TopoLVM. After the
# cluster stage it makes a volume through TopoLVM and removes it, and judges what LVM did on the node.

e2e_volumes_names() {
  V_WORKER=small-worker-1 V_OTHER=small-cp-1 V_WORKER_IP=10.32.1.11 V_DISK=data V_CLAIM=e2e-volume V_VALUE=e2e-volume-value
}

e2e_volumes_project() {
  e2e_data_disk "$V_WORKER" "$V_DISK" 20
  if e2e_broken volumes:archive; then
    yq -i '.patches += [{"patch": "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata: {name: topolvm, namespace: topolvm-system}\nspec: {values: {lvmd: {env: [{name: LVM_SYSTEM_DIR, value: /tmp}]}}}\n"}]' \
      "$E2E_PROJECT/kubernetes/small/controllers/kustomization.yaml"
  fi
  git -C "$E2E_PROJECT" add -A
}

# LVM's metadata archives and backups in the worker's /tmp, one path a line. A node that does not answer fails it.
# talosctl prints the names alone for one node.
e2e_volumes_archives() {
  local listing
  listing=$(e2e_adopter talosctl -n "$V_WORKER_IP" ls --depth 2 /tmp) || return 1
  awk '$NF ~ /^(archive|backup)\/./ { print $NF }' <<<"$listing" | sort
}

e2e_volumes_lvmd() {
  kubectl --request-timeout=30s -n topolvm-system get pods -l app.kubernetes.io/component=lvmd --field-selector "spec.nodeName=$V_WORKER" -o json \
    | jq -er '.items | select(length == 1) | .[0].metadata.name'
}

# The logical volumes of the data disk's volume group, asked of the node's LVM as lvmd asks it.
e2e_volumes_lvs() {
  local pod
  pod=$(e2e_volumes_lvmd) || return 1
  kubectl --request-timeout=30s -n topolvm-system exec "$pod" -- /usr/bin/nsenter -m -u -i -n -p -t 1 /sbin/lvm lvs --noheadings -o lv_name "$V_DISK"
}

# The error lines of a lvmd log.
e2e_volumes_errors() {
  rg '"level":"(error|fatal|panic|dpanic)"|^panic:' || [[ $? == 1 ]]
}

# TopoLVM serves the data disk: lvmd is ready on the worker, and the node publishes free space for it.
e2e_judge_volumes_ready() {
  if e2e_broken volumes:ready; then
    kubectl --request-timeout=30s -n topolvm-system patch daemonset topolvm-lvmd-0 -p '{"spec":{"template":{"spec":{"nodeSelector":{"e2e":"none"}}}}}'
    kubectl --request-timeout=100s -n topolvm-system wait --for=delete pod -l app.kubernetes.io/component=lvmd --timeout=90s
  fi
  kubectl --request-timeout=330s -n topolvm-system rollout status daemonset/topolvm-lvmd-0 --timeout=300s
  local pod
  pod=$(e2e_volumes_lvmd) || e2e_fail ready "lvmd has no pod on $V_WORKER"
  kubectl --request-timeout=130s -n topolvm-system wait --for=condition=Ready "pod/$pod" --timeout=120s
  kubectl --request-timeout=30s get node "$V_WORKER" -o json | jq -e --arg key "capacity.topolvm.io/$V_DISK" '.metadata.annotations[$key] | tonumber > 0' \
    || e2e_fail ready "$V_WORKER publishes no free space for $V_DISK"
}

# A claim of the class any-disk is bound, its pod keeps a file on it, and the node has its logical volume.
e2e_judge_volumes_create() {
  e2e_volumes_archives >"$E2E_WORK/archives.before" || e2e_fail create "the worker's /tmp cannot be listed"
  ! e2e_broken volumes:create || kubectl --request-timeout=30s cordon "$V_WORKER"
  kubectl --request-timeout=30s apply -f - <<YAML
apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: $V_CLAIM, namespace: default}
spec:
  accessModes: [ReadWriteOnce]
  storageClassName: any-disk
  resources: {requests: {storage: 1Gi}}
---
apiVersion: v1
kind: Pod
metadata: {name: $V_CLAIM, namespace: default}
spec:
  nodeSelector: {kubernetes.io/hostname: $V_WORKER}
  automountServiceAccountToken: false
  restartPolicy: Never
  terminationGracePeriodSeconds: 1
  securityContext: {runAsNonRoot: true, runAsUser: 100, fsGroup: 101, seccompProfile: {type: RuntimeDefault}}
  containers:
    - name: writer
      image: curlimages/curl:8.12.1
      command: [sleep, "86400"]
      securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}
      volumeMounts: [{name: data, mountPath: /data}]
  volumes: [{name: data, persistentVolumeClaim: {claimName: $V_CLAIM}}]
YAML
  kubectl --request-timeout=200s -n default wait --for=condition=Ready "pod/$V_CLAIM" --timeout=180s || {
    kubectl --request-timeout=30s -n default describe "pod/$V_CLAIM" "pvc/$V_CLAIM"
    e2e_fail create "the pod with the volume did not start"
  }
  kubectl --request-timeout=30s -n default exec "$V_CLAIM" -- sh -c "echo $V_VALUE >/data/file && sync /data/file"
  [[ $(kubectl --request-timeout=30s -n default exec "$V_CLAIM" -- cat /data/file) == "$V_VALUE" ]] || e2e_fail create "the volume does not hold the file written to it"
  local lvs
  lvs=$(e2e_volumes_lvs) || e2e_fail create "the node's logical volumes cannot be listed"
  [[ $(wc -w <<<"$lvs") == 1 ]] || e2e_fail create "the volume group $V_DISK must hold one logical volume; it holds: ${lvs:-none}"
}

# What the API server answers topolvm-node's own token, on a dry run: e2e_volumes_as_node <kubectl arguments>.
e2e_volumes_as_node() {
  kubectl --kubeconfig "$E2E_WORK/topolvm-node.kubeconfig" --request-timeout=30s "$@" --dry-run=server 2>&1
}

# With the token of its pod on the worker, topolvm-node may write the worker's Node and volumes, and no other node's.
e2e_judge_volumes_scope() {
  local config=$E2E_WORK/topolvm-node.kubeconfig pod node out
  if e2e_broken volumes:scope; then
    kubectl --request-timeout=30s delete validatingadmissionpolicybinding topolvm-node-own-volumes
    sleep 5
  fi
  pod=$(kubectl --request-timeout=30s -n topolvm-system get pods -l app.kubernetes.io/component=node --field-selector "spec.nodeName=$V_WORKER" -o json \
    | jq -er '.items | select(length == 1) | .[0].metadata.name') || e2e_fail scope "topolvm-node has no pod on $V_WORKER"
  (
    umask 077
    kubectl config view --raw --flatten --minify -o json >"$config"
    TOKEN=$(kubectl --request-timeout=30s -n topolvm-system create token topolvm-node --bound-object-kind Pod --bound-object-name "$pod") \
      yq -i -o json '.users[].user = {"token": strenv(TOKEN)}' "$config"
  )
  for node in "$V_WORKER" "$V_OTHER"; do
    out=$(e2e_volumes_as_node annotate node "$node" e2e=scope) && out=accepted
    e2e_volumes_scoped "$node" "a Node" "may change only the Node its pod runs on" "$out"
    out=$(e2e_volumes_as_node create -f - <<<"{\"apiVersion\": \"topolvm.io/v1\", \"kind\": \"LogicalVolume\", \"metadata\": {\"name\": \"e2e-scope\"}, \"spec\": {\"name\": \"e2e-scope\", \"nodeName\": \"$node\", \"size\": \"1Gi\"}}") && out=accepted
    e2e_volumes_scoped "$node" "a LogicalVolume" "may change only the LogicalVolumes of the node its pod runs on" "$out"
  done
  e2e_say "scope: topolvm-node on $V_WORKER writes that node's objects, and is refused $V_OTHER's"
}

# e2e_volumes_scoped <node> <what> <refusal> <answer>: the answer is a yes for the worker, and the policy's refusal for the other node.
e2e_volumes_scoped() {
  if [[ $1 == "$V_WORKER" ]]; then
    [[ $4 == accepted ]] || e2e_fail scope "topolvm-node on $V_WORKER was refused $2 of its own node: $4"
  else
    [[ $4 == *"$3"* ]] || e2e_fail scope "topolvm-node on $V_WORKER was not refused $2 of $1 by the policy: $4"
  fi
}

# The claim's volume and its logical volume go with the claim.
e2e_judge_volumes_remove() {
  local volume lvs
  volume=$(kubectl --request-timeout=30s -n default get pvc "$V_CLAIM" -o jsonpath='{.spec.volumeName}')
  [[ -n $volume ]] || e2e_fail remove "the claim has no volume"
  ! e2e_broken volumes:remove || kubectl --request-timeout=30s patch pv "$volume" -p '{"spec":{"persistentVolumeReclaimPolicy":"Retain"}}'
  kubectl --request-timeout=130s -n default delete "pod/$V_CLAIM" "pvc/$V_CLAIM" --timeout=120s
  kubectl --request-timeout=130s wait --for=delete "pv/$volume" --timeout=120s || e2e_fail remove "the volume $volume is still there"
  lvs=$(e2e_volumes_lvs) || e2e_fail remove "the node's logical volumes cannot be listed"
  [[ -z ${lvs//[[:space:]]/} ]] || e2e_fail remove "the volume is gone and the volume group $V_DISK still holds: $lvs"
}

# Making and removing the volume left no new LVM archive or backup file in the worker's /tmp.
e2e_judge_volumes_archive() {
  local new
  e2e_volumes_archives >"$E2E_WORK/archives.after" || e2e_fail archive "the worker's /tmp cannot be listed"
  new=$(comm -13 "$E2E_WORK/archives.before" "$E2E_WORK/archives.after")
  [[ -z $new ]] || e2e_fail archive "LVM wrote to the worker's /tmp: $(tr '\n' ' ' <<<"$new")"
  e2e_say "archive: no new LVM archive or backup file in the worker's /tmp"
}

# lvmd logged the volume it made and the one it removed, and no error.
e2e_judge_volumes_log() {
  local pod log errors
  pod=$(e2e_volumes_lvmd) || e2e_fail log "lvmd has no pod on $V_WORKER"
  if e2e_broken volumes:log; then
    kubectl --request-timeout=30s apply -f - <<YAML
apiVersion: topolvm.io/v1
kind: LogicalVolume
metadata: {name: e2e-too-large}
spec: {name: e2e-too-large, nodeName: $V_WORKER, deviceClass: $V_DISK, size: 100Gi}
YAML
    e2e_wait 60 eval 'kubectl --request-timeout=30s get logicalvolumes.topolvm.io e2e-too-large -o json | jq -e ".status.code > 0"' || e2e_fail log "TopoLVM did not answer the volume that is too large"
  fi
  log=$(kubectl --request-timeout=30s -n topolvm-system logs "$pod") || e2e_fail log "lvmd's log cannot be read"
  printf '%s\n' "$log"
  [[ $log == *"created a new LV"* && $log == *"removed a LV"* ]] || e2e_fail log "lvmd's log does not name the volume made and removed"
  errors=$(e2e_volumes_errors <<<"$log")
  [[ -z $errors ]] || e2e_fail log "lvmd logged an error: $errors"
}

e2e_volumes_stage() {
  local step
  export TALOSCONFIG
  TALOSCONFIG=$(e2e_adopter autark8s cluster talosconfig small)
  for step in ready create scope remove archive log; do
    e2e_step "volumes-$step" "$E2E_WORK/volumes-$step.log" "e2e_judge_volumes_$step"
  done
  e2e_say "volumes: every step passed"
}
