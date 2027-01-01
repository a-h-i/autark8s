#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run after the cluster stage passes, and by the full stage for its parts. It gives the small cluster a schedule of etcd
# snapshots by the commands of docs/procedures/schedule-etcd-snapshots.md, in the run's copy, with the namespace's S3 service as the store, and takes it away again.

e2e_schedule_names() {
  S_BUCKET=e2e-snapshots S_CRON='*/3 * * * *' S_CP_IP=10.32.1.10
  S_TOPOLOGY=topology/clusters/small.yaml S_CREDENTIAL=kubernetes/small/etcd-backup/etcd-backup-s3.sops.yaml
}

# e2e_schedule_credential <key id> <key>: fills in the credential's file.
e2e_schedule_credential() {
  printf %s "$1" | jq -Rs . | e2e_adopter sops set --value-stdin "$S_CREDENTIAL" '["stringData"]["access-key-id"]'
  printf %s "$2" | jq -Rs . | e2e_adopter sops set --value-stdin "$S_CREDENTIAL" '["stringData"]["secret-access-key"]'
}

# The bucket, the credential and the section of the topology file.
e2e_schedule_state() {
  autark8s-dev bucket add "$S_BUCKET" --namespace "$E2E_NS" >/dev/null
  e2e_runbook "autark8s secret new --k8s-secret etcd-backup/etcd-backup-s3 $S_CREDENTIAL access-key-id secret-access-key"
  e2e_schedule_credential "$(e2e_s3 .access_key.id)" "$(e2e_s3 .access_key.secret)"
  CRON=$S_CRON BUCKET=$S_BUCKET ENDPOINT=$(e2e_s3 .endpoint) yq -i '
    .etcd.backups = {"schedule": strenv(CRON), "s3": {"bucket": strenv(BUCKET), "endpoint": strenv(ENDPOINT), "region": "us-east-1"}}' "$E2E_PROJECT/$S_TOPOLOGY"
}

# Every node with the ID of its boot, which a restart changes.
e2e_schedule_boots() {
  kubectl --request-timeout=30s get nodes -o json | jq -er '.items[] | .metadata.name + " " + .status.nodeInfo.bootID' | sort
}

e2e_schedule_applied() {
  kubectl --request-timeout=30s -n flux-system get kustomization etcd-backup -o json | jq -e '
    .status.observedGeneration == .metadata.generation and any(.status.conditions[]; .type == "Ready" and .status == "True")'
  kubectl --request-timeout=30s -n etcd-backup get secret etcd-backup-talos
}

e2e_schedule_on() {
  e2e_schedule_boots >"$E2E_WORK/boots.before"
  e2e_schedule_state
  e2e_runbook "autark8s cluster sync small --apply"
  e2e_push "Take etcd snapshots on a schedule"
  flux --timeout=5m reconcile kustomization flux-system --with-source
  if ! e2e_wait 600 e2e_schedule_applied; then
    kubectl --request-timeout=30s -n flux-system get kustomization etcd-backup -o yaml || true
    e2e_fail schedule-on "the Flux Kustomization etcd-backup is not Ready, or Talos gave the job no credential"
  fi
}

# e2e_schedule_s3 <path and query>: an answer of the store.
e2e_schedule_s3() {
  printf 'user = "%s:%s"\n' "$(e2e_s3 .access_key.id)" "$(e2e_s3 .access_key.secret)" \
    | curl -fsS --max-time 120 -K - --aws-sigv4 "aws:amz:us-east-1:s3" "$(e2e_s3 .endpoint)/$S_BUCKET$1"
}

# The snapshots in the bucket, oldest first.
e2e_schedule_objects() {
  local listing
  listing=$(e2e_schedule_s3 '?list-type=2') || return 1
  { rg -o '<Key>([^<]*)</Key>' -r '$1' <<<"$listing" || true; } | sort
}

e2e_schedule_has() {
  local objects
  objects=$(e2e_schedule_objects) && [[ $(rg -c . <<<"$objects") -ge $1 ]]
}

# Takes the job's way to the store away, and Flux doesn't give it back.
e2e_schedule_cut() {
  kubectl --request-timeout=30s -n etcd-backup delete ciliumnetworkpolicy etcd-backup-to-object-store
  flux --timeout=1m suspend kustomization etcd-backup
}

# Two scheduled snapshots arrive under the names the pages give, and no node restarted.
e2e_judge_schedule_arrive() {
  local other limit=720
  if e2e_broken schedule:arrive; then
    limit=240
    e2e_schedule_cut
  fi
  if ! e2e_wait "$limit" e2e_schedule_has 2; then
    kubectl --request-timeout=30s -n etcd-backup get cronjobs,jobs,pods || true
    kubectl --request-timeout=30s -n etcd-backup logs -l app.kubernetes.io/name=etcd-backup --tail=20 || true
    e2e_fail arrive "no two scheduled snapshots are in the bucket"
  fi
  e2e_schedule_objects
  other=$(e2e_schedule_objects | rg -v '^etcd/small-\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ\.snap\.zst\.age$' || true)
  [[ -z $other ]] || e2e_fail arrive "the bucket holds an object of another name: $other"
  ! e2e_broken schedule:restarts || echo "small-cp-1 another" >>"$E2E_WORK/boots.before"
  e2e_schedule_boots | diff "$E2E_WORK/boots.before" - || e2e_fail restarts "a node restarted when the schedule was turned on"
}

# e2e_schedule_newest <file>: the newest snapshot of the bucket.
e2e_schedule_newest() {
  e2e_schedule_s3 "/$(e2e_schedule_objects | tail -n 1 | jq -Rr 'split("/") | map(@uri) | join("/")')" >"$1"
}

# e2e_schedule_opens <identity file> <file>: the key opens the snapshot, and what comes out is zstd's.
e2e_schedule_opens() {
  [[ $(age --decrypt -i "$1" "$2" 2>/dev/null | head -c 4 | xxd -p) == 28b52ffd ]]
}

e2e_judge_schedule_opens() {
  local key=$SOPS_AGE_KEY_FILE
  if e2e_broken schedule:opens; then
    key=$E2E_WORK/other.key
    age-keygen -pq=false -o "$key"
  fi
  e2e_schedule_newest "$E2E_WORK/classic.age"
  e2e_schedule_opens "$key" "$E2E_WORK/classic.age" || e2e_fail opens "the admin's key does not open a scheduled snapshot"
}

# e2e_schedule_by_hand <job>: the page's snapshot before risky work.
e2e_schedule_by_hand() {
  e2e_runbook "kubectl -n etcd-backup create job --from=cronjob/etcd-backup $1 &&
  kubectl -n etcd-backup wait --for=condition=Complete job/$1 --timeout=10m"
}

e2e_schedule_encrypts_to() {
  [[ $(kubectl --request-timeout=30s -n etcd-backup get configmap etcd-backup -o jsonpath='{.data.AGE_RECIPIENT_PUBLIC_KEY}') == "$1" ]]
}

# With a post-quantum recipient, a run by hand uploads a snapshot that `verify` accepts with this key, and that the admin's does not open.
e2e_judge_schedule_post_quantum() {
  local key=$E2E_WORK/post-quantum.key recipient file
  age-keygen -o "$key"
  recipient=$(age-keygen -y "$key")
  [[ $recipient == age1pq1* ]] || e2e_fail post-quantum "age-keygen made no post-quantum key"
  RECIPIENT=$recipient yq -i '.etcd.backups.recipients = [strenv(RECIPIENT)]' "$E2E_PROJECT/$S_TOPOLOGY"
  e2e_broken schedule:post-quantum || e2e_runbook "autark8s cluster sync small --files-only"
  e2e_push "Encrypt snapshots to a post-quantum key"
  flux --timeout=5m reconcile kustomization flux-system --with-source
  e2e_wait 300 e2e_schedule_encrypts_to "$recipient" || e2e_fail post-quantum "the new recipient did not reach the job"
  e2e_schedule_by_hand by-hand
  file=$E2E_WORK/post-quantum.snap.zst.age
  e2e_schedule_newest "$file"
  # The Talos secrets open with the admin's key, which the last judgement shows not to open the snapshot.
  cat "$SOPS_AGE_KEY_FILE" >>"$key"
  e2e_adopter env SOPS_AGE_KEY_FILE="$key" autark8s cluster snapshot verify small "$file" || e2e_fail post-quantum "verify does not open the snapshot with its post-quantum key"
  ! e2e_schedule_opens "$SOPS_AGE_KEY_FILE" "$file" || e2e_fail post-quantum "the admin's key opens a snapshot that was not encrypted to it"
}

e2e_schedule_gone() {
  local left
  left=$(kubectl --request-timeout=30s get namespace etcd-backup --ignore-not-found -o name && kubectl --request-timeout=30s -n flux-system get kustomization etcd-backup --ignore-not-found -o name) && [[ -z $left ]]
}

# The section goes, and with it the job and its access to the Talos API; the snapshots and the credential's file stay.
e2e_schedule_off() {
  yq -i 'del(.etcd)' "$E2E_PROJECT/$S_TOPOLOGY"
  e2e_broken schedule:off || e2e_runbook "autark8s cluster sync small --apply"
  e2e_push "Take no etcd snapshots"
  flux --timeout=5m reconcile kustomization flux-system --with-source
  e2e_wait 300 e2e_schedule_gone || e2e_fail off "the job's namespace or its Flux Kustomization is still there"
}

e2e_judge_schedule_off() {
  local config
  config=$(e2e_adopter talosctl -n "$S_CP_IP" get machineconfig v1alpha1 -o yaml)
  [[ $config == *KubeTalosAPIAccessConfig* ]] || e2e_fail off "the control plane gave no access before, so its absence would show nothing"
  e2e_schedule_off
  config=$(e2e_adopter talosctl -n "$S_CP_IP" get machineconfig v1alpha1 -o yaml)
  [[ $config == *KubeProxyConfig* && $config != *KubeTalosAPIAccessConfig* ]] || e2e_fail off "the control plane still lets a pod reach the Talos API"
  e2e_schedule_has 2 || e2e_fail off "the snapshots are gone from the bucket"
  [[ -s $E2E_PROJECT/$S_CREDENTIAL ]] || e2e_fail off "the credential's file is gone"
  e2e_schedule_boots | diff "$E2E_WORK/boots.before" - || e2e_fail off "a node restarted when the schedule was turned off"
}

e2e_schedule_stage() {
  e2e_schedule_names
  export TALOSCONFIG
  TALOSCONFIG=$(e2e_adopter autark8s cluster talosconfig small)
  e2e_step schedule-on "$E2E_WORK/schedule-on.log" e2e_schedule_on
  e2e_step arrive "$E2E_WORK/arrive.log" e2e_judge_schedule_arrive
  e2e_step opens "$E2E_WORK/opens.log" e2e_judge_schedule_opens
  e2e_step post-quantum "$E2E_WORK/post-quantum.log" e2e_judge_schedule_post_quantum
  e2e_step off "$E2E_WORK/off.log" e2e_judge_schedule_off
  e2e_say "schedule: every step passed"
}
