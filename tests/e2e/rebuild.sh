#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run after the cluster stage passes. It destroys the VM and the volumes of the small cluster's only control plane
# and makes the cluster usable again from the project alone, with the commands of docs/runbooks/recover-every-control-plane-without-a-snapshot.md,
# in the run's copy. Each runbook command runs as the adopter (e2e_runbook) and is printed first, so a step's log shows the commands
# in the order the page gives them. What the cluster held only in etcd is read afterwards, not assumed.

# shellcheck disable=SC2034
e2e_rebuild_names() {
  B_CLUSTER=small B_CP=small-cp-1 B_CP_IP=10.32.1.10 B_HOST=small-host B_WORKER_IP=10.32.1.11
  B_CLAIM=e2e-rebuild-claim B_FILE_VALUE=e2e-rebuild-file B_SECRET=e2e-rebuild-secret B_SECRET_VALUE=e2e-rebuild-value
  B_CERT=e2e-rebuild-cert B_ISSUER=e2e-rebuild-issuer
}

e2e_rebuild_etcd_state() {
  e2e_adopter talosctl -n "$B_CP_IP" service etcd | awk '$1 == "STATE" { print $2 }'
}

# What the cluster holds only in etcd, and a volume claim whose data is on the worker's disk.
e2e_rebuild_before() {
  e2e_runbook 'eval "$(autark8s cluster kubeconfig small)"
export TALOSCONFIG="$(autark8s cluster talosconfig small)"
talosctl -n '"$B_CP_IP"' etcd members
kubectl -n flux-system get kustomizations'
  [[ $(e2e_adopter talosctl -n "$B_CP_IP" etcd members | awk 'NR > 1 { print $3, $NF }') == "$B_CP false" ]] || e2e_fail before "the cluster must start with one etcd member, $B_CP"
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
  if ! e2e_broken rebuild:down; then
    e2e_destroy_vm "$B_HOST" "$B_CP"
  fi
  e2e_select_host "$B_HOST"
  local listing
  listing=$(e2e_host_ssh virsh list --all --name) || e2e_fail down "could not list the VMs of $B_HOST"
  ! rg -qx "$B_CP" <<<"$listing" || e2e_fail down "$B_CP's VM is still defined on $B_HOST"
  ! kubectl --request-timeout=20s get --raw /readyz >/dev/null 2>&1 || e2e_fail down "the API still answers with the control plane gone"
  e2e_runbook 'export KUBECONFIG=/dev/null TALOSCONFIG=/dev/null
config="$(autark8s cluster talosconfig '"$B_CLUSTER"')" &&
  export TALOSCONFIG="$config"'
}

# Nothing is applied: the dry run shows whether sync would bootstrap an empty etcd, and what it makes again.
e2e_rebuild_sync_dry() {
  if e2e_broken rebuild:bootstrap; then
    e2e_adopter autark8s cluster tofu "$B_CLUSTER" -- taint module.cluster.module.talos_cluster.talos_cluster.this
  fi
  local dry=$E2E_WORK/sync-rebuild.log
  e2e_runbook "autark8s cluster sync $B_CLUSTER" >"$dry"
  cat "$dry"
  e2e_plain "$dry"
  rg -q '^Plan: ' "$dry.plain" || e2e_fail bootstrap "sync printed no plan"
  rg -q "module\.host\[\"$B_HOST\"\]\.module\.vm\[\"$B_CP\"\]\.libvirt_domain\.this will be created" "$dry.plain" || e2e_fail bootstrap "the plan does not make $B_CP's VM again"
  if rg -q '^ *# [^ ]*talos_cluster\.this .*(replaced|created)' "$dry.plain"; then
    e2e_fail bootstrap "sync's plan bootstraps a new etcd (talos_cluster is created or replaced)"
  fi
  rg -q "module\.host\[\"$B_HOST\"\]\.module\.vm\[\"$B_CP\"\]\.libvirt_volume\.system_controlplane\[0\] will be created" "$dry.plain" || e2e_fail bootstrap "the plan does not make $B_CP's system volume again"
  rg -q "module\.host\[\"$B_HOST\"\]\.module\.vm\[\"$B_CP\"\]\.libvirt_volume\.config_iso will be created" "$dry.plain" || e2e_fail bootstrap "the plan does not make $B_CP's config ISO again"
  rg -q '^Note: Objects have changed outside of OpenTofu' "$dry.plain" || e2e_fail bootstrap "sync's refresh did not find the VM and its volumes gone"
  e2e_say "finding: sync's plan makes the VM and its volumes again, and leaves talos_cluster alone:"
  rg -n '^Plan:|will be (created|updated|destroyed|replaced)' "$dry.plain" || true
}

e2e_rebuild_etcd() {
  e2e_runbook "autark8s cluster sync $B_CLUSTER --apply"
  e2e_wait 300 eval '[[ $(e2e_rebuild_etcd_state) == Preparing ]]' || e2e_fail bootstrap "etcd must be Preparing on the new VM: sync's apply did not bootstrap it ($(e2e_rebuild_etcd_state || true))"
  e2e_runbook "talosctl -n $B_CP_IP service etcd"
  if ! e2e_broken rebuild:etcd; then
    e2e_runbook "talosctl -n $B_CP_IP bootstrap"
  fi
  rm -f "$KUBECONFIG"
  e2e_runbook 'export KUBECONFIG=/dev/null
eval "$(autark8s cluster kubeconfig '"$B_CLUSTER"')"'
  [[ -s $KUBECONFIG ]] || e2e_fail etcd "cluster kubeconfig did not make the kubeconfig the run uses"
  e2e_wait 300 kubectl --request-timeout=20s get --raw /readyz || e2e_fail etcd "the API does not answer within 5 minutes of the bootstrap"
  e2e_runbook "kubectl get --raw /readyz
talosctl -n $B_CP_IP etcd members"
  [[ $(e2e_adopter talosctl -n "$B_CP_IP" etcd members | awk 'NR > 1 { print $3, $NF }') == "$B_CP false" ]] || e2e_fail etcd "etcd must have one member, $B_CP"
}

# The worker keeps its kubelet's client certificate, but its Node object is gone from the new etcd.
e2e_rebuild_worker() {
  e2e_wait 180 eval '[[ $(kubectl --request-timeout=30s get nodes -o name | wc -l) -ge 1 ]]' || e2e_fail worker "the control plane did not register"
  sleep 120
  e2e_say "finding: before the worker's kubelet restarts, the nodes are: $(kubectl --request-timeout=30s get nodes -o name | tr '\n' ' ')"
  e2e_runbook "kubectl get nodes"
  if ! e2e_broken rebuild:worker; then
    e2e_runbook "talosctl -n $B_WORKER_IP service kubelet restart"
  fi
  e2e_wait 300 eval '[[ $(kubectl --request-timeout=30s get nodes -o name | wc -l) == 2 ]]' || e2e_fail worker "the worker did not register with the new control plane within 5 minutes"
  e2e_runbook "kubectl get nodes"
}

e2e_rebuild_flux() {
  e2e_runbook "autark8s cluster bootstrap $B_CLUSTER --apply"
  kubectl --request-timeout=30s -n flux-system create secret generic registry-root --from-file=ca.crt="$E2E_PROJECT/$E2E_ROOT_FILE"
}

e2e_judge_rebuild_nodes() {
  if e2e_broken rebuild:nodes; then
    e2e_select_host small-host-2
    e2e_host_ssh virsh suspend small-worker-1
    kubectl --request-timeout=210s wait --for=condition=Ready=Unknown node/small-worker-1 --timeout=120s
  fi
  e2e_wait 300 e2e_nodes_ready || e2e_fail nodes "both nodes must be Ready after the rebuild"
}

e2e_judge_rebuild_flux() {
  if ! e2e_wait 1200 e2e_layers_ready; then
    kubectl --request-timeout=30s -n flux-system get kustomizations
    e2e_fail flux "the Flux layers did not become Ready from the project"
  fi
  if e2e_broken rebuild:flux; then
    flux --timeout=5m suspend kustomization apps
  fi
  e2e_runbook "kubectl -n flux-system get kustomizations"
  e2e_layers_ready || e2e_fail flux "a layer is suspended or not Ready"
}

e2e_judge_rebuild_pods() {
  if e2e_broken rebuild:pods; then
    kubectl --request-timeout=30s -n default run e2e-never-ready --image=registry.invalid/never:0 --restart=Never
  fi
  e2e_wait 600 e2e_pods_ready || e2e_fail pods "a pod is not Running or Completed 10 minutes after the rebuild"
  local restarts
  restarts=$(e2e_container_restarts)
  sleep 60
  [[ $(e2e_container_restarts) == "$restarts" ]] && e2e_pods_ready || e2e_fail pods "a pod restarted or stopped being ready in the minute after the pods were ready"
  e2e_runbook "kubectl get pods -A"
}

# What the cluster held only in etcd is gone, read from the cluster: the objects, not the data on the worker's disk.
e2e_judge_rebuild_lost() {
  local name
  if e2e_broken rebuild:lost; then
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
  if e2e_broken rebuild:data; then
    path=/var/$B_CLAIM/other
  fi
  local out
  out=$(e2e_adopter talosctl -n "$B_WORKER_IP" read "$path" 2>&1) || e2e_fail data "the worker's disk could not be read at $path: $out"
  [[ $out == "$B_FILE_VALUE" ]] || e2e_fail data "the claim's file is not on the worker's disk"
}

e2e_judge_rebuild_sync() {
  if e2e_broken rebuild:sync; then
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
  e2e_step rebuild-sync-dry "$E2E_WORK/rebuild-sync-dry.log" e2e_rebuild_sync_dry
  cat "$E2E_WORK/rebuild-sync-dry.log" >&2
  e2e_step rebuild-etcd "$E2E_WORK/rebuild-etcd.log" e2e_rebuild_etcd
  e2e_step rebuild-worker "$E2E_WORK/rebuild-worker.log" e2e_rebuild_worker
  e2e_step rebuild-flux-bootstrap "$E2E_WORK/rebuild-flux-bootstrap.log" e2e_rebuild_flux
  for step in nodes flux pods lost data sync; do
    e2e_step "rebuild-$step" "$E2E_WORK/rebuild-$step.log" "e2e_judge_rebuild_$step"
  done
  e2e_say "rebuild: every step passed"
}
