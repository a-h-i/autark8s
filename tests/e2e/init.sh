#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run for the init stage: a project from `autark8s init`, one host and a cluster without Alloy, then an ingest and the cluster's
# credential for it, then its signals taken out by command. The host and the cluster are named as the fixture's, so the other stages' steps and judgements serve this one.

E2E_INGEST_FILE=kubernetes/small/controllers/alloy/alloy-ingest.sops.yaml
# What a command says when it asks for a writer or the credential.
E2E_ASKS='infra:alloy|alloy-ingest|runs no Alloy'

e2e_init_suffix() {
  autark8s-dev namespace ls --json | jq -er --arg ns "$E2E_NS" '.namespaces[] | select(.name == $ns) | .suffix | select(length > 0)'
}

# The project of `autark8s init`, with an admin whose age key the run holds and the user's root.
e2e_init_project() {
  local p=$E2E_PROJECT suffix
  suffix=$(e2e_init_suffix) || e2e_fail setup "the namespace has no DNS suffix"
  go build -C "$E2E_ROOT/cli" -o "$E2E_WORK/bin/autark8s" ./autark8s
  autark8s init "$p" --checkout "$E2E_ROOT"
  age-keygen -o "$SOPS_AGE_KEY_FILE" 2>/dev/null
  SUFFIX=$suffix yq -i '.dns.infra.zone = strenv(SUFFIX) | .certificates.issuers.letsencrypt-dns01.acme.email = "e2e@example.invalid"' "$p/autark8s.yaml"
  autark8s --project "$p" admin add e2e --age "$(age-keygen -y "$SOPS_AGE_KEY_FILE")"
  mkdir -p "$p/trust"
  e2e_ca_pem >"$p/$E2E_ROOT_FILE"
  yq -i ".trust.roots = [\"$E2E_ROOT_FILE\"]" "$p/autark8s.yaml"
  yq -i '.collections[0].name = "dist/autark8s-host-0.0.0.tar.gz" | .collections[0].name style=""' "$p/ansible/requirements.yml"
  autark8s-dev bucket add "$E2E_BUCKET" --namespace "$E2E_NS" >/dev/null
  git -C "$p" add -A
}

# The server, and the host file `host add` writes from its hardware, with the quickstart's storage.
e2e_init_host() {
  local p=$E2E_PROJECT drive
  e2e_switch
  e2e_host_server
  e2e_adopter autark8s host add "$E2E_HOST_NAME" --address "$E2E_HOST_ADDRESS" --region region-1 --read-hardware
  drive=$(yq -er '.hardware.drives[0].id' "$p/$E2E_HOST_FILE")
  DRIVE=$drive yq -i '.storage = {
    "system": {"on": strenv(DRIVE), "boot_gib": 1, "root_gib": 40, "encrypted": true, "fs": "xfs"},
    "volume_groups": {"vms": {"on": strenv(DRIVE), "encrypted": true}}}' "$p/$E2E_HOST_FILE"
  e2e_host_describe
  e2e_adopter autark8s secret new ansible/inventory/group_vars/hosts.sops.yaml alloy_ingest_password
  e2e_adopter sops set ansible/inventory/group_vars/hosts.sops.yaml '["alloy_ingest_password"]' "\"$(openssl rand -hex 32)\""
}

# The cluster of `cluster add`, with the bucket's credentials and the quickstart's worker.
e2e_init_cluster() {
  local p=$E2E_PROJECT modules release root=$E2E_PROJECT/tofu/clusters/small
  release=$(git -C "$E2E_ROOT" tag --sort=version:refname | rg '^v\d+\.\d+\.\d+$' | tail -n 1)
  e2e_adopter autark8s cluster add small --host "$E2E_HOST_NAME" --api-hostname "api.small.$(e2e_init_suffix)" \
    --state-s3-bucket "$E2E_BUCKET" --state-s3-endpoint "$(e2e_s3 .endpoint)" --state-s3-region us-east-1 \
    --modules "$E2E_ROOT/tofu/modules" --tag "$release" >"$E2E_WORK/cluster-add.log" 2>&1 \
    || {
      cat "$E2E_WORK/cluster-add.log"
      e2e_fail init-cluster "autark8s cluster add failed"
    }
  modules=$(realpath --relative-to="$root" "$E2E_ROOT/tofu/modules")
  e2e_edit "$root/main.tf" "\"$modules/cluster\"" -e "s#\"$E2E_ROOT/tofu/modules/#\"$modules/#"
  E2E_S3_ID=$(e2e_s3 .access_key.id) E2E_S3_SECRET=$(e2e_s3 .access_key.secret) EDITOR="$E2E_ROOT/tests/e2e/fill-backend" \
    sops edit "$root/backend.sops.yaml" >/dev/null || e2e_fail init-cluster "the state's credentials were not filled in"
  HOST=$E2E_HOST_NAME yq -i '.node_pools.workers = {"role": "worker", "nodes": {"small-worker-1": {
    "host": strenv(HOST), "vcpu": 4, "cpu_pool": "shared", "cpu_shares": 1024, "memory_mib": 8192, "storage_pool": "vms",
    "system_disk_gib": 20, "ip_last_octet": 11}}}' "$p/topology/clusters/small.yaml"
  e2e_cluster_dns
  e2e_adopter autark8s cluster sync small --files-only
  git -C "$p" add -A
}

# Check: the project passes its checks as `init`, `host add` and `cluster add` left it.
e2e_judge_init_check() {
  e2e_adopter autark8s check || e2e_fail check "the project fails its checks"
}

# e2e_alloy_absent: the cluster has no namespace, Helm release or pod of Alloy's; a listing that fails fails it.
e2e_alloy_absent() {
  local found
  found=$(kubectl --request-timeout=30s get namespaces,helmreleases,pods -A -o name) || return 1
  ! rg alloy <<<"$found"
}

# e2e_ingest_vars <url> <host>: Flux has put these on the cluster as observability-vars.
e2e_ingest_vars() {
  kubectl --request-timeout=30s -n flux-system get configmap observability-vars -o json \
    | jq -e --arg url "$1" --arg host "$2" '.data == {"OBSERVABILITY_REMOTE_URL": $url, "OBSERVABILITY_REMOTE_HOST": $host}'
}

# Quiet: with no ingest no command asked for a writer or a credential, every layer is Ready, the ingest's variables are empty, and there is no Alloy.
e2e_judge_quiet() {
  if e2e_broken init:quiet; then
    kubectl --request-timeout=30s create namespace alloy
  fi
  if rg "$E2E_ASKS" "$E2E_WORK"/{cluster-add,files,apply,bootstrap}.log; then
    e2e_fail quiet "a command asks for Alloy's writer or credential"
  fi
  e2e_ingest_vars '' '' || e2e_fail quiet "observability-vars must be on the cluster with both values empty"
  e2e_wait 300 e2e_layers_ready || e2e_fail quiet "a Flux layer is not Ready"
  kubectl --request-timeout=30s -n flux-system get kustomizations
  e2e_alloy_absent || e2e_fail quiet "a cluster of a project with no ingest runs Alloy"
}

# Waits: with an ingest and no credential the sync names the file, and the cluster stays Ready without Alloy.
e2e_judge_waits() {
  local host url
  host=telemetry.$(e2e_init_suffix)
  url=https://$host
  e2e_adopter autark8s observability set --url "$url" --apply
  e2e_adopter autark8s cluster sync small --apply | tee "$E2E_WORK/waits-sync.log"
  if e2e_broken init:waits; then
    : >"$E2E_WORK/waits-sync.log"
  fi
  rg -qF "$E2E_INGEST_FILE" "$E2E_WORK/waits-sync.log" || e2e_fail waits "the sync does not name the credential the cluster lacks"
  e2e_push "State the ingest"
  flux --timeout=5m reconcile source git flux-system
  e2e_wait 300 e2e_ingest_vars "$url" "$host" || e2e_fail waits "the stated ingest did not reach the cluster"
  flux --timeout=10m reconcile kustomization infra-controllers
  e2e_wait 300 e2e_layers_ready || e2e_fail waits "a Flux layer is not Ready"
  e2e_alloy_absent || e2e_fail waits "a cluster without its credential runs Alloy"
}

# e2e_alloy_runs <url> <username>: Alloy's releases are Ready, a pod of its DaemonSet is ready on both nodes, and its pods have the ingest and the credential.
e2e_alloy_runs() {
  local listing
  listing=$(kubectl --request-timeout=30s -n alloy get helmreleases,daemonsets,pods -o json) || return 1
  jq -e --arg url "$1" '
    ([.items[] | select(.kind == "HelmRelease")] | length > 0 and all(.[]; any(.status.conditions[]?; .type == "Ready" and .status == "True"))) and
    ([.items[] | select(.kind == "DaemonSet")] | length > 0 and all(.[]; .status.numberReady == 2)) and
    ([.items[] | select(.kind == "Pod")] | length > 2 and all(.[];
      all(.status.containerStatuses[]?; .ready) and
      any(.spec.containers[].env[]?; .name == "ALLOY_INGEST_URL" and .value == $url)))' <<<"$listing" \
    && [[ $(kubectl --request-timeout=30s -n alloy get secret alloy-ingest -o jsonpath='{.data.username}' | base64 -d) == "$2" ]]
}

# Runs: once the credential's file is made, a sync gives the cluster an Alloy that has it, with no other edit.
e2e_judge_runs() {
  local url
  url=https://telemetry.$(e2e_init_suffix)
  e2e_adopter autark8s secret new --k8s-secret alloy/alloy-ingest "$E2E_INGEST_FILE" username password
  e2e_adopter sops set "$E2E_INGEST_FILE" '["stringData"]["username"]' '"small"'
  e2e_adopter sops set "$E2E_INGEST_FILE" '["stringData"]["password"]' "\"$(openssl rand -hex 32)\""
  e2e_adopter autark8s cluster sync small --apply
  if ! e2e_broken init:runs; then
    e2e_push "Give the cluster its credential"
  fi
  flux --timeout=5m reconcile source git flux-system
  if ! e2e_wait "$(e2e_broken init:runs && echo 60 || echo 900)" e2e_alloy_runs "$url" small; then
    kubectl --request-timeout=30s -n alloy get helmreleases,daemonsets,pods || true
    e2e_fail runs "Alloy does not run with the ingest and the credential"
  fi
  kubectl --request-timeout=30s -n alloy get helmreleases,daemonsets,pods
  e2e_wait 300 e2e_layers_ready || e2e_fail runs "a Flux layer is not Ready"
  kubectl --request-timeout=30s -n flux-system get kustomizations
}

# e2e_alloy_components <pod>: what the Alloy in the pod runs, by its own API, a component a line.
e2e_alloy_components() {
  local log=$E2E_WORK/alloy-forward.log pid port listing='' status=0
  kubectl -n alloy port-forward --address 127.0.0.1 "$1" :12345 >"$log" 2>&1 &
  pid=$!
  if e2e_wait 20 rg -q '^Forwarding from' "$log"; then
    port=$(rg -o -m 1 '127\.0\.0\.1:(\d+)' -r '$1' "$log")
    listing=$(curl -fsS --max-time 20 "http://127.0.0.1:$port/api/v0/web/components") || status=1
  else
    status=1
  fi
  kill "$pid" 2>/dev/null || true
  wait "$pid" 2>/dev/null || true
  ((status == 0)) && jq -er '.[].localID' <<<"$listing"
}

# e2e_alloy_collects <signal...>: the Alloy on each of the two nodes runs what reads these signals, and nothing that reads another.
e2e_alloy_collects() {
  local pods pod running want
  want=$(printf '%s\n' "$@" | sort)
  pods=$(kubectl --request-timeout=30s -n alloy get pods -l app.kubernetes.io/instance=alloy -o name) || return 1
  (($(wc -l <<<"$pods") == 2)) || return 1
  for pod in $pods; do
    running=$(e2e_alloy_components "$pod") || return 1
    running=$(sed -n -e 's/^prometheus\.scrape\.node$/metrics/p' -e 's/^loki\.source\.file\.pod_logs$/logs/p' \
      -e 's/^loki\.source\.file\.audit$/audit/p' -e 's/^otelcol\.receiver\.otlp\.default$/traces/p' <<<"$running" | sort)
    [[ $running == "$want" ]] || return 1
  done
}

# Fewer: a signal taken out by command is gone from the config each node's Alloy runs, and the others stay.
e2e_judge_fewer() {
  e2e_wait 120 e2e_alloy_collects metrics logs audit || e2e_fail fewer "Alloy does not collect the three signals before one is taken out"
  e2e_adopter autark8s cluster signal remove small audit --apply
  if ! e2e_broken init:fewer; then
    e2e_push "Stop sending the audit log"
  fi
  flux --timeout=5m reconcile source git flux-system
  e2e_wait "$(e2e_broken init:fewer && echo 60 || echo 900)" e2e_alloy_collects metrics logs \
    || e2e_fail fewer "Alloy does not collect metrics and logs alone"
  e2e_wait 300 e2e_layers_ready || e2e_fail fewer "a Flux layer is not Ready"
  e2e_alloy_components "$(kubectl --request-timeout=30s -n alloy get pods -l app.kubernetes.io/instance=alloy -o name | head -n 1)"
}

# None: once the last signals are taken out by command, Flux takes Alloy off the cluster, and every layer is Ready.
e2e_judge_none() {
  e2e_adopter autark8s cluster signal remove small metrics logs --apply
  yq -o json .telemetry "$E2E_PROJECT/topology/clusters/small.yaml" | jq -e '. == {"signals": []}' || e2e_fail none "the list of signals is not empty"
  [[ -f $E2E_PROJECT/$E2E_INGEST_FILE ]] || e2e_fail none "the credential's file is gone"
  if ! e2e_broken init:none; then
    e2e_push "Stop sending telemetry"
  fi
  flux --timeout=5m reconcile source git flux-system
  e2e_wait "$(e2e_broken init:none && echo 60 || echo 900)" e2e_alloy_absent || {
    kubectl --request-timeout=30s get namespaces,helmreleases,pods -A | rg alloy || true
    e2e_fail none "Alloy is still on the cluster"
  }
  e2e_wait 300 e2e_layers_ready || e2e_fail none "a Flux layer is not Ready"
  kubectl --request-timeout=30s -n flux-system get kustomizations
}

e2e_init_stage() {
  local step
  e2e_select_host small-host
  export E2E_ON_KEEP=e2e_host_kept
  e2e_step repository "$E2E_WORK/repository.log" e2e_judge_repository
  e2e_host_home
  e2e_step host-project "$E2E_WORK/host-project.log" e2e_host_project
  e2e_step host-add "$E2E_WORK/host-add.log" e2e_init_host
  e2e_step init-cluster "$E2E_WORK/init-cluster.log" e2e_init_cluster
  e2e_step state "$E2E_WORK/state.log" e2e_judge_state
  e2e_step check "$E2E_WORK/check.log" e2e_judge_init_check
  e2e_step hosts "$E2E_WORK/hosts.log" e2e_install_pair
  cat "$E2E_WORK/small-host.known_hosts" >"$E2E_HOME/.ssh/known_hosts"
  e2e_step vms "$E2E_WORK/vms.log" e2e_judge_vms
  e2e_cluster_stage
  for step in quiet waits runs fewer none; do
    e2e_step "$step" "$E2E_WORK/$step.log" "e2e_judge_$step"
  done
  e2e_say "init: every step passed"
}
