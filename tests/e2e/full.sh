#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run for the full stage, after cluster.sh and init.sh: the init stage's project with what a real one has.
# The base: a vSwitch with a public address, a data disk, a DNS writer, the shared Gateway, and certificates from the namespace's ACME service.
# Then observability: buckets in the namespace's S3 service, the cluster as the project's ingest, LGTM on it, and the host's Alloy.
# To add a judgement: a function e2e_judge_full_<step> here, its step in e2e_full_stage, and its --break in tests/e2e/run.
# host-stops comes last: it leaves the host's Alloy off.

F_INGEST_CERT=observability-tls
F_BUCKETS=(e2e-mimir e2e-loki e2e-tempo)
F_LGTM=kubernetes/small/apps/lgtm
# The ingest's cluster and the name of its own tenant, which the platform's local writer calls observability.
F_CLUSTER_TENANTS='observability|small'

e2e_full_project() {
  local directory
  e2e_init_project
  autark8s-dev service start acme --namespace "$E2E_NS" >/dev/null
  directory=$(e2e_service acme | jq -er '.directory')
  SERVER=$directory ROOT=$E2E_ROOT_FILE yq -i '.certificates.issuers.letsencrypt-dns01.acme |= (.server = strenv(SERVER) | .ca_roots = [strenv(ROOT)])' "$E2E_PROJECT/autark8s.yaml"
  git -C "$E2E_PROJECT" add -A
}

# The public address the cluster may hand out: the one after the vSwitch's gateway.
e2e_full_address() {
  yq -er '.clusters.small.addresses[0].ip' "$E2E_PROJECT/topology/vswitches/public.yaml"
}

# e2e_full_secret <namespace/name> <file> [<key> <value>]...: a Secret of the project, made and filled in as the adopter does.
e2e_full_secret() {
  local name=$1 file=$2 keys=() i
  shift 2
  for ((i = 1; i <= $#; i += 2)); do keys+=("${!i}"); done
  e2e_adopter autark8s secret new --k8s-secret "$name" "$file" "${keys[@]}"
  while (($#)); do
    e2e_adopter sops set "$file" "[\"stringData\"][\"$1\"]" "$(jq -n --arg value "$2" '$value')"
    shift 2
  done
}

# The DNS driver of the tree, under the version of its last release: the cluster runs that release's image.
e2e_full_driver() {
  local release
  release=$(git -C "$E2E_ROOT" tag --sort=version:refname --list 'adi/drivers/rfc2136/v*' | rg '/v\d+\.\d+\.\d+$' | tail -n 1)
  [[ -n $release ]] || e2e_fail full-cluster "the repository has no tag of a released rfc2136 driver: git fetch --tags"
  go build -C "$E2E_ROOT/adi/drivers/rfc2136" -ldflags "-X main.version=${release##*/v}" -o "$E2E_WORK/bin/autark8s-dns-rfc2136" ./cmd/autark8s-dns-rfc2136
}

e2e_full_cluster() {
  local p=$E2E_PROJECT gateway network key
  e2e_init_cluster
  e2e_full_driver
  yq -i '.node_pools.workers.nodes.small-worker-1 |= (.memory_mib = 16384 | .system_disk_gib = 40 | .data_disks.data = {"gib": 320, "storage_pool": "vms"})' \
    "$p/topology/clusters/small.yaml"
  gateway=$(autark8s-dev vswitch ls --namespace "$E2E_NS" --json | jq -er '.vswitches[0].gateways[0]') || e2e_fail full-cluster "the namespace has no vSwitch"
  gateway=${gateway%/*}
  network=${gateway%.*}
  e2e_adopter autark8s vswitch add public --vlan 4000 --cluster small
  GATEWAY=$gateway NETWORK=$network.$((${gateway##*.} - 1)) ADDRESS=$network.$((${gateway##*.} + 1)) yq -i '
    .subnets = [{"ip": strenv(NETWORK), "mask": 28, "gateway": strenv(GATEWAY)}] |
    .clusters.small.addresses = [{"ip": strenv(ADDRESS), "prefix": 32}]' "$p/topology/vswitches/public.yaml"
  e2e_adopter autark8s cluster component add small infra:envoy-gateway
  key=$(e2e_service dns | jq -c .key)
  e2e_full_secret external-dns/dns-main kubernetes/small/controllers/dns-main.sops.yaml \
    tsig_key_name "$(jq -r .name <<<"$key")" tsig_secret "$(jq -r .secret <<<"$key")" tsig_algorithm "$(jq -r .algorithm <<<"$key")"
  e2e_adopter autark8s cluster sync small --files-only
  yq -i '.patches += [{"patch": "apiVersion: storage.k8s.io/v1\nkind: StorageClass\nmetadata: {name: any-disk, annotations: {storageclass.kubernetes.io/is-default-class: \"true\"}}\n"}]' \
    "$p/kubernetes/small/controllers/kustomization.yaml"
  git -C "$p" add -A
}

# One line of the ingest's .htpasswd: <user> <password>.
e2e_full_htpasswd() {
  printf '%s:{SHA}%s\n' "$1" "$(printf %s "$2" | openssl dgst -sha1 -binary | base64)"
}

# The stack's memory requests, lowered to fit one worker: at the platform's they add up to about 21 GiB.
e2e_full_requests() {
  cat >"$E2E_PROJECT/$F_LGTM/requests-patch.yaml" <<'YAML'
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: { name: mimir, namespace: lgtm }
spec:
  values:
    distributor: { resources: { requests: { memory: 128Mi } } }
    ingester: { resources: { requests: { memory: 512Mi } } }
    store_gateway: { resources: { requests: { memory: 128Mi } } }
    compactor: { resources: { requests: { memory: 128Mi } } }
    chunks-cache: { resources: { requests: { memory: 128Mi } } }
    index-cache: { resources: { requests: { memory: 128Mi } } }
    metadata-cache: { resources: { requests: { memory: 128Mi } } }
    results-cache: { resources: { requests: { memory: 128Mi } } }
---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: { name: loki, namespace: lgtm }
spec:
  values:
    chunksCache: { allocatedMemory: 128 }
    resultsCache: { allocatedMemory: 128 }
---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: { name: tempo, namespace: lgtm }
spec:
  values:
    tempo: { resources: { requests: { memory: 512Mi } } }
YAML
  yq -i '.patches += [{"path": "requests-patch.yaml"}]' "$E2E_PROJECT/$F_LGTM/kustomization.yaml"
}

# Grafana's network policy names OIDC_HOST, which holds the issuer's port here, and a policy takes a name without one.
e2e_full_issuer_policy() {
  local issuer
  issuer=$(yq -er .data.OIDC_HOST "$E2E_PROJECT/kubernetes/settings/operator-oidc-vars.yaml")
  PATCH=$(jq -n --arg host "${issuer%:*}" --arg port "${issuer##*:}" '[
    {op: "replace", path: "/spec/egress/0/toFQDNs/0/matchName", value: $host},
    {op: "add", path: "/spec/egress/0/toPorts/0/ports/-", value: {port: $port, protocol: "TCP"}}]') \
    yq -i '.patches += [{"target": {"kind": "CiliumNetworkPolicy", "name": "grafana"}, "patch": strenv(PATCH)}]' "$E2E_PROJECT/$F_LGTM/kustomization.yaml"
}

# Observability, by the steps of docs/capabilities/observability.md: the buckets, the ingest, the stack and its Secrets, and the hosts' password.
e2e_full_observability() {
  local p=$E2E_PROJECT bucket endpoint hosts_password small_password
  for bucket in "${F_BUCKETS[@]}"; do
    autark8s-dev bucket add "$bucket" --namespace "$E2E_NS" >/dev/null
  done
  e2e_adopter autark8s observability set --cluster small --apply
  e2e_adopter autark8s cluster component add small app:lgtm
  endpoint=$(e2e_s3 .endpoint)
  endpoint=${endpoint#https://}
  ENDPOINT=$endpoint MIMIR=${F_BUCKETS[0]} LOKI=${F_BUCKETS[1]} TEMPO=${F_BUCKETS[2]} yq -i '.data = {
    "S3_ENDPOINT": strenv(ENDPOINT), "S3_REGION": "us-east-1", "S3_BUCKET_MIMIR": strenv(MIMIR), "S3_BUCKET_LOKI": strenv(LOKI), "S3_BUCKET_TEMPO": strenv(TEMPO)}' \
    "$p/$F_LGTM/object-storage.yaml"
  HOST=${endpoint%:*} PORT=${endpoint##*:} yq -i '.specs[0].egress = [{
    "toFQDNs": [{"matchName": strenv(HOST)}, {"matchPattern": "*." + strenv(HOST)}],
    "toPorts": [{"ports": [{"port": strenv(PORT), "protocol": "TCP"}]}]}] | .specs[0].egress anchor = "store"' "$p/$F_LGTM/object-storage-egress.yaml"
  e2e_full_issuer_policy
  hosts_password=$(openssl rand -hex 32)
  small_password=$(openssl rand -hex 32)
  printf %s "$small_password" >"$E2E_WORK/ingest-password"
  e2e_full_secret lgtm/observability-s3 "$F_LGTM/observability-s3.sops.yaml" AWS_ACCESS_KEY_ID "$(e2e_s3 .access_key.id)" AWS_SECRET_ACCESS_KEY "$(e2e_s3 .access_key.secret)"
  e2e_full_secret lgtm/ingest-htpasswd "$F_LGTM/ingest-htpasswd.sops.yaml" .htpasswd "$(e2e_full_htpasswd hosts "$hosts_password" && e2e_full_htpasswd small "$small_password")"
  e2e_full_secret lgtm/grafana-oidc "$F_LGTM/grafana-oidc.sops.yaml" client-secret unused
  e2e_full_secret lgtm/alertmanager-slack "$F_LGTM/alertmanager-slack.sops.yaml" small https://alerts.example.invalid/small hosts https://alerts.example.invalid/hosts
  e2e_full_secret lgtm/alertmanager-dead-mans-switch "$F_LGTM/alertmanager-dead-mans-switch.sops.yaml" url https://alerts.example.invalid/watchdog
  e2e_adopter autark8s secret new "$E2E_HOSTS_PASSWORD_FILE" alloy_ingest_password
  e2e_adopter sops set "$E2E_HOSTS_PASSWORD_FILE" '["alloy_ingest_password"]' "\"$hosts_password\""
  e2e_full_requests
  e2e_adopter autark8s cluster sync small --files-only
  git -C "$p" add -A
  e2e_adopter autark8s check || e2e_fail observability "the project with observability fails its checks"
  if e2e_broken full:certificates; then
    autark8s-dev service stop acme --namespace "$E2E_NS"
  fi
  e2e_push "Add observability"
  flux --timeout=5m reconcile source git flux-system
}

e2e_full_ingest_host() {
  echo "small.$(e2e_init_suffix)"
}

e2e_full_resolves() {
  [[ $(getent ahostsv4 "$1" | awk 'NR == 1 { print $1 }') == "$2" ]]
}

# e2e_full_code <curl argument...>: the HTTP status of a request, its certificate checked against the user's root alone.
e2e_full_code() {
  curl -sS --max-time 20 --cacert "$E2E_PROJECT/$E2E_ROOT_FILE" -o /dev/null -w '%{http_code}' "$@"
}

e2e_full_tls_answers() {
  [[ $(e2e_full_code "https://$1/") =~ ^[1-9] ]]
}

# Certificates: the issuer is Ready, and the ingest's name has the cluster's address and a certificate of the namespace's ACME service.
e2e_judge_full_certificates() {
  local host address
  host=$(e2e_full_ingest_host)
  address=$(e2e_full_address)
  kubectl --request-timeout=130s wait --for=condition=Ready clusterissuer/letsencrypt-dns01 --timeout=120s || e2e_fail certificates "the issuer is not Ready"
  if ! e2e_wait "$(e2e_broken full:certificates && echo 180 || echo 900)" kubectl --request-timeout=30s -n lgtm wait --for=condition=Ready "certificate/$F_INGEST_CERT" --timeout=20s; then
    kubectl --request-timeout=30s -n lgtm describe certificates,orders,challenges || true
    e2e_fail certificates "the ingest's certificate was not issued"
  fi
  e2e_wait 300 e2e_full_resolves "$host" "$address" || e2e_fail certificates "$host does not resolve to the cluster's address, $address"
  e2e_wait 300 e2e_full_tls_answers "$host" || e2e_fail certificates "https://$host does not answer with a certificate below the user's root"
  e2e_say "certificates: $host is at $address, with a certificate of the namespace's ACME service"
}

e2e_full_stack_ready() {
  kubectl --request-timeout=30s -n lgtm get helmreleases -o json \
    | jq -e '([.items[].metadata.name] | sort) == ["grafana", "loki", "mimir", "tempo"] and all(.items[]; any(.status.conditions[]?; .type == "Ready" and .status == "True"))'
}

# e2e_full_push <password> <line>: the status of the ingest's answer to a log line written as the user small.
e2e_full_push() {
  local auth
  auth=$(printf 'user = "small:%s"\n' "$1")
  jq -n --arg line "$2" --arg now "$(date +%s%N)" '{streams: [{stream: {job: "e2e"}, values: [[$now, $line]]}]}' >"$E2E_WORK/line.json"
  e2e_full_code -K - -H 'Content-Type: application/json' --data-binary "@$E2E_WORK/line.json" "https://$(e2e_full_ingest_host)/loki/api/v1/push" <<<"$auth"
}

e2e_full_push_taken() {
  [[ $(e2e_full_push "$1" "$2") == 204 ]]
}

# Ingest: the stack is Ready, the ingest refuses a writer without the password, and keeps a line of one that has it in its tenant.
e2e_judge_full_ingest() {
  local password code line
  password=$(cat "$E2E_WORK/ingest-password")
  line="e2e $(openssl rand -hex 8)"
  if ! e2e_wait 1500 e2e_full_stack_ready; then
    kubectl --request-timeout=30s -n lgtm get helmreleases,pods,pvc || true
    e2e_fail ingest "a release of the stack is not Ready"
  fi
  e2e_wait 600 e2e_layers_ready || e2e_fail ingest "a Flux layer is not Ready"
  kubectl --request-timeout=30s -n lgtm get pods
  code=$(e2e_full_push wrong "$line")
  [[ $code == 401 ]] || e2e_fail ingest "the ingest answers a wrong password with $code, not 401"
  if e2e_broken full:ingest; then
    password=another
  fi
  e2e_wait "$(e2e_broken full:ingest && echo 30 || echo 300)" e2e_full_push_taken "$password" "$line" \
    || e2e_fail ingest "the ingest does not take a line of the user small: $(e2e_full_push "$password" "$line")"
  e2e_wait 120 e2e_full_has_line small "$line" || e2e_fail ingest "the line is not in the tenant small"
}

# e2e_full_ask <mimir|loki> <tenant> <path> <curl argument...>: a store's answer, past the ingest.
e2e_full_ask() {
  local object=svc/mimir-gateway port=80
  [[ $1 == mimir ]] || object=svc/loki port=3100
  e2e_forwarded lgtm "$object" "$port" "$3" -G -H "X-Scope-OrgID: $2" "${@:4}"
}

e2e_full_has_line() {
  e2e_full_ask loki "$1" /loki/api/v1/query_range --data-urlencode "query={job=\"e2e\"} |= \"$2\"" --data-urlencode since=1h | jq -e '.data.result | length > 0'
}

# e2e_full_newest <mimir|loki> <tenant> <selector>: when the newest sample or line of the last half hour was made, in seconds; 0 for none.
e2e_full_newest() {
  local answer
  if [[ $1 == mimir ]]; then
    answer=$(e2e_full_ask mimir "$2" /prometheus/api/v1/query --data-urlencode "query=max(max_over_time(timestamp($3)[30m:15s]))") || return 1
    jq -er 'select(.status == "success") | (.data.result[0].value[1] // "0") | tonumber | floor' <<<"$answer"
  else
    answer=$(e2e_full_ask loki "$2" /loki/api/v1/query_range --data-urlencode "query=$3" --data-urlencode since=30m --data-urlencode limit=1 --data-urlencode direction=backward) || return 1
    jq -er 'select(.status == "success") | [.data.result[].values[][0] | tonumber / 1000000000 | floor] | max // 0' <<<"$answer"
  fi
}

# e2e_full_newer <seconds> <mimir|loki> <tenant> <selector>: the store has something made after that time.
e2e_full_newer() {
  local newest
  newest=$(e2e_full_newest "${@:2}") || return 1
  ((newest > $1))
}

# Cluster-sends: something new of each signal the cluster states arrives.
e2e_judge_full_cluster_sends() {
  local since signal limit=600
  local -A selector=([metrics]='up{cluster="small"}' [logs]='{cluster="small", log_type!="audit"}' [audit]='{cluster="small", log_type="audit"}')
  yq -o json -I0 .telemetry.signals "$E2E_PROJECT/topology/clusters/small.yaml" | jq -e 'sort == ["audit", "logs", "metrics"]' \
    || e2e_fail cluster-sends "the cluster's signals are not the three this step looks for"
  if e2e_broken full:cluster-sends; then
    limit=120
    kubectl --request-timeout=30s -n alloy get daemonsets -o name | while read -r set; do
      kubectl --request-timeout=30s -n alloy patch "$set" -p '{"spec":{"template":{"spec":{"nodeSelector":{"e2e":"none"}}}}}'
    done
    kubectl --request-timeout=130s -n alloy wait --for=delete pod -l app.kubernetes.io/instance=alloy --timeout=120s
  fi
  since=$(date +%s)
  for signal in metrics logs audit; do
    e2e_wait "$limit" e2e_full_newer "$since" "$([[ $signal == metrics ]] && echo mimir || echo loki)" "$F_CLUSTER_TENANTS" "${selector[$signal]}" \
      || e2e_fail cluster-sends "nothing new of the cluster's $signal arrives"
    echo "$signal: arrives"
  done
}

F_HOST_METRICS='up{host="small-host"}'
F_HOST_LOGS='{host="small-host"}'

# Host-sends: nothing of the host is in the tenant hosts until host configure runs with the ingest stated; then its metrics and journal arrive.
e2e_judge_full_host_sends() {
  local since newest limit=600
  for newest in "$(e2e_full_newest mimir hosts "$F_HOST_METRICS")" "$(e2e_full_newest loki hosts "$F_HOST_LOGS")"; do
    [[ $newest == 0 ]] || e2e_fail host-sends "the tenant hosts must be empty before the host is configured (newest: ${newest:-no answer})"
  done
  since=$(date +%s)
  e2e_adopter autark8s host configure "$E2E_HOST_NAME" --apply
  if e2e_broken full:host-sends; then
    limit=120
    e2e_host_ssh systemctl stop alloy
    since=$(date +%s)
  fi
  e2e_wait "$limit" e2e_full_newer "$since" mimir hosts "$F_HOST_METRICS" || e2e_fail host-sends "no metric of the host arrives"
  e2e_wait "$limit" e2e_full_newer "$since" loki hosts "$F_HOST_LOGS" || e2e_fail host-sends "no log line of the host arrives"
}

# Host-stops: after observability unset and host configure nothing new of the host arrives, and the cluster's metrics still do.
# unset is refused while the project lists LGTM, so it is taken out first; nothing is pushed, so the stack stays to be asked, and the project is put back.
e2e_judge_full_host_stops() {
  local p=$E2E_PROJECT stopped store selector newest
  git -C "$p" add -A
  git -C "$p" -c user.name=e2e -c user.email=e2e@example.invalid commit -q --allow-empty -m "Before the ingest is dropped"
  e2e_full_newer "$(($(date +%s) - 180))" mimir hosts "$F_HOST_METRICS" || e2e_fail host-stops "the host sends nothing before the ingest is dropped"
  if e2e_adopter autark8s observability unset --apply; then
    e2e_fail host-stops "observability unset ran on a project whose cluster lists LGTM"
  fi
  yq -i 'del(.resources[] | select(. == "lgtm"))' "$p/kubernetes/small/apps/kustomization.yaml"
  e2e_adopter autark8s observability unset --apply
  e2e_adopter autark8s host configure "$E2E_HOST_NAME" --apply
  git -C "$p" reset -q --hard
  if e2e_broken full:host-stops; then
    e2e_host_ssh systemctl start alloy
  else
    e2e_host_alloy inactive disabled || e2e_fail host-stops "Alloy is not off after host configure"
  fi
  # What Alloy sent as it stopped is in by then; a scrape is due each minute.
  sleep 15
  stopped=$(date +%s)
  sleep 180
  e2e_full_newer "$stopped" mimir "$F_CLUSTER_TENANTS" 'up{cluster="small"}' || e2e_fail host-stops "the cluster's metrics stopped too, so the ingest can't show that the host's did"
  for store in mimir loki; do
    selector=$F_HOST_METRICS
    [[ $store == mimir ]] || selector=$F_HOST_LOGS
    newest=$(e2e_full_newest "$store" hosts "$selector") || e2e_fail host-stops "$store does not answer"
    echo "$store: the host's newest is of $newest, and it was stopped by $stopped"
    ((newest > 0)) || e2e_fail host-stops "$store lost what the host sent before"
    ((newest <= stopped)) || e2e_fail host-stops "$store still gets the host's telemetry"
  done
}

e2e_full_stage() {
  local step
  e2e_select_host small-host
  export E2E_ON_KEEP=e2e_host_kept
  e2e_step repository "$E2E_WORK/repository.log" e2e_judge_repository
  e2e_host_home
  e2e_step host-project "$E2E_WORK/host-project.log" e2e_host_project
  e2e_step host-add "$E2E_WORK/host-add.log" e2e_init_host
  e2e_step full-cluster "$E2E_WORK/full-cluster.log" e2e_full_cluster
  e2e_step state "$E2E_WORK/state.log" e2e_judge_state
  e2e_step check "$E2E_WORK/check.log" e2e_judge_init_check
  e2e_step hosts "$E2E_WORK/hosts.log" e2e_install_pair
  cat "$E2E_WORK/small-host.known_hosts" >"$E2E_HOME/.ssh/known_hosts"
  e2e_step vms "$E2E_WORK/vms.log" e2e_judge_vms
  e2e_cluster_stage
  e2e_step observability "$E2E_WORK/observability.log" e2e_full_observability
  for step in certificates ingest cluster-sends host-sends host-stops; do
    e2e_step "$step" "$E2E_WORK/$step.log" "e2e_judge_full_${step//-/_}"
  done
  e2e_say "full: every step passed"
}
