#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run after the cluster stage passes. It gives the small cluster a schedule of etcd snapshots (schedule.sh), destroys its only
# control plane, and brings it back from the newest snapshot in the bucket as lost.sh does, by the commands of the same pages, in the run's copy.
# The snapshot holds the cluster's Secrets: it stays in the run's copy of the project, which goes with the run unless --keep.

# e2e_lost_scheduled_newer <time> <count>: the bucket holds so many snapshots named after a later time.
e2e_lost_scheduled_newer() {
  local objects
  objects=$(e2e_schedule_objects) && [[ $(awk -v since="etcd/small-$1.snap.zst.age" '$0 > since' <<<"$objects" | wc -l) -ge $2 ]]
}

# The newest snapshot of the bucket under its own name, as downloaded. Its path is in $E2E_WORK/snapshot.
e2e_lost_scheduled_fetch() {
  local object
  object=$(e2e_schedule_objects | tail -n 1)
  e2e_schedule_newest "$E2E_PROJECT/${object##*/}"
  echo "$E2E_PROJECT/${object##*/}" | tee "$E2E_WORK/snapshot"
}

# The schedule takes a snapshot after the first objects are made and before the last one is.
e2e_lost_scheduled_snapshot() {
  local since
  e2e_wait 300 e2e_layers_ready || e2e_fail snapshot "the Flux layers did not become Ready with the schedule on"
  e2e_lost_make before
  since=$(date -u +%FT%TZ)
  e2e_wait 720 e2e_lost_scheduled_newer "$since" 1 || e2e_fail snapshot "the schedule put no snapshot in the bucket after $since"
  e2e_lost_make after
}

e2e_lost_scheduled_destroy() {
  e2e_lose_cps
  e2e_lost_scheduled_fetch
  e2e_lost_credentials
}

# The plain file says the same of itself as the encrypted one. --break decrypt gives it the name of another time.
e2e_judge_lost_scheduled_decrypt() {
  local file plain encrypted_says plain_says
  file=$(<"$E2E_WORK/snapshot")
  plain=${file%.zst.age}
  e2e_runbook "autark8s cluster snapshot decrypt '$file'"
  if e2e_broken lost-scheduled:decrypt; then
    mv "$plain" "$E2E_PROJECT/small-2000-01-01T00:00:00Z.snap"
    plain=$E2E_PROJECT/small-2000-01-01T00:00:00Z.snap
  fi
  encrypted_says=$(e2e_adopter autark8s cluster snapshot verify small "$file") || e2e_fail decrypt "verify refuses the encrypted snapshot"
  plain_says=$(e2e_adopter autark8s cluster snapshot verify small "$plain") || e2e_fail decrypt "verify refuses the plain snapshot"
  printf '%s\n' "$plain_says"
  [[ $plain_says == *$'\nrevision: '*$'\ntaken: 2'* && $plain_says == "$encrypted_says" ]] \
    || e2e_fail decrypt "verify says something else of the plain snapshot: $(diff <(echo "$encrypted_says") <(echo "$plain_says"))"
  rm "$plain"
}

# A copy of the project with another cluster's encryption key and the same access to the node, whose etcd waits for any snapshot it is sent.
# --break other leaves the cluster's own key.
e2e_judge_lost_scheduled_other() {
  local other=$E2E_WORK/other file said
  file=$(<"$E2E_WORK/snapshot")
  cp -a "$E2E_PROJECT" "$other"
  e2e_broken lost-scheduled:other || head -c 32 /dev/urandom | base64 | jq -R . \
    | e2e_adopter env -C "$other" sops set --value-stdin talos/small/secrets.sops.yaml '["secrets"]["secretboxencryptionsecret"]'
  ! said=$(e2e_adopter env -C "$other" autark8s cluster snapshot verify small "$file" 2>&1) || e2e_fail other "verify takes another cluster's snapshot: $said"
  [[ $said == *"can't be taken for a snapshot of small: "* ]] || e2e_fail other "verify refuses it for another reason: $said"
  ! said=$(e2e_adopter env -C "$other" autark8s cluster snapshot restore small "$file" --apply 2>&1) || e2e_fail other "restore takes another cluster's snapshot: $said"
  [[ $said == *"nothing was restored: "*"can't be taken for a snapshot of small: "* ]] || e2e_fail other "restore refuses it for another reason: $said"
  printf '%s\n' "$said"
  e2e_etcd_waits "$L_CP_IP" || e2e_fail other "etcd no longer waits after the refusal ($(e2e_etcd_shown "$L_CP_IP"))"
  rm -rf "$other"
}

e2e_lost_scheduled_recover() {
  e2e_lost_recover
  date -u +%FT%TZ >"$E2E_WORK/recovered"
  kubectl --request-timeout=30s -n etcd-backup get cronjobs,jobs,pods
}

# The schedule starts a pod every three minutes, which is not ready at first.
e2e_lost_scheduled_unready() {
  e2e_workloads_not_ready | rg -v '^Pod etcd-backup/' || true
}

e2e_judge_lost_scheduled_pods() {
  e2e_judge_lost_pods e2e_lost_scheduled_unready
}

# cert-manager issues a certificate that did not exist before the loss.
e2e_judge_lost_scheduled_certificate() {
  kubectl --request-timeout=30s apply -f - <<YAML
apiVersion: cert-manager.io/v1
kind: Issuer
metadata: {name: e2e-lost-issuer, namespace: default}
spec: {selfSigned: {}}
---
apiVersion: cert-manager.io/v1
kind: Certificate
metadata: {name: e2e-lost-cert, namespace: default}
spec: {secretName: e2e-lost-cert, commonName: e2e.example.invalid, issuerRef: {name: e2e-lost-issuer, kind: Issuer}}
YAML
  e2e_wait 180 kubectl --request-timeout=30s -n default wait --for=condition=Ready certificate/e2e-lost-cert --timeout=10s \
    || e2e_fail certificate "cert-manager issued no certificate after the recovery"
}

# Two snapshots after the recovery: the Job that the snapshot holds as running could upload one by itself.
e2e_judge_lost_scheduled_next() {
  local since limit=720
  since=$(<"$E2E_WORK/recovered")
  if e2e_broken lost-scheduled:next; then
    limit=420
    e2e_schedule_cut
    since=$(date -u +%FT%TZ)
  fi
  if ! e2e_wait "$limit" e2e_lost_scheduled_newer "$since" 2; then
    kubectl --request-timeout=30s -n etcd-backup get cronjobs,jobs,pods || true
    e2e_fail next "the schedule put no two snapshots in the bucket after $since"
  fi
  kubectl --request-timeout=30s -n etcd-backup get cronjobs,jobs,pods
  e2e_lost_scheduled_fetch
  e2e_check_snapshot next
}

e2e_lost_scheduled_stage() {
  local step
  e2e_lost_names
  e2e_schedule_names
  export TALOSCONFIG
  TALOSCONFIG=$(e2e_adopter autark8s cluster talosconfig small)
  e2e_step schedule-on "$E2E_WORK/schedule-on.log" e2e_schedule_on
  e2e_step lost-snapshot "$E2E_WORK/lost-snapshot.log" e2e_lost_scheduled_snapshot
  e2e_step lost-destroy "$E2E_WORK/lost-destroy.log" e2e_lost_scheduled_destroy
  e2e_step decrypt "$E2E_WORK/decrypt.log" e2e_judge_lost_scheduled_decrypt
  e2e_step lost-sync-dry "$E2E_WORK/lost-sync-dry.log" e2e_lost_sync_dry
  e2e_step lost-sync-apply "$E2E_WORK/lost-sync-apply.log" e2e_lost_sync_apply
  e2e_step other "$E2E_WORK/other.log" e2e_judge_lost_scheduled_other
  e2e_step lost-recover "$E2E_WORK/lost-recover.log" e2e_lost_scheduled_recover
  e2e_step lost-pods "$E2E_WORK/lost-pods.log" e2e_judge_lost_scheduled_pods
  for step in nodes scheduling flux state secret; do
    e2e_step "lost-$step" "$E2E_WORK/lost-$step.log" "e2e_judge_lost_$step"
  done
  e2e_step certificate "$E2E_WORK/certificate.log" e2e_judge_lost_scheduled_certificate
  e2e_step next "$E2E_WORK/next.log" e2e_judge_lost_scheduled_next
  e2e_step lost-sync "$E2E_WORK/lost-sync.log" e2e_judge_lost_sync
  e2e_step post-quantum "$E2E_WORK/post-quantum.log" e2e_judge_schedule_post_quantum
  e2e_say "lost-scheduled: every step passed"
}
