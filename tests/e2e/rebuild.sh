#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run after the cluster stage passes. It destroys the VM and the volumes of the small cluster's only control plane, or with --three of all three,
# and makes the cluster usable again from the project alone, with the commands of docs/runbooks/control-plane-failure/recover-every-control-plane-without-a-snapshot.md,
# in the run's copy. Each runbook command runs as the adopter (e2e_runbook) and is printed first, so a step's log shows the commands
# in the order the page gives them. What the cluster held only in etcd is read afterwards, not assumed.
# With --one-left the second control plane by name is left with an empty or a broken etcd, and the commands of docs/runbooks/control-plane-failure/recreate-a-cluster.md come first.

# shellcheck disable=SC2034
e2e_rebuild_names() {
  e2e_lost_cps
  B_CLUSTER=small B_CP_IP=10.32.1.10 B_WORKER_IP=10.32.1.11
  B_CLAIM=e2e-rebuild-claim B_FILE_VALUE=e2e-rebuild-file B_SECRET=e2e-rebuild-secret B_SECRET_VALUE=e2e-rebuild-value
  B_CERT=e2e-rebuild-cert B_ISSUER=e2e-rebuild-issuer
  B_LOST=("${E2E_CPS[@]}") B_LOST_HOSTS=("${E2E_CP_HOSTS[@]}")
  if [[ -n ${E2E_ONE_LEFT:-} ]]; then
    B_CP_IP=10.32.1.12 B_LOST=(small-cp-1 small-cp-3) B_LOST_HOSTS=(small-host small-host-3)
  fi
}

# What the cluster holds only in etcd, and a volume claim whose data is on the worker's disk.
e2e_rebuild_before() {
  e2e_runbook 'eval "$(autark8s cluster kubeconfig small)"
export TALOSCONFIG="$(autark8s cluster talosconfig small)"
talosctl -n '"$B_CP_IP"' etcd members
kubectl -n flux-system get kustomizations'
  e2e_voters "$B_CP_IP" "${E2E_CPS[@]}" || e2e_fail before "the cluster must start with these voting etcd members: ${E2E_CPS[*]}"
  e2e_layers_ready || e2e_fail before "every Flux layer must be Ready before the loss"
  kubectl --request-timeout=30s apply -f - <<YAML
apiVersion: v1
kind: PersistentVolume
metadata: {name: $B_CLAIM}
spec:
  capacity: {storage: 1Gi}
  accessModes: [ReadWriteOnce]
  persistentVolumeReclaimPolicy: Retain
  storageClassName: $B_CLAIM
  hostPath: {path: /var/$B_CLAIM, type: DirectoryOrCreate}
  nodeAffinity:
    required:
      nodeSelectorTerms:
        - matchExpressions: [{key: kubernetes.io/hostname, operator: In, values: [small-worker-1]}]
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: $B_CLAIM, namespace: default}
spec:
  accessModes: [ReadWriteOnce]
  storageClassName: $B_CLAIM
  resources: {requests: {storage: 1Gi}}
---
apiVersion: v1
kind: Pod
metadata: {name: $B_CLAIM, namespace: default}
spec:
  nodeName: small-worker-1
  automountServiceAccountToken: false
  securityContext: {runAsUser: 0}
  containers:
    - name: writer
      image: curlimages/curl:8.12.1
      command: [sh, -c, "echo $B_FILE_VALUE >/data/file && sleep 86400"]
      securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}, seccompProfile: {type: RuntimeDefault}}
      volumeMounts: [{name: data, mountPath: /data}]
  volumes: [{name: data, persistentVolumeClaim: {claimName: $B_CLAIM}}]
---
apiVersion: cert-manager.io/v1
kind: Issuer
metadata: {name: $B_ISSUER, namespace: default}
spec: {selfSigned: {}}
---
apiVersion: cert-manager.io/v1
kind: Certificate
metadata: {name: $B_CERT, namespace: default}
spec: {secretName: $B_CERT, commonName: e2e.example.invalid, issuerRef: {name: $B_ISSUER, kind: Issuer}}
YAML
  kubectl --request-timeout=30s -n default create secret generic "$B_SECRET" --from-literal=value="$B_SECRET_VALUE"
  e2e_wait 180 eval '[[ $(kubectl --request-timeout=30s -n default exec "$B_CLAIM" -- cat /data/file 2>/dev/null) == "$B_FILE_VALUE" ]]' || e2e_fail before "the claim's pod did not write its file"
  e2e_wait 180 eval '[[ $(kubectl --request-timeout=30s -n default get certificate "$B_CERT" -o jsonpath="{.status.conditions[?(@.type==\"Ready\")].status}") == True ]]' || e2e_fail before "cert-manager did not issue the certificate"
}

e2e_rebuild_destroy() {
  local -a E2E_CPS=("${B_LOST[@]}") E2E_CP_HOSTS=("${B_LOST_HOSTS[@]}")
  e2e_lose_cps
  rm -f "$TALOSCONFIG"
  e2e_runbook 'export TALOSCONFIG="$(autark8s cluster talosconfig '"$B_CLUSTER"')"'
  [[ -s $TALOSCONFIG ]] || e2e_fail down "cluster talosconfig did not make the talosconfig the run uses"
}

# The start of etcd's file is overwritten on the disk of the control plane that is left, and etcd can't open it.
e2e_rebuild_spoil() {
  e2e_select_host small-host-2
  e2e_host_ssh 'set -e
virsh destroy small-cp-2
disk=$(virsh vol-path small-cp-2-system --pool vms)
start=$(sfdisk -d "$disk" | sed -n "s/.*start= *\([0-9]*\),.*name=\"EPHEMERAL\".*/\1/p")
mount -o "loop,offset=$((start * 512))" "$disk" /mnt
dd if=/dev/zero of=/mnt/lib/etcd/member/snap/db bs=4096 count=64 conv=notrunc
umount /mnt
virsh start small-cp-2'
}

# e2e_etcd_cannot_start <service etcd>: "etcd can't start" of docs/troubleshooting/control-plane-failed.md.
e2e_etcd_cannot_start() {
  local state
  state=$(awk '$1 == "STATE" { print $2 }' <<<"$1")
  [[ $state == Failed || ($state == Waiting && $1 == *'going to restart forever'*) ]]
}

e2e_rebuild_cannot_start() {
  e2e_etcd_cannot_start "$(e2e_adopter timeout 20 talosctl -n "$B_CP_IP" service etcd 2>&1)"
}

# docs/runbooks/control-plane-failure/recreate-a-cluster.md up to its wipe, on a control plane whose etcd the run emptied or broke. In lost it is the restore page, which saves the file the same way.
e2e_rebuild_left() {
  local wipe="talosctl -n $B_CP_IP reset --graceful=false --reboot --system-labels-to-wipe=EPHEMERAL" goes_on=e2e_rebuild_cannot_start file
  [[ $E2E_ONE_LEFT == broken ]] || goes_on="e2e_etcd_waits $B_CP_IP"
  if ! e2e_broken "$E2E_STAGE:left"; then
    if [[ $E2E_ONE_LEFT == broken ]]; then e2e_rebuild_spoil; else e2e_adopter bash -c "$wipe"; fi
  fi
  # shellcheck disable=SC2086 # The words are a command and its argument.
  e2e_wait 180 $goes_on || e2e_fail left "the page sends the reader back before the wipe: etcd is not $E2E_ONE_LEFT: $(e2e_etcd_shown "$B_CP_IP")"
  e2e_runbook "talosctl -n $B_CP_IP service etcd" || true
  e2e_runbook "talosctl -n $B_CP_IP get etcdmembershipstatus" || true
  if [[ $E2E_ONE_LEFT == broken ]]; then
    sleep 60
    e2e_wait 30 e2e_rebuild_cannot_start || e2e_fail left "etcd can start after all, a minute later"
    e2e_runbook "talosctl -n $B_CP_IP logs etcd" | tail -n 5
    e2e_runbook 'folder="$(autark8s cluster runtime-folder small)" &&
  talosctl -n '"$B_CP_IP"' cp /var/lib/etcd/member/snap/db "$folder" &&
  ls -l "$folder/db"'
    file=$(e2e_adopter autark8s cluster runtime-folder small)/db
    [[ -s $file ]] || e2e_fail left "etcd's file was not saved"
  fi
  if [[ $E2E_STAGE == lost ]]; then e2e_wipe_etcd "$B_CP_IP"; else e2e_runbook "$wipe"; fi
  e2e_wait 300 e2e_etcd_waits "$B_CP_IP" || e2e_fail left "etcd must wait without data after the wipe: $(e2e_etcd_shown "$B_CP_IP")"
}

e2e_rebuild_sync_dry() {
  local -a E2E_CPS=("${B_LOST[@]}") E2E_CP_HOSTS=("${B_LOST_HOSTS[@]}")
  e2e_lost_cps_plan "$E2E_WORK/sync-rebuild.log"
}

e2e_rebuild_sync_apply() {
  e2e_runbook "autark8s cluster sync $B_CLUSTER --apply"
}

e2e_rebuild_etcd() {
  e2e_wait 300 e2e_etcd_waits "$B_CP_IP" || e2e_fail bootstrap "etcd must wait without data on the new VM: sync's apply did not bootstrap it ($(e2e_etcd_shown "$B_CP_IP"))"
  e2e_runbook "talosctl -n $B_CP_IP service etcd" || true
  e2e_runbook "talosctl -n $B_CP_IP get etcdmembershipstatus" || true
  if ! e2e_broken "$E2E_STAGE:etcd"; then
    e2e_runbook "talosctl -n $B_CP_IP bootstrap"
  fi
  rm -f "$KUBECONFIG"
  e2e_runbook 'eval "$(autark8s cluster kubeconfig '"$B_CLUSTER"')"'
  [[ -s $KUBECONFIG ]] || e2e_fail etcd "cluster kubeconfig did not make the kubeconfig the run uses"
  e2e_wait 300 kubectl --request-timeout=20s get --raw /readyz || e2e_fail etcd "the API does not answer within 5 minutes of the bootstrap"
  e2e_joined "$B_CP_IP" "${E2E_CPS[@]}" || e2e_fail etcd "etcd must have these voting members and no other after the bootstrap: ${E2E_CPS[*]}; it has: $(e2e_adopter talosctl -n "$B_CP_IP" etcd members 2>&1)"
  e2e_runbook_repeats 60 "kubectl get --raw /readyz
talosctl -n $B_CP_IP etcd members"
}

# e2e_rebuild_listed <node>...: the cluster lists each of these nodes.
e2e_rebuild_listed() {
  local nodes node
  nodes=$(kubectl --request-timeout=30s get nodes -o name) || return 1
  for node in "$@"; do
    [[ $'\n'$nodes$'\n' == *$'\n'"node/$node"$'\n'* ]] || return 1
  done
}

# The worker keeps its kubelet's client certificate, but its Node object is gone from the new etcd.
e2e_rebuild_worker() {
  e2e_wait 180 e2e_rebuild_listed "${E2E_CPS[@]}" || e2e_fail worker "not every control plane registered within 3 minutes: ${E2E_CPS[*]}"
  sleep 120
  e2e_say "finding: before the worker's kubelet restarts, the nodes are: $(kubectl --request-timeout=30s get nodes -o name | tr '\n' ' ')"
  e2e_runbook "kubectl get nodes"
  if ! e2e_broken "$E2E_STAGE:worker"; then
    e2e_runbook "talosctl -n $B_WORKER_IP service kubelet restart"
  fi
  e2e_wait 300 e2e_rebuild_listed "${E2E_CPS[@]}" small-worker-1 || e2e_fail worker "the worker did not register with the new control plane within 5 minutes"
  e2e_runbook "kubectl get nodes"
}

e2e_rebuild_flux() {
  e2e_runbook "autark8s cluster bootstrap $B_CLUSTER --apply"
  kubectl --request-timeout=30s -n flux-system create secret generic registry-root --from-file=ca.crt="$E2E_PROJECT/$E2E_ROOT_FILE"
}

e2e_judge_rebuild_nodes() {
  if e2e_broken "$E2E_STAGE:nodes"; then
    e2e_select_host small-host-2
    e2e_host_ssh virsh suspend small-worker-1
    kubectl --request-timeout=210s wait --for=condition=Ready=Unknown node/small-worker-1 --timeout=120s
  fi
  e2e_wait 300 e2e_nodes_ready || e2e_fail nodes "every node must be Ready after the rebuild"
}

e2e_judge_rebuild_flux() {
  if ! e2e_wait 1200 e2e_layers_ready; then
    kubectl --request-timeout=30s -n flux-system get kustomizations
    e2e_fail flux "the Flux layers did not become Ready from the project"
  fi
  if e2e_broken "$E2E_STAGE:flux"; then
    flux --timeout=5m suspend kustomization apps
  fi
  e2e_runbook "kubectl -n flux-system get kustomizations"
  e2e_layers_ready || e2e_fail flux "a layer is suspended or not Ready"
}

e2e_judge_rebuild_pods() {
  if e2e_broken "$E2E_STAGE:pods"; then
    kubectl --request-timeout=30s -n default run e2e-never-ready --image=registry.invalid/never:0 --restart=Never
  fi
  e2e_judge_pods_stay 600 e2e_pods_not_ready gone
  e2e_runbook "kubectl get pods -A"
}

# What the cluster held only in etcd is gone, read from the cluster: the objects, not the data on the worker's disk.
e2e_judge_rebuild_lost() {
  local name
  if e2e_broken "$E2E_STAGE:lost"; then
    kubectl --request-timeout=30s -n default create secret generic "$B_SECRET" --from-literal=value="$B_SECRET_VALUE"
  fi
  for name in pvc/$B_CLAIM pv/$B_CLAIM secret/$B_SECRET certificate/$B_CERT secret/$B_CERT; do
    [[ $(kubectl --request-timeout=30s -n default get "$name" 2>&1 || true) == *NotFound* ]] || e2e_fail lost "$name, made before the loss, is still there or could not be read"
  done
  e2e_say "finding: the volume claim, its volume, the Secret and the certificate with its Secret are gone from the cluster"
}

# The claim's data stays on the worker's disk: nothing points at it.
e2e_judge_rebuild_data() {
  local path=/var/$B_CLAIM/file
  if e2e_broken "$E2E_STAGE:data"; then
    path=/var/$B_CLAIM/other
  fi
  local out
  out=$(e2e_adopter talosctl -n "$B_WORKER_IP" read "$path" 2>&1) || e2e_fail data "the worker's disk could not be read at $path: $out"
  [[ $out == "$B_FILE_VALUE" ]] || e2e_fail data "the claim's file is not on the worker's disk"
}

e2e_judge_rebuild_sync() {
  if e2e_broken "$E2E_STAGE:sync"; then
    yq -i '.node_pools.worker.nodes.small-worker-1.vcpu = 3' "$E2E_PROJECT/topology/clusters/small.yaml"
  fi
  e2e_runbook "autark8s cluster sync $B_CLUSTER" | tee "$E2E_WORK/sync-after.log"
  e2e_plain "$E2E_WORK/sync-after.log"
  rg -q "^$B_CLUSTER matches its topology: nothing changed$" "$E2E_WORK/sync-after.log.plain" || e2e_fail sync "a sync after the rebuild changes something"
}

e2e_rebuild_stage() {
  local step
  e2e_rebuild_names
  export TALOSCONFIG
  TALOSCONFIG=$(e2e_adopter autark8s cluster talosconfig "$B_CLUSTER")
  e2e_step rebuild-before "$E2E_WORK/rebuild-before.log" e2e_rebuild_before
  e2e_step rebuild-destroy "$E2E_WORK/rebuild-destroy.log" e2e_rebuild_destroy
  [[ -z ${E2E_ONE_LEFT:-} ]] || e2e_step rebuild-left "$E2E_WORK/rebuild-left.log" e2e_rebuild_left
  e2e_step rebuild-sync-dry "$E2E_WORK/rebuild-sync-dry.log" e2e_rebuild_sync_dry
  cat "$E2E_WORK/rebuild-sync-dry.log" >&2
  e2e_step rebuild-sync-apply "$E2E_WORK/rebuild-sync-apply.log" e2e_rebuild_sync_apply
  e2e_step rebuild-etcd "$E2E_WORK/rebuild-etcd.log" e2e_rebuild_etcd
  [[ $E2E_THREE != true ]] || e2e_step rebuild-join "$E2E_WORK/rebuild-join.log" e2e_judge_etcd join
  e2e_step rebuild-worker "$E2E_WORK/rebuild-worker.log" e2e_rebuild_worker
  e2e_step rebuild-flux-bootstrap "$E2E_WORK/rebuild-flux-bootstrap.log" e2e_rebuild_flux
  for step in nodes flux pods lost data sync; do
    e2e_step "rebuild-$step" "$E2E_WORK/rebuild-$step.log" "e2e_judge_rebuild_$step"
  done
  e2e_say "rebuild: every step passed"
}
