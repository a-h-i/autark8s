#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run. The run's copy gets a second worker, and each worker a data disk on a drive of its own. After the
# cluster stage it removes the second worker with the commands of docs/procedures/remove-a-worker.md, and, where that worker was alone on its
# host, takes the host out of the cluster with those of docs/procedures/take-a-host-out-of-a-cluster.md
# and removes its files as docs/runbooks/retire-a-host.md does. Each command of a page runs as the adopter
# (e2e_runbook) and is printed first. The judgements of move.sh and move3.sh that hold for this run are theirs.
#   small-host    small-cp-1, 8 GiB server. In the stage worker-shared small-worker-2 is here too, on a 16 GiB server, and there is no third host
#   small-host-2  small-worker-1, which stays, 16 GiB server, data disk `fast` on an SSD
#   small-host-3  small-worker-2, which leaves, 8 GiB server, data disk `bulk` on an HDD
# `bulk` sorts before `fast`, so the lvmd of the worker that stays gets another name, and so another pod, when the other leaves.

e2e_worker_names() {
  W_GONE=small-worker-2 W_GONE_HOST=small-host-3 W_GONE_DISK=bulk W_GONE_CLASS=hdd-encrypted
  W_STAYS=small-worker-1 W_STAYS_DISK=fast W_CLUSTER=small W_VALUE=e2e-worker-value
  W_ALONE=true
  W_BRIDGE=br-vlan4000 W_PORT=vlan4000 W_OUT_BRIDGE=br-out-1
  if [[ ${E2E_STAGE:-} == worker-shared ]]; then
    W_ALONE=false W_GONE_HOST=small-host
  fi
  export E2E_NODES='["small-cp-1","small-worker-1","small-worker-2"]'
}

e2e_worker_project() {
  e2e_extra_hosts
  W_GONE=$W_GONE W_GONE_HOST=$W_GONE_HOST yq -i '
    .hosts = (.hosts + [strenv(W_GONE_HOST)] | unique) |
    .node_pools.worker.nodes[strenv(W_GONE)] = {"host": strenv(W_GONE_HOST), "vcpu": 2, "cpu_pool": "shared", "cpu_shares": 1024,
      "memory_mib": 6144, "storage_pool": "vms", "system_disk_gib": 20, "ip_last_octet": 12}' "$E2E_PROJECT/topology/clusters/small.yaml"
  git -C "$E2E_PROJECT" add -A
}

e2e_worker_disks() {
  e2e_data_disk "$W_STAYS" "$W_STAYS_DISK" 20
  e2e_data_disk "$W_GONE" "$W_GONE_DISK" 20
  git -C "$E2E_PROJECT" add -A
}

# The judgements of what the page's commands print: each prints why the page stops there, and nothing when it goes on.

# e2e_worker_volumes_left <lists> <storage classes> <worker>: the lines of step 3's lists that count, and those the reader has to inspect. A volume counts
# when its affinity is one term with the worker alone; a claim when its volume does, or its class is TopoLVM's, which is how TopoLVM picks what it deletes.
e2e_worker_volumes_left() {
  awk -v worker="$3" '
    FNR == NR { provisioner[$1] = $2 == "(default)" ? $3 : $2; next }
    { last = $0 }
    $0 == "all lists read" { next }
    $1 == "PersistentVolume" && NF == 8 && $7 == "operator:In" && $8 == "values:[" worker "]]]]]" { counts[$2] = 1 }
    $1 == "PersistentVolume" && !($2 in counts) {
      where = ""
      for (i = 6; i <= NF; i++) where = where " " $i " "
      gsub(/[^A-Za-z0-9._-]/, " ", where)
      if (index(where, " " worker " ")) print "inspect: " $1 " " $2
      next
    }
    $1 != "PersistentVolume" && $NF != worker { next }
    $1 == "PersistentVolumeClaim" && !($4 in counts) && provisioner[$5] != "topolvm.io" { next }
    { print "left: " $1 " " ($1 == "LogicalVolume" || $3 == "<none>" ? "" : $3 "/") $2 }
    END { if (last != "all lists read") print "a list failed or was cut short" }' <(printf '%s\n' "$2") <(printf '%s\n' "$1")
}

# e2e_worker_plan_refused <sync without colours> <host> <worker> <alone on its host: true|false> <data disk...>: what keeps step 6 from answering yes.
# The changes must be the page's, no more and no fewer.
e2e_worker_plan_refused() {
  local plan=$1 host="module.host[\"$2\"]" worker=$3 alone=$4 vm want got disk
  shift 4
  vm="$host.module.vm[\"$worker\"]"
  want=$(
    echo "module.cluster.module.talos_cluster.terraform_data.vms will be updated in-place"
    printf '%s will be destroyed\n' "module.cluster.module.talos_cluster.talos_machine.this[\"$worker\"]" "$vm.libvirt_domain.this" \
      "$vm.libvirt_volume.system[0]" "$vm.libvirt_volume.config_iso" "$vm.terraform_data.config_iso"
    for disk in "$@"; do
      echo "$vm.libvirt_volume.data[\"$disk\"] will be destroyed"
    done
    [[ $alone == false ]] || printf '%s will be destroyed\n' "$host.libvirt_network.out" "$host.libvirt_volume.talos_iso"
  )
  want=$(LC_ALL=C sort <<<"$want")
  got=$(sed -n 's/^  # \([a-z].*\)$/\1/p' "$plan" | LC_ALL=C sort)
  LC_ALL=C comm -13 <(echo "$want") <(echo "$got") | sed '/^$/d; s/^/unexpected: /'
  LC_ALL=C comm -23 <(echo "$want") <(echo "$got") | sed 's/^/missing: /'
  grep -q "^Plan: 0 to add, 1 to change, $(grep -c 'will be destroyed$' <<<"$want") to destroy\." "$plan" || echo "the plan's totals are not the page's"
  grep -E '^(dns: )?would ' "$plan" || true
}

# e2e_worker_node_unfit <node as JSON>: why the Node object is not one TopoLVM still has to clean up.
e2e_worker_node_unfit() {
  case $(jq -r '.metadata | .name != null and any(.finalizers[]?; . == "topolvm.io/node")' <<<"$1" 2>/dev/null) in
    true) ;;
    false) echo "the Node object has no finalizer topolvm.io/node" ;;
    *) echo "the Node object cannot be read" ;;
  esac
}

# Step 3's lists, as the page gives them.
W_LISTS='lists="$(
  kubectl get pv --no-headers -o "custom-columns=KIND:.kind,NAME:.metadata.name,NAMESPACE:.spec.claimRef.namespace,CLAIM:.spec.claimRef.name,CLASS:.spec.storageClassName,NODE:.spec.nodeAffinity.required.nodeSelectorTerms" &&
    kubectl get pvc -A --no-headers -o "custom-columns=KIND:.kind,NAME:.metadata.name,NAMESPACE:.metadata.namespace,VOLUME:.spec.volumeName,CLASS:.spec.storageClassName,NODE:.metadata.annotations.volume\.kubernetes\.io/selected-node" &&
    crd="$(kubectl get crd logicalvolumes.topolvm.io --ignore-not-found -o name)" &&
    { [ -z "$crd" ] || kubectl get logicalvolumes.topolvm.io --no-headers -o "custom-columns=KIND:.kind,NAME:.metadata.name,NODE:.spec.nodeName"; }
)" && { printf "%s\n" "$lists" | grep -wF -- "<worker>" || [ $? = 1 ]; } && echo "all lists read"'

e2e_worker_ask_volumes() {
  local lists classes
  lists=$(e2e_runbook "${W_LISTS//<worker>/$W_GONE}") || true
  classes=$(e2e_runbook "kubectl get storageclass") || echo "the storage classes cannot be read"
  printf '%s\n' "$lists" "$classes" >&2
  e2e_worker_volumes_left "$(sed '/^\$ /,/^)" && /d' <<<"$lists")" "$classes" "$W_GONE"
}

# A pod that keeps a file on a volume of the class any-disk. The app of the leaving worker prefers it, so it can start elsewhere, and has a second volume.
e2e_worker_app() {
  local name=$1 node=$2 claims=("${@:3}") claim
  {
    cat <<YAML
apiVersion: apps/v1
kind: StatefulSet
metadata: {name: $name, namespace: default}
spec:
  serviceName: $name
  selector: {matchLabels: {app: $name}}
  template:
    metadata: {labels: {app: $name}}
    spec:
      affinity:
        nodeAffinity:
          preferredDuringSchedulingIgnoredDuringExecution:
            - weight: 100
              preference: {matchExpressions: [{key: kubernetes.io/hostname, operator: In, values: [$node]}]}
      automountServiceAccountToken: false
      terminationGracePeriodSeconds: 1
      securityContext: {runAsNonRoot: true, runAsUser: 100, fsGroup: 101, seccompProfile: {type: RuntimeDefault}}
      containers:
        - name: writer
          image: curlimages/curl:8.12.1
          command: [sleep, "86400"]
          securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}
          volumeMounts:
YAML
    for claim in "${claims[@]}"; do
      echo "            - {name: $claim, mountPath: /$claim}"
    done
    echo '  volumeClaimTemplates:'
    for claim in "${claims[@]}"; do
      printf '    - {metadata: {name: %s}, spec: {accessModes: [ReadWriteOnce], storageClassName: any-disk, resources: {requests: {storage: 1Gi}}}}\n' "$claim"
    done
  } | kubectl --request-timeout=30s apply -f -
}

e2e_worker_pod_node() {
  kubectl --request-timeout=30s -n default get pod "$1" -o jsonpath='{.spec.nodeName}'
}

# The node a claim's volume was made for.
e2e_worker_claim_node() {
  kubectl --request-timeout=30s -n default get pvc "$1" -o json | jq -r '.metadata.annotations["volume.kubernetes.io/selected-node"]'
}

# e2e_worker_waits <pod as JSON> <claim...>: why the pod is not one that waits for these volumes with no node of its own.
e2e_worker_waits() {
  local claims
  claims=$(printf '%s\n' "${@:2}" | jq -R . | jq -sc sort)
  jq -nr --argjson claims "$claims" --argjson pod "$1" '$pod |
    if .status.phase != "Pending" then "the pod is \(.status.phase), not Pending" else empty end,
    if .spec.nodeName then "the pod has the node \(.spec.nodeName)" else empty end,
    if ([.spec.volumes[]?.persistentVolumeClaim.claimName | values] | sort) != $claims then "the pod does not name the claims" else empty end,
    if any(.status.conditions[]?; .type == "PodScheduled" and .status == "False") then empty else "the scheduler has not refused the pod" end' 2>/dev/null \
    || echo "the pod cannot be read"
}

# The pod's UID, its container's restarts and its file.
e2e_worker_kept() {
  kubectl --request-timeout=30s -n default get pod e2e-stays-0 -o jsonpath='{.metadata.uid} {.status.containerStatuses[0].restartCount}{"\n"}' \
    && kubectl --request-timeout=30s -n default exec e2e-stays-0 -- cat /data/file \
    && kubectl --request-timeout=30s -n default exec e2e-stays-0 -- grep ' /data ' /proc/mounts
}

e2e_worker_lvmd() {
  kubectl --request-timeout=30s -n topolvm-system get pods -l app.kubernetes.io/component=lvmd --field-selector "spec.nodeName=$W_STAYS" -o json \
    | jq -er '.items | select(length == 1) | .[0] | select(any(.status.conditions[]; .type == "Ready" and .status == "True")) | .metadata.uid'
}

# What the host of the leaving worker has beside it: its running VMs with their IDs, which a restart changes, its networks and its volumes.
e2e_worker_host_rest() {
  local listing
  e2e_select_host "$W_GONE_HOST"
  listing=$(e2e_host_ssh 'set -e; virsh list --all; virsh net-list --all; pools=$(virsh pool-list --all --name); for pool in $pools; do virsh vol-list "$pool"; done; lvs --noheadings -o vg_name,lv_name') || return 1
  awk -v gone="$W_GONE" 'index($0, gone) == 0 && !/^[ -]*$/ { $1 = $1; print }' <<<"$listing" | LC_ALL=C sort
}

# Both workers serve their data disk; each has an app with a volume, and the leaving one also a volume that outlives its claim.
e2e_worker_before() {
  local pod volume
  e2e_layers_ready || e2e_fail before "every Flux layer must be Ready"
  # The cluster stage deletes this pod without waiting, and a drain refuses a pod that no controller owns.
  kubectl --request-timeout=130s -n default wait --for=delete pod/e2e-bundle --timeout=120s
  kubectl --request-timeout=330s -n topolvm-system rollout status daemonset -l app.kubernetes.io/component=lvmd --timeout=300s
  kubectl --request-timeout=30s get storageclass "$W_GONE_CLASS"
  for pod in "$W_STAYS/$W_STAYS_DISK" "$W_GONE/$W_GONE_DISK"; do
    e2e_wait 180 eval "kubectl --request-timeout=30s get node ${pod%/*} -o json | jq -e '.metadata.annotations[\"capacity.topolvm.io/${pod#*/}\"] | tonumber > 0'" \
      || e2e_fail before "${pod%/*} publishes no free space for ${pod#*/}"
  done
  e2e_worker_app e2e-stays "$W_STAYS" data
  e2e_worker_app e2e-leaves "$W_GONE" data kept
  kubectl --request-timeout=330s -n default rollout status statefulset/e2e-stays statefulset/e2e-leaves --timeout=300s
  [[ $(e2e_worker_pod_node e2e-stays-0) == "$W_STAYS" ]] || e2e_fail before "e2e-stays-0 must run on $W_STAYS"
  [[ $(e2e_worker_pod_node e2e-leaves-0) == "$W_GONE" ]] || e2e_fail before "e2e-leaves-0 must run on $W_GONE"
  [[ $(e2e_worker_claim_node data-e2e-leaves-0) == "$W_GONE" ]] || e2e_fail before "the claim of e2e-leaves-0 must choose $W_GONE"
  kubectl --request-timeout=30s -n default exec e2e-stays-0 -- sh -c "echo $W_VALUE >/data/file && sync /data/file"
  volume=$(kubectl --request-timeout=30s -n default get pvc kept-e2e-leaves-0 -o jsonpath='{.spec.volumeName}')
  kubectl --request-timeout=30s patch pv "$volume" -p '{"spec":{"persistentVolumeReclaimPolicy":"Retain"}}'
  e2e_worker_kept >"$E2E_WORK/worker-kept.before"
  e2e_worker_host_rest >"$E2E_WORK/worker-host.before"
  e2e_worker_lvmd >"$E2E_WORK/worker-lvmd.before"
}

# Step 1 of the page.
e2e_worker_files() {
  NODE=$W_GONE yq -i 'del(.node_pools[].nodes[strenv(NODE)])' "$E2E_PROJECT/topology/clusters/small.yaml"
  e2e_runbook "autark8s cluster sync $W_CLUSTER --files-only
autark8s check --only topology-schema --only host-capacity --only cluster-files --only kustomize"
  ! rg "$W_GONE_CLASS|$W_GONE" "$E2E_PROJECT/kubernetes/small" || e2e_fail files "the generated files still name $W_GONE or its class"
  git -C "$E2E_PROJECT" add -A
  git -C "$E2E_PROJECT" -c user.name=e2e -c user.email=e2e@example.invalid commit -qm "Remove a worker"
}

# Step 2 of the page. An app that prefers the cordoned worker, as e2e-leaves does, starts elsewhere, and so does its claim.
e2e_worker_cordon() {
  local pod
  pod=$(kubectl --request-timeout=30s -n default get pod e2e-leaves-0 -o jsonpath='{.metadata.uid}')
  e2e_runbook "eval \"\$(autark8s cluster kubeconfig $W_CLUSTER)\"
kubectl cordon $W_GONE
kubectl get nodes"
  e2e_worker_ask_volumes >"$E2E_WORK/worker-lists.cordoned"
  e2e_worker_app e2e-late "$W_GONE" data
  kubectl --request-timeout=330s -n default rollout status statefulset/e2e-late --timeout=300s
  kubectl --request-timeout=30s -n default get pods,pvc -o wide
  [[ $(e2e_worker_claim_node data-e2e-late-0) == "$W_STAYS" ]] || e2e_fail cordon "a claim made after the cordon must choose $W_STAYS"
  [[ $(e2e_worker_pod_node e2e-late-0) == "$W_STAYS" ]] || e2e_fail cordon "a pod made after the cordon must run on $W_STAYS"
  e2e_worker_ask_volumes | diff "$E2E_WORK/worker-lists.cordoned" - || e2e_fail cordon "the lists of $W_GONE changed after the cordon"
  [[ $(kubectl --request-timeout=30s -n default get pod e2e-leaves-0 -o jsonpath='{.metadata.uid} {.status.phase}') == "$pod Running" ]] \
    || e2e_fail cordon "e2e-leaves-0 must run on through the cordon"
}

# Step 3 of the page: the lists name each claim, volume and record while the pods still run.
e2e_worker_lists() {
  local left
  left=$(e2e_worker_ask_volumes)
  [[ $(rg -c '^left: PersistentVolumeClaim default/(data|kept)-e2e-leaves-0$' <<<"$left") == 2 && $(rg -c '^left: PersistentVolume default/pvc-' <<<"$left") == 2
    && $(rg -c '^left: LogicalVolume pvc-' <<<"$left") == 2 && $(wc -l <<<"$left") == 6 ]] || e2e_fail lists "the lists must stop at two claims, two volumes and two records; they stop at: $left"
}

e2e_worker_leaves_waits() {
  local pod
  pod=$(kubectl --request-timeout=30s -n default get pod e2e-leaves-0 -o json) || return 1
  [[ -z $(e2e_worker_waits "$pod" data-e2e-leaves-0 kept-e2e-leaves-0) ]]
}

# Step 4 of the page.
e2e_worker_drain() {
  e2e_runbook "kubectl drain $W_GONE --ignore-daemonsets --delete-emptydir-data --timeout=10m" || e2e_fail drain "the drain did not finish"
  e2e_wait 120 e2e_worker_leaves_waits || e2e_fail drain "e2e-leaves-0 must wait as Pending, with its claims and no node"
}

# Step 5 of the page: the lists stop the reader until each claim, volume and record is gone. Each claim goes while its pod still waits for it.
e2e_worker_delete() {
  local left volume claim uid now start
  volume=$(kubectl --request-timeout=30s -n default get pvc kept-e2e-leaves-0 -o jsonpath='{.spec.volumeName}')
  for claim in data-e2e-leaves-0 kept-e2e-leaves-0; do
    e2e_worker_leaves_waits || e2e_fail delete "e2e-leaves-0 must still wait when $claim is deleted"
    uid=$(kubectl --request-timeout=30s -n default get pvc "$claim" -o jsonpath='{.metadata.uid}')
    start=$SECONDS
    e2e_runbook "kubectl -n default delete pvc $claim --timeout=60s" || e2e_fail delete "$claim was not gone within a minute, while its pod waits"
    echo "$claim was gone after $((SECONDS - start)) s"
    now=$(kubectl --request-timeout=30s -n default get pvc "$claim" --ignore-not-found -o jsonpath='{.metadata.uid}') || e2e_fail delete "$claim cannot be read"
    [[ $now != "$uid" ]] || e2e_fail delete "$claim is still there after its deletion"
  done
  kubectl --request-timeout=30s -n default get pods,pvc -o wide
  e2e_wait 120 eval '[[ $(e2e_worker_ask_volumes 2>/dev/null | wc -l) == 2 ]]' || true
  left=$(e2e_worker_ask_volumes)
  [[ $left == "left: PersistentVolume default/$volume"$'\n'"left: LogicalVolume $volume" ]] || e2e_fail delete "with the claims deleted, the lists must stop at the volume that is kept and its record; they stop at: $left"
  e2e_runbook "kubectl delete pv $volume"
  left=$(e2e_worker_ask_volumes)
  [[ $left == "left: LogicalVolume $volume" ]] || e2e_fail delete "with the volume deleted, the lists must stop at its record; they stop at: $left"
  e2e_runbook "kubectl delete logicalvolumes.topolvm.io $volume"
  left=$(e2e_worker_ask_volumes)
  [[ -z $left ]] || e2e_fail delete "with each deleted, the page still stops at: $left"
}

# e2e_worker_extents: the volume group, extent count and extents of each of the leaving worker's volumes, a line for each segment.
e2e_worker_extents() {
  e2e_host_ssh lvs --noheadings -o vg_name,seg_size_pe,seg_pe_ranges -S "lv_name=~^$W_GONE-" | sed 's/^ *//'
}

# e2e_worker_readable <extents>: how many bytes other than zero a new volume on each line's extents reads.
e2e_worker_readable() {
  e2e_host_ssh bash -euo pipefail -s <<SH
while read -r group size extents; do
  lvcreate -qq -y -Wn -Zn -n e2e-next -l "\$size" "\$group" "\$extents" </dev/null
  tr -d '\\0' <"/dev/\$group/e2e-next" | wc -c
  lvremove -qq -f "\$group/e2e-next" </dev/null
done <<'EXTENTS'
$1
EXTENTS
SH
}

# The next volume on the leaving worker's extents reads zeros only.
e2e_judge_worker_overwritten() {
  local extents=$1 bytes
  bytes=$(e2e_worker_readable "$extents") || e2e_fail overwritten "cannot read the extents again"
  printf 'extents:\n%s\nbytes that are not zero in a new volume there:\n%s\n' "$extents" "$bytes"
  [[ -n $bytes && $(sort -u <<<"$bytes") == 0 ]] || e2e_fail overwritten "a new volume on $W_GONE_HOST can read what $W_GONE wrote"
}

# Step 6 of the page. The stage has no terminal: it judges the plan of the dry run, then applies, and judges the plan that was applied.
e2e_worker_sync() {
  local dry=$E2E_WORK/sync-worker.log applied=$E2E_WORK/sync-worker-apply.log stops extents
  e2e_select_host "$W_GONE_HOST"
  extents=$(e2e_worker_extents) || e2e_fail overwritten "cannot list the volumes of $W_GONE"
  [[ $(wc -l <<<"$extents") -ge 2 ]] || e2e_fail overwritten "$W_GONE should have two volumes: $extents"
  e2e_runbook "autark8s cluster sync $W_CLUSTER --verbose" >"$dry"
  cat "$dry"
  e2e_plain "$dry"
  stops=$(e2e_worker_plan_refused "$dry.plain" "$W_GONE_HOST" "$W_GONE" "$W_ALONE" "$W_GONE_DISK")
  [[ -z $stops ]] || e2e_fail sync "step 6 answers no to this plan: $stops"
  e2e_runbook "autark8s cluster sync $W_CLUSTER --verbose --apply" >"$applied" || e2e_fail sync "the apply failed, and the page stops here (log $applied)"
  cat "$applied"
  e2e_plain "$applied"
  stops=$(e2e_worker_plan_refused "$applied.plain" "$W_GONE_HOST" "$W_GONE" "$W_ALONE" "$W_GONE_DISK")
  [[ -z $stops ]] || e2e_fail sync "the plan that was applied is not the one the page answers yes to: $stops"
  e2e_judge_worker_overwritten "$extents"
}

# Step 7 of the page: the Node object goes, and only then the push.
e2e_worker_node() {
  local stops left
  stops=$(e2e_worker_node_unfit "$(kubectl --request-timeout=30s get node "$W_GONE" -o json)")
  [[ -z $stops ]] || e2e_fail node "$stops"
  e2e_runbook "kubectl delete node $W_GONE --timeout=5m" || e2e_fail node "the deletion of $W_GONE stalled, and the page stops before the push"
  left=$(kubectl --request-timeout=30s get node "$W_GONE" --ignore-not-found -o name) || e2e_fail node "the cluster's nodes cannot be read"
  [[ -z $left ]] || e2e_fail node "$W_GONE is still a node after its deletion"
  [[ -z $(git -C "$E2E_PROJECT" status --short) ]] || e2e_fail node "the syncs left the project with changes that are not committed"
  e2e_git -C "$E2E_PROJECT" push -q "$(yq -er .repo.url "$E2E_PROJECT/autark8s.yaml")" HEAD:refs/heads/main
}

# Flux took the pushed commit by itself, and every layer is Ready.
e2e_worker_flux_at_push() {
  kubectl --request-timeout=30s -n flux-system get kustomization flux-system -o json \
    | jq -e --arg commit "$(git -C "$E2E_PROJECT" rev-parse HEAD)" '.status.lastAppliedRevision | endswith(":" + $commit)' && e2e_layers_ready
}

# The other VM of the cluster on that host ran through, and it keeps the network, the Talos ISO and its volumes.
e2e_judge_worker_host_kept() {
  e2e_worker_host_rest >"$E2E_WORK/worker-host.after" || e2e_fail host "$W_GONE_HOST cannot be read"
  cat "$E2E_WORK/worker-host.after"
  rg -q '^[0-9]+ small-cp-1 running$' "$E2E_WORK/worker-host.after" || e2e_fail host "small-cp-1 does not run on $W_GONE_HOST"
  diff "$E2E_WORK/worker-host.before" "$E2E_WORK/worker-host.after" || e2e_fail host "$W_GONE_HOST changed beside $W_GONE"
}

e2e_worker_lvmd_replaced() {
  local lvmd
  lvmd=$(e2e_worker_lvmd) && [[ $lvmd != "$(<"$E2E_WORK/worker-lvmd.before")" ]]
}

e2e_judge_worker_kept() {
  e2e_wait 600 eval '[[ -z $(kubectl --request-timeout=30s get storageclass "$W_GONE_CLASS" --ignore-not-found -o name || echo failed) ]]' || e2e_fail kept "the class $W_GONE_CLASS is still there"
  e2e_wait 600 e2e_worker_lvmd_replaced || e2e_fail kept "the lvmd of $W_STAYS was not replaced by one that is Ready"
  e2e_worker_kept >"$E2E_WORK/worker-kept.after" || e2e_fail kept "the volume of $W_STAYS cannot be read"
  cat "$E2E_WORK/worker-kept.after"
  rg -qx "$W_VALUE" "$E2E_WORK/worker-kept.after" || e2e_fail kept "the volume of $W_STAYS lost its file"
  cmp "$E2E_WORK/worker-kept.before" "$E2E_WORK/worker-kept.after" || e2e_fail kept "the pod, its file or its mount on $W_STAYS changed"
}

e2e_judge_worker_moved() {
  kubectl --request-timeout=330s -n default rollout status statefulset/e2e-leaves --timeout=300s
  [[ $(e2e_worker_pod_node e2e-leaves-0) == "$W_STAYS" ]] || e2e_fail moved "e2e-leaves-0 does not run on $W_STAYS"
}

# Step 8 of the page.
e2e_worker_final() {
  local E2E_NODES='["small-cp-1","small-worker-1"]'
  # On a host with no other VM of the cluster, nothing whose name holds the cluster's is left.
  # shellcheck disable=SC2034 # move.sh's judgements read them
  local M_CLUSTER=$W_CLUSTER M_TOPOLOGY=topology/clusters/small.yaml M_OLD=$W_CLUSTER M_OLD_HOST=$W_GONE_HOST
  # shellcheck disable=SC2034 # move.sh's judgements read it
  [[ $W_ALONE == true ]] || M_OLD=$W_GONE
  e2e_wait 600 e2e_worker_flux_at_push || e2e_fail flux "10 minutes after the push, flux-system is not at the pushed commit or a layer is not Ready"
  e2e_judge_worker_kept
  e2e_wait 300 e2e_nodes_ready || e2e_fail nodes "the nodes must be small-cp-1 and $W_STAYS, both Ready"
  e2e_judge_move_flux
  e2e_judge_worker_moved
  e2e_judge_move3_pods
  e2e_judge_move_gone
  [[ $W_ALONE == true ]] || e2e_judge_worker_host_kept
  e2e_judge_move_settled
  e2e_select_host "$W_GONE_HOST"
  e2e_runbook "kubectl get nodes
kubectl -n flux-system get kustomizations
kubectl get pods -A -o wide
ssh root@$E2E_HOST_ADDRESS 'virsh list --all && lvs'"
}

# Each judgement below prints why the run stops there, and nothing when it goes on.

# e2e_worker_early_refused <status> <sync without colours> <the VM's state>: what is not a sync that refused a host with a VM on it, before asking.
e2e_worker_early_refused() {
  (($1 != 0)) || echo "the sync did not fail"
  grep -q 'Provider instance not present' "$2" || echo "the sync does not say: Provider instance not present"
  ! grep -q '^dry run: ' "$2" || echo "the sync went on to ask"
  [[ $3 == running ]] || echo "the VM is $3, not running"
}

# e2e_worker_dead_host_refused <status> <sync without colours> <the host's address>: what is not a sync that failed for want of the host.
e2e_worker_dead_host_refused() {
  (($1 != 0)) || echo "the sync did not fail"
  grep -qF -- "$3" "$2" || echo "the sync does not name $3"
}

# e2e_worker_files_unfit <git status --porcelain>: what keeps the topology file from being the only one to commit.
e2e_worker_files_unfit() {
  [[ $1 == " M topology/clusters/$W_CLUSTER.yaml" ]] || echo "the files to commit are not the topology file alone: ${1:-none}"
}

# e2e_worker_configure_refused <dry run without colours>: what keeps step 3 of the host's page from answering yes.
e2e_worker_configure_refused() {
  local got want
  got=$(awk '/"differences": \[/ { p = 1; next } p && /\]/ { exit } p' "$1" | sed 's/^ *"//; s/",*$//' | LC_ALL=C sort)
  want=$(printf 'leftover profile autark8s-%s\n' "$W_BRIDGE" "$W_PORT" | LC_ALL=C sort)
  [[ $got == "$want" ]] || echo "the dry run's differences are not the page's: ${got:-none}"
  got=$(awk '/^TASK \[/ { p = /autark8s\.host\.storage : Show the plan\]/ } p && /"actions":/' "$1" | sed 's/^ *//')
  case $got in
    '"actions": [],') ;;
    '') echo "the dry run shows no storage plan" ;;
    *) echo "the storage plan has actions pending" ;;
  esac
}

# e2e_worker_host_has: the bridges, VLAN ports, libvirt networks, VMs and volumes of the cluster on the selected host. A list that cannot be read fails it.
e2e_worker_host_has() {
  local links networks left
  links=$(e2e_host_ssh ip -br link) || return 1
  grep -q '^lo ' <<<"$links" || return 1
  networks=$(e2e_host_ssh virsh net-list --all --name) || return 1
  left=$(e2e_left_on_host "$W_CLUSTER") || return 1
  {
    awk -v bridge="$W_BRIDGE" -v port="$W_PORT" -v out="$W_OUT_BRIDGE" '{ sub(/@.*/, "", $1) } $1 == bridge || $1 == port || $1 == out { print $1 }' <<<"$links"
    grep -F -- "$W_CLUSTER" <<<"$networks" || true
    [[ -z $left ]] || printf '%s\n' "$left"
  } | LC_ALL=C sort
}

# Too early, between the page's steps 5 and 6: the host leaves `hosts` while the VM is still on it, then goes back.
e2e_worker_early() {
  local log=$E2E_WORK/sync-early.log status=0 state stops
  e2e_select_host "$W_GONE_HOST"
  HOST=$W_GONE_HOST yq -i 'del(.hosts[] | select(. == strenv(HOST)))' "$E2E_PROJECT/topology/clusters/$W_CLUSTER.yaml"
  e2e_runbook "autark8s cluster sync $W_CLUSTER" >"$log" 2>&1 || status=$?
  cat "$log"
  e2e_plain "$log"
  state=$(e2e_host_ssh virsh domstate "$W_GONE") || e2e_fail early "the state of $W_GONE cannot be read"
  stops=$(e2e_worker_early_refused "$status" "$log.plain" "$state")
  [[ -z $stops ]] || e2e_fail early "$stops"
  git -C "$E2E_PROJECT" checkout -q -- "topology/clusters/$W_CLUSTER.yaml"
  [[ -z $(git -C "$E2E_PROJECT" status --porcelain) ]] || e2e_fail early "the refused sync left changes"
}

# Steps 1 and 2 of the host's page.
e2e_worker_leave() {
  # shellcheck disable=SC2034 # move.sh's judgements read them
  local M_CLUSTER=$W_CLUSTER M_TOPOLOGY=topology/clusters/$W_CLUSTER.yaml stops
  HOST=$W_GONE_HOST yq -i 'del(.hosts[] | select(. == strenv(HOST)))' "$E2E_PROJECT/$M_TOPOLOGY"
  e2e_judge_move_settled
  stops=$(e2e_worker_files_unfit "$(git -C "$E2E_PROJECT" status --porcelain)")
  [[ -z $stops ]] || e2e_fail leave "$stops"
  git -C "$E2E_PROJECT" add -A
  git -C "$E2E_PROJECT" -c user.name=e2e -c user.email=e2e@example.invalid commit -qm "Take a host out of the cluster"
  e2e_git -C "$E2E_PROJECT" push -q "$(yq -er .repo.url "$E2E_PROJECT/autark8s.yaml")" HEAD:refs/heads/main
}

# Step 3 of the host's page. Before it the host must still have the bridge and the port, so that their absence after it means something.
e2e_worker_unbridge() {
  local has stops log=$E2E_WORK/configure-dry.log
  e2e_select_host "$W_GONE_HOST"
  has=$(e2e_worker_host_has) || e2e_fail unbridge "$W_GONE_HOST cannot be listed"
  [[ $has == "$(printf '%s\n' "$W_BRIDGE" "$W_PORT" | LC_ALL=C sort)" ]] || e2e_fail unbridge "before step 3 $W_GONE_HOST must have $W_BRIDGE and $W_PORT alone of the cluster; it has: ${has:-nothing}"
  e2e_runbook "autark8s host configure $W_GONE_HOST" >"$log" 2>&1 || e2e_fail unbridge "the dry run of host configure failed (log $log)"
  cat "$log"
  e2e_plain "$log"
  stops=$(e2e_worker_configure_refused "$log.plain")
  [[ -z $stops ]] || e2e_fail unbridge "step 3 answers no to this dry run: $stops"
  e2e_runbook "autark8s host configure $W_GONE_HOST --apply"
  has=$(e2e_worker_host_has) || e2e_fail unbridge "$W_GONE_HOST cannot be listed"
  [[ -z $has ]] || e2e_fail unbridge "$W_GONE_HOST still has: $has"
  e2e_runbook "ssh root@$E2E_HOST_ADDRESS 'ip -br link; virsh net-list --all'"
}

# The host is switched off: a sync changes nothing, and the same sync with the host still listed fails.
e2e_worker_off() {
  # shellcheck disable=SC2034 # move.sh's judgements read them
  local M_CLUSTER=$W_CLUSTER M_TOPOLOGY=topology/clusters/$W_CLUSTER.yaml log=$E2E_WORK/sync-listed.log status=0 id stops
  e2e_select_host "$W_GONE_HOST"
  id=$(e2e_dev 30 server ls --namespace "$E2E_NS" --json | jq -er --arg host "$W_GONE_HOST" '.servers[] | select(.name == $host) | .id')
  e2e_dev 120 server stop "$id"
  ! e2e_host_ssh true 2>/dev/null || e2e_fail off "$W_GONE_HOST still answers"
  e2e_judge_move_settled
  HOST=$W_GONE_HOST yq -i '.hosts += [strenv(HOST)]' "$E2E_PROJECT/$M_TOPOLOGY"
  e2e_runbook "autark8s cluster sync $W_CLUSTER" >"$log" 2>&1 || status=$?
  cat "$log"
  e2e_plain "$log"
  stops=$(e2e_worker_dead_host_refused "$status" "$log.plain" "$E2E_HOST_ADDRESS")
  [[ -z $stops ]] || e2e_fail off "with the host listed: $stops"
  git -C "$E2E_PROJECT" checkout -q -- "$M_TOPOLOGY"
}

# Step 5 of docs/runbooks/retire-a-host.md, for the switched-off host: without its files the checks pass and a sync changes nothing.
e2e_worker_forget() {
  # shellcheck disable=SC2034 # move.sh's judgements read them
  local M_CLUSTER=$W_CLUSTER M_TOPOLOGY=topology/clusters/$W_CLUSTER.yaml
  e2e_runbook "git rm -q topology/hosts/$W_GONE_HOST.yaml ansible/inventory/host_vars/$W_GONE_HOST.sops.yaml"
  e2e_runbook "autark8s check" || e2e_fail forget "the checks fail without the files of $W_GONE_HOST"
  e2e_judge_move_settled
}

e2e_worker_stage() {
  local step steps=(before files cordon lists drain delete sync node final)
  [[ $W_ALONE == false ]] || steps=(before files cordon lists drain delete early sync node final leave unbridge off forget)
  for step in "${steps[@]}"; do
    e2e_step "worker-$step" "$E2E_WORK/worker-$step.log" "e2e_worker_$step"
  done
  e2e_say "worker: every step passed"
}
