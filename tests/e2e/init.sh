#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run for the init stage: a project from `autark8s init`, one host and a cluster without Alloy, then an ingest, the hosts'
# password and the cluster's credential for it, then its signals and the ingest taken out by command. The host and the cluster are named as the fixture's, so the other stages' steps and judgements serve this one.

E2E_INGEST_FILE=kubernetes/small/controllers/alloy/alloy-ingest.sops.yaml
E2E_HOSTS_PASSWORD_FILE=ansible/inventory/group_vars/hosts.sops.yaml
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
  e2e_adopter autark8s host add "$E2E_HOST_NAME" --address "$E2E_HOST_ADDRESS" --region region-1 --read-hardware --apply
  drive=$(yq -er '.hardware.drives[0].id' "$p/$E2E_HOST_FILE")
  DRIVE=$drive yq -i '.storage = {
    "system": {"on": strenv(DRIVE), "boot_gib": 1, "root_gib": 40, "encrypted": true, "fs": "xfs"},
    "volume_groups": {"vms": {"on": strenv(DRIVE), "encrypted": true}}}' "$p/$E2E_HOST_FILE"
  e2e_host_describe
}

# e2e_host_alloy <active|inactive> <enabled|disabled> [address]: the host has Alloy's package, its service is so, and its config has the address.
e2e_host_alloy() {
  local got
  e2e_host_ssh rpm -q alloy || return 1
  got=$(e2e_host_ssh 'echo "$(systemctl is-active alloy) $(systemctl is-enabled alloy)"') || return 1
  echo "Alloy's service: $got"
  [[ $got == "$1 $2" ]] || return 1
  [[ -z ${3:-} ]] || e2e_host_ssh "grep -F '\"$3/' /etc/alloy/config.alloy"
}

# e2e_host_vms: the ID and name of each VM that runs on the host; a VM that was started again has another ID.
e2e_host_vms() { e2e_host_ssh virsh list --id --name; }

# Host-quiet: a host set up with no ingest has Alloy installed and off, and still after a reboot.
e2e_judge_host_quiet() {
  [[ ! -e $E2E_PROJECT/$E2E_HOSTS_PASSWORD_FILE ]] || e2e_fail host-quiet "the project has a hosts' password"
  if e2e_broken init:host-quiet; then
    e2e_host_ssh systemctl enable --now alloy
  fi
  e2e_host_alloy inactive disabled || e2e_fail host-quiet "Alloy is not installed and off after host configure with no ingest"
  e2e_adopter autark8s host reboot "$E2E_HOST_NAME" --apply
  e2e_host_alloy inactive disabled || e2e_fail host-quiet "Alloy is not installed and off after a reboot"
}

# Host-sends: with the ingest stated host configure asks for the password, and once it is made the host's Alloy runs with the ingest's address.
e2e_judge_host_sends() {
  local log=$E2E_WORK/host-refused.log url
  url=https://telemetry.$(e2e_init_suffix)
  if e2e_adopter autark8s host configure "$E2E_HOST_NAME" --apply >"$log" 2>&1; then
    e2e_fail host-sends "host configure ran with an ingest and no password"
  fi
  cat "$log"
  rg -qF "$E2E_HOSTS_PASSWORD_FILE" "$log" || e2e_fail host-sends "the refusal does not name the password's file"
  e2e_adopter autark8s secret new "$E2E_HOSTS_PASSWORD_FILE" alloy_ingest_password
  e2e_adopter sops set "$E2E_HOSTS_PASSWORD_FILE" '["alloy_ingest_password"]' "\"$(openssl rand -hex 32)\""
  e2e_adopter autark8s host configure "$E2E_HOST_NAME" --apply
  if e2e_broken init:host-sends; then
    e2e_host_ssh systemctl stop alloy
  fi
  e2e_host_alloy active enabled "$url" || e2e_fail host-sends "Alloy does not run, enabled, with the stated address"
}

# Host-stops: once the ingest is dropped, host configure turns the host's Alloy off, and its VMs run on.
e2e_judge_host_stops() {
  local vms
  e2e_adopter autark8s observability unset --apply
  e2e_host_alloy active enabled || e2e_fail host-stops "Alloy stopped before host configure"
  vms=$(e2e_host_vms)
  [[ -n $vms ]] || e2e_fail host-stops "no VM runs on the host"
  e2e_adopter autark8s host configure "$E2E_HOST_NAME" --apply
  if e2e_broken init:host-stops; then
    e2e_host_ssh systemctl start alloy
  fi
  e2e_host_alloy inactive disabled || e2e_fail host-stops "Alloy is not off after host configure with the ingest dropped"
  [[ $(e2e_host_vms) == "$vms" ]] || e2e_fail host-stops "a VM of the host did not run on"
}

# e2e_newest_release <tag prefix>: the highest release GitHub has published, by version; a tag is pushed before its release is published.
e2e_newest_release() {
  local release
  release=$(GH_REPO=a-h-i/autark8s "$E2E_ROOT/scripts/last-release" --prefix "$1") \
    || e2e_fail releases "could not ask GitHub for the releases"
  [[ -n $release ]] || e2e_fail releases "GitHub names no published release ${1}vX.Y.Z"
  e2e_say "the highest published release is $release"
  echo "$release"
}

# The cluster of `cluster add`, with the bucket's credentials and the quickstart's worker.
e2e_init_cluster() {
  local p=$E2E_PROJECT root=$E2E_PROJECT/tofu/clusters/small
  e2e_adopter autark8s cluster add small --host "$E2E_HOST_NAME" --api-hostname "api.small.$(e2e_init_suffix)" \
    --state-s3-bucket "$E2E_BUCKET" --state-s3-endpoint "$(e2e_s3 .endpoint)" --state-s3-region us-east-1 \
    --modules "$E2E_ROOT/tofu/modules" --tag "$E2E_RELEASE" --apply >"$E2E_WORK/cluster-add.log" 2>&1 \
    || {
      cat "$E2E_WORK/cluster-add.log"
      e2e_fail init-cluster "autark8s cluster add failed"
    }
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
  local listing
  listing=$(e2e_forwarded alloy "$1" 12345 /api/v0/web/components) || return 1
  jq -er '.[].localID' <<<"$listing"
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
  e2e_adopter autark8s cluster sync small --files-only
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
  e2e_adopter autark8s cluster sync small --files-only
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
  E2E_RELEASE=$(e2e_newest_release '') || exit 1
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
  e2e_step host-quiet "$E2E_WORK/host-quiet.log" e2e_judge_host_quiet
  e2e_cluster_stage
  for step in quiet waits host-sends runs fewer none host-stops; do
    e2e_step "$step" "$E2E_WORK/$step.log" "e2e_judge_${step//-/_}"
  done
  e2e_say "init: every step passed"
}
