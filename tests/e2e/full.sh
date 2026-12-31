#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run for the full stage, after cluster.sh and init.sh: the init stage's project with what a real one has.
# The base: a vSwitch with a public address, a data disk, a DNS writer, the shared Gateway, and certificates from the namespace's ACME service.
# Then observability: buckets in the namespace's S3 service, the cluster as the project's ingest, LGTM on it with its sign-in and alerts, and the host's Alloy.
# To add a judgement: a function e2e_judge_full_<step> here, its step in e2e_full_stage, and its --break in tests/e2e/run.
# host-stops comes last: it leaves the host's Alloy off.

F_CERTS=(observability-tls grafana-tls)
F_BUCKETS=(e2e-mimir e2e-loki e2e-tempo)
F_LGTM=kubernetes/small/apps/lgtm
# The tenant of the ingest's cluster: its own name.
F_TENANT=small
F_ALERTS=http://receiver.e2e-alerts.svc.cluster.local:8080/cgi-bin/alert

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
    printf %s "$2" | jq -Rs . | e2e_adopter sops set --value-stdin "$file" "[\"stringData\"][\"$1\"]"
    shift 2
  done
}

# The DNS driver of the tree, under the version of its last release: the cluster runs that release's image.
e2e_full_driver() {
  local release
  release=$(e2e_newest_release adi/drivers/rfc2136/) || e2e_fail full-cluster "GitHub names no release of the rfc2136 driver"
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
  e2e_adopter autark8s vswitch add public --vlan 4000 --cluster small --subnet "$network.$((${gateway##*.} - 1))/28=$gateway"
  e2e_adopter autark8s vswitch address add public small "$network.$((${gateway##*.} + 1))/32"
  e2e_adopter autark8s cluster component add small infra:envoy-gateway
  e2e_adopter autark8s cluster signal add small traces --apply
  key=$(e2e_service dns | jq -c .key)
  e2e_full_secret external-dns/dns-main kubernetes/small/controllers/dns-main.sops.yaml \
    tsig_key_name "$(jq -r .name <<<"$key")" tsig_secret "$(jq -r .secret <<<"$key")" tsig_algorithm "$(jq -r .algorithm <<<"$key")"
  e2e_adopter autark8s cluster sync small --files-only
  yq -i '.patches += [{"patch": "apiVersion: storage.k8s.io/v1\nkind: StorageClass\nmetadata: {name: any-disk, annotations: {storageclass.kubernetes.io/is-default-class: \"true\"}}\n"}]' \
    "$p/kubernetes/small/controllers/kustomization.yaml"
  git -C "$p" add -A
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
    ingester: { resources: { requests: { memory: 256Mi } } }
    kafka: { resources: { requests: { memory: 512Mi } } }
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
    singleBinary: { resources: { requests: { memory: 512Mi } } }
---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: { name: tempo, namespace: lgtm }
spec:
  values:
    tempo: { resources: { requests: { memory: 512Mi } } }
---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: { name: grafana, namespace: lgtm }
spec:
  values:
    resources: { requests: { memory: 256Mi } }
YAML
  yq -i '.patches += [{"path": "requests-patch.yaml"}]' "$E2E_PROJECT/$F_LGTM/kustomization.yaml"
}

# Sign-in to Grafana: the namespace's issuer and its endpoints, and a user in the group admin.
# In the stack's overlay: the issuer's port in Grafana's network policy and the trusted roots.
e2e_full_sign_in() {
  local p=$E2E_PROJECT issuer host
  autark8s-dev user add e2e-admin --role admin --email e2e-admin@example.invalid --namespace "$E2E_NS" >/dev/null
  autark8s-dev user add e2e-stranger --role stranger --email e2e-stranger@example.invalid --namespace "$E2E_NS" >/dev/null
  issuer=$(e2e_service oidc | jq -er .issuer)
  host=$(yq -er .data.OIDC_HOST "$p/kubernetes/settings/operator-oidc-vars.yaml")
  e2e_wait 60 curl -fsS --max-time 10 -o "$E2E_WORK/issuer.json" "$issuer/.well-known/openid-configuration" || e2e_fail observability "the issuer does not answer"
  AUTH=$(jq -er .authorization_endpoint "$E2E_WORK/issuer.json") TOKEN=$(jq -er .token_endpoint "$E2E_WORK/issuer.json") USERINFO=$(jq -er .userinfo_endpoint "$E2E_WORK/issuer.json") yq -i '
    .data.GRAFANA_OIDC_AUTH_URL = strenv(AUTH) | .data.GRAFANA_OIDC_TOKEN_URL = strenv(TOKEN) | .data.GRAFANA_OIDC_USERINFO_URL = strenv(USERINFO)' \
    "$p/kubernetes/settings/operator-oidc-vars.yaml"
  PATCH=$(jq -n --arg host "${host%:*}" --arg port "${host##*:}" '[
    {op: "replace", path: "/spec/egress/0/toFQDNs/0/matchName", value: $host},
    {op: "add", path: "/spec/egress/0/toPorts/0/ports/-", value: {port: $port, protocol: "TCP"}}]') \
    yq -i '.patches += [{"target": {"kind": "CiliumNetworkPolicy", "name": "grafana"}, "patch": strenv(PATCH)}]' "$p/$F_LGTM/kustomization.yaml"
  cat >"$p/$F_LGTM/grafana-patch.yaml" <<'YAML'
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata: { name: grafana, namespace: lgtm }
spec:
  values:
    env: { SSL_CERT_FILE: /etc/trust-roots/bundle.pem }
    extraConfigmapMounts:
      - { name: trust-roots, configMap: autark8s-trust-roots, mountPath: /etc/trust-roots, readOnly: true }
YAML
  yq -i '.patches += [{"path": "grafana-patch.yaml"}]' "$p/$F_LGTM/kustomization.yaml"
}

# Alert delivery: each tenant's webhook and the dead man's switch at a receiver in the cluster, and Alertmanager's egress to it.
e2e_full_alerting() {
  local p=$E2E_PROJECT
  yq -i '.spec.egress += [{
    "toEndpoints": [{"matchLabels": {"k8s:io.kubernetes.pod.namespace": "e2e-alerts", "app": "receiver"}}],
    "toPorts": [{"ports": [{"port": "8080", "protocol": "TCP"}]}]}]' "$p/$F_LGTM/alertmanager-egress.yaml"
  e2e_full_secret lgtm/alertmanager-slack "$F_LGTM/alertmanager-slack.sops.yaml" "$F_TENANT" "$F_ALERTS/$F_TENANT" hosts "$F_ALERTS/hosts"
  e2e_full_secret lgtm/alertmanager-dead-mans-switch "$F_LGTM/alertmanager-dead-mans-switch.sops.yaml" url "$F_ALERTS/watchdog"
}

# e2e_full_lists <kustomization>: whether it lists the stack.
e2e_full_lists() {
  yq -e '.resources // [] | any_c(. == "lgtm")' "$E2E_PROJECT/kubernetes/small/$1/kustomization.yaml" >/dev/null 2>&1
}

# e2e_full_waits <output>: the stack waits: nothing lists it, and the output names each thing it waits for.
e2e_full_waits() {
  local file layer
  for layer in apps configs/platform-monitoring; do
    ! e2e_full_lists "$layer" || e2e_fail observability "$layer lists a stack whose folder is not filled in"
  done
  for file in object-storage.yaml object-storage-egress.yaml observability-s3.sops.yaml grafana-oidc.sops.yaml alertmanager-dead-mans-switch.sops.yaml; do
    grep -qE "^ *(lgtm: +)?$F_LGTM/$file " "$1" || e2e_fail observability "the output does not name $file, which the stack waits for"
  done
}

# Observability, by the steps of docs/capabilities/observability.md: the buckets, the ingest, the stack and its Secrets. The commands make the hosts' password and the ingest's list.
e2e_full_observability() {
  local p=$E2E_PROJECT bucket endpoint layer
  for bucket in "${F_BUCKETS[@]}"; do
    autark8s-dev bucket add "$bucket" --namespace "$E2E_NS" >/dev/null
  done
  e2e_adopter autark8s observability set --cluster small --apply | tee "$E2E_WORK/ingest-set.out"
  e2e_full_waits "$E2E_WORK/ingest-set.out"
  e2e_adopter autark8s cluster sync small --files-only | tee "$E2E_WORK/ingest-waits.out"
  e2e_full_waits "$E2E_WORK/ingest-waits.out"
  endpoint=$(e2e_s3 .endpoint)
  endpoint=${endpoint#https://}
  ENDPOINT=$endpoint MIMIR=${F_BUCKETS[0]} LOKI=${F_BUCKETS[1]} TEMPO=${F_BUCKETS[2]} yq -i '.data = {
    "S3_ENDPOINT": strenv(ENDPOINT), "S3_REGION": "us-east-1", "S3_BUCKET_MIMIR": strenv(MIMIR), "S3_BUCKET_LOKI": strenv(LOKI), "S3_BUCKET_TEMPO": strenv(TEMPO)}' \
    "$p/$F_LGTM/object-storage.yaml"
  HOST=${endpoint%:*} PORT=${endpoint##*:} yq -i '.specs[0].egress = [{
    "toFQDNs": [{"matchName": strenv(HOST)}, {"matchPattern": "*." + strenv(HOST)}],
    "toPorts": [{"ports": [{"port": strenv(PORT), "protocol": "TCP"}]}]}] | .specs[0].egress anchor = "store"' "$p/$F_LGTM/object-storage-egress.yaml"
  e2e_full_sign_in
  e2e_full_alerting
  e2e_full_secret lgtm/observability-s3 "$F_LGTM/observability-s3.sops.yaml" AWS_ACCESS_KEY_ID "$(e2e_s3 .access_key.id)" AWS_SECRET_ACCESS_KEY "$(e2e_s3 .access_key.secret)"
  e2e_full_secret lgtm/grafana-oidc "$F_LGTM/grafana-oidc.sops.yaml" client-secret unused
  e2e_full_requests
  e2e_adopter autark8s cluster sync small --files-only
  for layer in apps configs/platform-monitoring; do
    e2e_full_lists "$layer" || e2e_fail observability "one sync does not list the stack in $layer once its folder is filled in"
  done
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

e2e_full_grafana_host() {
  echo "grafana.small.$(e2e_init_suffix)"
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

# e2e_full_issuers_local <suffix>: reads the ClusterIssuers; each is of ACME, solves by DNS-01 alone, and its server is under the suffix.
e2e_full_issuers_local() {
  jq -e --arg suffix ".$1" '(.items | length) > 0 and all(.items[].spec.acme;
    (.server | capture("^https://(?<host>[^/:]+)").host | endswith($suffix)) and (.caBundle // "" | length) > 0 and (.solvers | length) > 0 and all(.solvers[]; has("dns01")))'
}

# Certificates: adi-bridge runs, each issuer is the namespace's ACME service by DNS-01 and is Ready,
# and the ingest's and Grafana's names have the cluster's address and a certificate of it.
e2e_judge_full_certificates() {
  local host address cert limit=900
  address=$(e2e_full_address)
  kubectl --request-timeout=130s -n external-dns rollout status deployment/adi-bridge --timeout=120s || e2e_fail certificates "adi-bridge does not run"
  kubectl --request-timeout=30s get clusterissuers -o json | e2e_full_issuers_local "$(e2e_init_suffix)" || e2e_fail certificates "an issuer is not the namespace's ACME service by DNS-01"
  kubectl --request-timeout=130s wait --for=condition=Ready clusterissuer/letsencrypt-dns01 --timeout=120s || e2e_fail certificates "the issuer is not Ready"
  e2e_wait 900 kubectl --request-timeout=30s -n lgtm get "${F_CERTS[@]/#/certificate/}" || e2e_fail certificates "the stack's certificates are not in the cluster"
  if e2e_broken full:certificates; then
    limit=180
  fi
  for cert in "${F_CERTS[@]}"; do
    if ! e2e_wait "$limit" kubectl --request-timeout=30s -n lgtm wait --for=condition=Ready "certificate/$cert" --timeout=20s; then
      kubectl --request-timeout=30s -n lgtm describe certificates,orders,challenges || true
      e2e_fail certificates "the certificate $cert was not issued"
    fi
  done
  for host in "$(e2e_full_ingest_host)" "$(e2e_full_grafana_host)"; do
    e2e_wait 300 e2e_full_resolves "$host" "$address" || e2e_fail certificates "$host does not resolve to the cluster's address, $address"
    e2e_wait 300 e2e_full_tls_answers "$host" || e2e_fail certificates "https://$host does not answer with a certificate below the user's root"
    e2e_say "certificates: $host is at $address, with a certificate of the namespace's ACME service"
  done
}

e2e_full_stack_ready() {
  kubectl --request-timeout=30s -n lgtm get helmreleases -o json \
    | jq -e '([.items[].metadata.name] | sort) == ["grafana", "loki", "mimir", "tempo"] and all(.items[]; any(.status.conditions[]?; .type == "Ready" and .status == "True"))'
}

e2e_full_workloads_ready() {
  [[ -z $(e2e_workloads_not_ready) ]]
}

# e2e_full_push <password> <line> [user]: the status of the ingest's answer to a log line written as the user, or as hosts.
e2e_full_push() {
  local auth
  auth=$(printf 'user = "%s:%s"\n' "${3:-hosts}" "$1")
  jq -n --arg line "$2" --arg now "$(date +%s%N)" '{streams: [{stream: {job: "e2e"}, values: [[$now, $line]]}]}' >"$E2E_WORK/line.json"
  e2e_full_code -K - -H 'Content-Type: application/json' --data-binary "@$E2E_WORK/line.json" "https://$(e2e_full_ingest_host)/loki/api/v1/push" <<<"$auth"
}

e2e_full_push_taken() {
  [[ $(e2e_full_push "$@") == 204 ]]
}

# Ingest: the stack is Ready with every pod of it, the ingest refuses a writer with a wrong password, and keeps a line of one with the password a command made in its tenant.
e2e_judge_full_ingest() {
  local password code line
  password=$(e2e_adopter sops decrypt --extract '["alloy_ingest_password"]' "$E2E_HOSTS_PASSWORD_FILE")
  line="e2e $(openssl rand -hex 8)"
  if ! e2e_wait 1500 e2e_full_stack_ready; then
    kubectl --request-timeout=30s -n lgtm get helmreleases,pods,pvc || true
    e2e_fail ingest "a release of the stack is not Ready"
  fi
  e2e_wait 600 e2e_layers_ready || e2e_fail ingest "a Flux layer is not Ready"
  if ! e2e_wait 600 e2e_full_workloads_ready; then
    e2e_workloads_not_ready
    e2e_fail ingest "a workload of the cluster is not ready, though its release is"
  fi
  kubectl --request-timeout=30s -n lgtm get pods
  code=$(e2e_full_push wrong "$line")
  [[ $code == 401 ]] || e2e_fail ingest "the ingest answers a wrong password with $code, not 401"
  if e2e_broken full:ingest; then
    password=another
  fi
  e2e_wait "$(e2e_broken full:ingest && echo 30 || echo 300)" e2e_full_push_taken "$password" "$line" \
    || e2e_fail ingest "the ingest does not take a line of the user hosts: $(e2e_full_push "$password" "$line")"
  e2e_wait 120 e2e_full_has_line hosts "$line" || e2e_fail ingest "the line is not in the tenant hosts"
}

# e2e_full_ask <mimir|loki|tempo> <tenant> <path> <curl argument...>: a store's answer, past the ingest.
e2e_full_ask() {
  local object=svc/mimir-gateway port=80
  case $1 in
    loki) object=svc/loki port=3100 ;;
    tempo) object=svc/tempo port=3200 ;;
  esac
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

# e2e_full_send_trace <trace> [service]: a pod sends one span of the service, e2e by default, to the Alloy of its node, as an app does.
e2e_full_send_trace() {
  local now span
  now=$(date +%s)
  span=$(jq -nc --arg trace "$1" --arg service "${2:-e2e}" --arg now "$now" '{resourceSpans: [{resource: {attributes: [{key: "service.name", value: {stringValue: $service}}]},
    scopeSpans: [{spans: [{traceId: $trace, spanId: $trace[:16], name: "e2e-span", kind: 1, startTimeUnixNano: ($now + "000000000"), endTimeUnixNano: ($now + "500000000")}]}]}]}')
  kubectl --request-timeout=30s -n default apply -f - <<YAML
apiVersion: v1
kind: Pod
metadata:
  name: e2e-trace
spec:
  automountServiceAccountToken: false
  restartPolicy: OnFailure
  securityContext:
    runAsNonRoot: true
    runAsUser: 100
    seccompProfile: {type: RuntimeDefault}
  containers:
    - name: send
      image: curlimages/curl:8.12.1
      command: [sh, -c, 'curl -fsS --max-time 10 -H "Content-Type: application/json" --data-binary "\$SPAN" "http://\$NODE:4318/v1/traces"']
      env:
        - {name: NODE, valueFrom: {fieldRef: {fieldPath: status.hostIP}}}
        - {name: SPAN, value: '$span'}
      securityContext:
        allowPrivilegeEscalation: false
        capabilities: {drop: [ALL]}
YAML
}

# e2e_full_has_trace <trace>: Tempo has the trace, labelled with the cluster.
e2e_full_has_trace() {
  e2e_full_ask tempo "$F_TENANT" "/api/traces/$1" | jq -e '[.. | objects | select(.key? == "cluster") | .value.stringValue] | index("small") != null'
}

# Cluster-sends: something new of each signal the cluster states arrives.
e2e_judge_full_cluster_sends() {
  local since signal trace limit=600
  local -A selector=([metrics]='up{cluster="small"}' [logs]='{cluster="small", log_type!="audit"}' [audit]='{cluster="small", log_type="audit"}')
  yq -o json -I0 .telemetry.signals "$E2E_PROJECT/topology/clusters/small.yaml" | jq -e 'sort == ["audit", "logs", "metrics", "traces"]' \
    || e2e_fail cluster-sends "the cluster's signals are not the four this step looks for"
  if e2e_broken full:cluster-sends; then
    limit=120
    kubectl --request-timeout=30s -n alloy get daemonsets -o name | while read -r set; do
      kubectl --request-timeout=30s -n alloy patch "$set" -p '{"spec":{"template":{"spec":{"nodeSelector":{"e2e":"none"}}}}}'
    done
    kubectl --request-timeout=130s -n alloy wait --for=delete pod -l app.kubernetes.io/instance=alloy --timeout=120s
  fi
  since=$(date +%s)
  for signal in metrics logs audit; do
    e2e_wait "$limit" e2e_full_newer "$since" "$([[ $signal == metrics ]] && echo mimir || echo loki)" "$F_TENANT" "${selector[$signal]}" \
      || e2e_fail cluster-sends "nothing new of the cluster's $signal arrives"
    echo "$signal: arrives"
  done
  trace=$(openssl rand -hex 16)
  e2e_full_send_trace "$trace"
  if ! e2e_wait 180 e2e_full_has_trace "$trace"; then
    kubectl --request-timeout=30s -n default logs e2e-trace || true
    e2e_fail cluster-sends "a pod's trace does not arrive"
  fi
  echo "$trace" >"$E2E_WORK/trace"
  echo "traces: arrives"
}

# What receives the alerts: it keeps each request as a line, <path> <body>.
# And one alert that fires per way a rule goes: on the cluster's metrics and for the hosts by Mimir's ruler, on the cluster's logs by Loki's.
e2e_full_receiver() {
  kubectl --request-timeout=30s apply -f - <<'YAML'
apiVersion: v1
kind: Namespace
metadata: { name: e2e-alerts }
---
apiVersion: v1
kind: ConfigMap
metadata: { name: receiver, namespace: e2e-alerts }
data:
  alert: |
    #!/bin/sh
    echo "$PATH_INFO $(head -c "$CONTENT_LENGTH" | tr '\n' ' ')" >>/tmp/alerts
    printf 'Content-Type: text/plain\r\n\r\nok'
---
apiVersion: v1
kind: Pod
metadata: { name: receiver, namespace: e2e-alerts, labels: { app: receiver } }
spec:
  automountServiceAccountToken: false
  securityContext: { runAsNonRoot: true, runAsUser: 100, seccompProfile: { type: RuntimeDefault } }
  containers:
    - name: receiver
      image: busybox:1.37.0
      command: [httpd, -f, -p, "8080", -h, /www]
      readinessProbe: { tcpSocket: { port: 8080 } }
      securityContext: { allowPrivilegeEscalation: false, capabilities: { drop: [ALL] } }
      volumeMounts: [{ name: receiver, mountPath: /www/cgi-bin }]
  volumes:
    - name: receiver
      configMap: { name: receiver, defaultMode: 0555 }
---
apiVersion: v1
kind: Service
metadata: { name: receiver, namespace: e2e-alerts }
spec:
  selector: { app: receiver }
  ports: [{ port: 8080 }]
---
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata: { name: receiver, namespace: e2e-alerts }
spec:
  podSelector: { matchLabels: { app: receiver } }
  policyTypes: [Ingress]
  ingress:
    - from: [{ namespaceSelector: { matchLabels: { kubernetes.io/metadata.name: lgtm } } }]
      ports: [{ protocol: TCP, port: 8080 }]
---
apiVersion: monitoring.coreos.com/v1
kind: PrometheusRule
metadata: { name: cluster-metric, namespace: e2e-alerts }
spec:
  groups:
    - name: e2e-cluster-metric
      rules: [{ alert: E2eClusterMetric, expr: 'count(up{cluster="small"}) > 0', labels: { severity: warning }, annotations: { summary: e2e cluster metric, description: Fires by design. } }]
---
apiVersion: monitoring.coreos.com/v1
kind: PrometheusRule
metadata: { name: cluster-log, namespace: e2e-alerts, labels: { autark8s.org/ruler: loki } }
spec:
  groups:
    - name: e2e-cluster-log
      rules: [{ alert: E2eClusterLog, expr: 'sum(count_over_time({cluster="small"}[5m])) > 0', labels: { severity: warning }, annotations: { summary: e2e cluster log, description: Fires by design. } }]
---
apiVersion: monitoring.coreos.com/v1
kind: PrometheusRule
metadata: { name: hosts-metric, namespace: e2e-alerts, labels: { autark8s.org/tenant: hosts } }
spec:
  groups:
    - name: e2e-hosts-metric
      rules: [{ alert: E2eHostsMetric, expr: vector(1), labels: { severity: warning }, annotations: { summary: e2e hosts metric, description: Fires by design. } }]
YAML
  kubectl --request-timeout=130s -n e2e-alerts wait --for=condition=Ready pod/receiver --timeout=120s
}

# e2e_full_alerted <path> <text>: the receiver got an alert with the text at the path.
e2e_full_alerted() {
  kubectl --request-timeout=30s -n e2e-alerts exec receiver -- cat /tmp/alerts | rg "^/($1) .*$2"
}

# Alerts: a rule of the cluster's and one of the hosts' reach their tenant's receiver, and Watchdog reaches the dead man's switch.
e2e_judge_full_alerts() {
  local limit=600
  if e2e_broken full:alerts; then
    limit=180
    flux --timeout=1m suspend kustomization apps
    kubectl --request-timeout=30s -n lgtm delete ciliumnetworkpolicy mimir-alertmanager-egress
  fi
  e2e_full_receiver
  e2e_wait "$limit" e2e_full_alerted watchdog Watchdog || e2e_fail alerts "Watchdog does not reach the dead man's switch"
  e2e_wait "$limit" e2e_full_alerted "$F_TENANT" "e2e cluster metric" || e2e_fail alerts "an alert on the cluster's metrics is not delivered"
  e2e_wait "$limit" e2e_full_alerted "$F_TENANT" "e2e cluster log" || e2e_fail alerts "an alert of Loki's ruler is not delivered"
  e2e_wait "$limit" e2e_full_alerted hosts "e2e hosts metric" || e2e_fail alerts "an alert of the hosts is not delivered"
}

# e2e_full_snapshot_alert no | yes <since>: whether the expression of EtcdSnapshotMissing holds in the cluster's metrics. Yes is through the
# last four minutes, longer than from one run to the next, and all of them after <since>, in seconds, since it holds too while there is no job.
e2e_full_snapshot_alert() {
  local expr answer
  [[ $1 == no ]] || (($(date +%s) - $2 > 240)) || return 1
  expr=$(kubectl --request-timeout=30s -n etcd-backup get prometheusrules -o json | jq -er '[.items[].spec.groups[].rules[] | select(.alert == "EtcdSnapshotMissing") | .expr] | select(length == 1) | .[0]') || return 1
  [[ $1 == no ]] || expr="count_over_time(($expr)[4m:30s]) >= 8"
  answer=$(e2e_full_ask mimir "$F_TENANT" /prometheus/api/v1/query --data-urlencode "query=$expr") || return 1
  jq -e --arg want "$1" '.status == "success" and (.data.result | length > 0) == ($want == "yes")' <<<"$answer"
}

e2e_full_snapshot_succeeded() {
  e2e_full_ask mimir "$F_TENANT" /prometheus/api/v1/query --data-urlencode 'query=kube_cronjob_status_last_successful_time{cronjob="etcd-backup"}' | jq -e '.data.result | length > 0'
}

# The alert's two hours are promtool's to show: here the metrics it reads are there, and say the same of a good job and of a broken one.
e2e_judge_full_snapshots() {
  local since
  e2e_schedule_on
  e2e_wait 900 e2e_full_snapshot_succeeded || e2e_fail snapshots "the metrics show no snapshot that succeeded"
  e2e_wait 300 e2e_full_snapshot_alert no || e2e_fail snapshots "the alert's expression is true for a job that succeeds"
  if ! e2e_broken full:snapshots; then
    e2e_schedule_credential wrong wrong
    e2e_push "Break the snapshots' credential"
    flux --timeout=5m reconcile kustomization flux-system --with-source
  fi
  since=$(date +%s)
  e2e_wait 900 e2e_full_snapshot_alert yes "$since" || e2e_fail snapshots "the alert's expression is not true for a job with a wrong credential"
  kubectl --request-timeout=30s -n etcd-backup get jobs,pods
  e2e_schedule_off
}

# e2e_full_browser <jar> <curl argument...>: a request with a browser's cookies, its certificate checked against the user's root alone.
e2e_full_browser() {
  curl -sS --max-time 30 --cacert "$E2E_PROJECT/$E2E_ROOT_FILE" -b "$1" -c "$1" "${@:2}"
}

# e2e_full_signed_in <name>: signs the user in to Grafana by the code flow, and prints the cookie jar.
e2e_full_signed_in() {
  local jar=$E2E_WORK/$1.cookies grafana page back
  grafana=https://$(e2e_full_grafana_host)
  rm -f "$jar"
  page=$(e2e_full_browser "$jar" -o /dev/null -w '%{redirect_url}' "$grafana/login/generic_oauth")
  [[ $page == "$(jq -er .authorization_endpoint "$E2E_WORK/issuer.json")?"* ]] || return 1
  back=$(e2e_full_browser "$jar" -o /dev/null -w '%{redirect_url}' --data-urlencode "username=$1" --data claims= "$page")
  [[ $back == "$grafana/login/generic_oauth?"* ]] || return 1
  e2e_full_browser "$jar" -o /dev/null "$back" || return 1
  echo "$jar"
}

# Sign-in: a user of the group admin signs in to Grafana as Admin and sees the cluster's metrics, logs and trace; one of no such group does not get in.
e2e_judge_full_sign_in() {
  local grafana jar name=e2e-admin query="/api/datasources/proxy/uid"
  grafana=https://$(e2e_full_grafana_host)
  if e2e_broken full:sign-in; then
    name=e2e-stranger
  fi
  jar=$(e2e_full_signed_in "$name") || e2e_fail sign-in "Grafana and the issuer do not complete the code flow"
  e2e_full_browser "$jar" "$grafana/api/user/orgs" | jq -e 'type == "array" and .[0].role == "Admin"' || e2e_fail sign-in "$name is not signed in as Admin"
  e2e_full_browser "$jar" -G "$grafana$query/mimir-clusters/api/v1/query" --data-urlencode 'query=up{cluster="small"}' | jq -e '.data.result | length > 0' \
    || e2e_fail sign-in "Grafana does not show the cluster's metrics"
  e2e_full_browser "$jar" -G "$grafana$query/loki-clusters/loki/api/v1/query_range" --data-urlencode 'query={cluster="small"}' --data-urlencode since=30m | jq -e '.data.result | length > 0' >/dev/null \
    || e2e_fail sign-in "Grafana does not show the cluster's logs"
  e2e_full_browser "$jar" "$grafana$query/tempo/api/traces/$(cat "$E2E_WORK/trace")" | rg -q e2e-span || e2e_fail sign-in "Grafana does not show the cluster's trace"
  jar=$(e2e_full_signed_in e2e-stranger) || e2e_fail sign-in "the issuer does not sign the stranger in"
  [[ $(e2e_full_browser "$jar" -o /dev/null -w '%{http_code}' "$grafana/api/user") == 401 ]] || e2e_fail sign-in "a user of neither group is signed in to Grafana"
}

# The second writer: a cluster of the project that is never built. The step writes what its Alloy would, with its password.
F_LATE=late

# e2e_full_grafana <jar> <path>: Grafana's answer to the signed-in user.
e2e_full_grafana() {
  local grafana
  grafana=https://$(e2e_full_grafana_host)
  e2e_full_browser "$1" -f "$grafana$2" && return
  # After ten minutes Grafana takes a session only once the browser has renewed it.
  e2e_full_browser "$1" -f -o /dev/null -X POST "$grafana/api/user/auth-tokens/rotate" || return 1
  e2e_full_browser "$1" -f "$grafana$2"
}

# e2e_full_late_sources <jar> <count>: Grafana has that many data sources of the second writer's own.
e2e_full_late_sources() {
  e2e_full_grafana "$1" /api/datasources | jq -e --arg t "$F_LATE" --argjson n "$2" '[.[].uid | select(. == "alertmanager-" + $t or . == "mimir-rules-" + $t)] | length == $n'
}

# e2e_full_late_seen <jar> <line>: Grafana shows the second writer's line among the clusters'.
e2e_full_late_seen() {
  e2e_full_grafana "$1" "/api/datasources/proxy/uid/loki-clusters/loki/api/v1/query_range?query=%7Bjob%3D%22e2e%22%7D&since=1h" | rg -q "$2"
}

# e2e_full_late_rule: writes an alert that always fires as the second writer, through the ingest as its Alloy does.
e2e_full_late_rule() {
  local rule='{name: e2e-late, rules: [{alert: E2eLate, expr: vector(1), labels: {severity: warning}, annotations: {summary: e2e late metric}}]}'
  [[ $(e2e_full_code -K - -H 'Content-Type: application/yaml' --data-binary "$rule" "https://$(e2e_full_ingest_host)/mimir/prometheus/config/v1/rules/e2e%2Flate" \
    <<<"user = \"$F_LATE:$1\"") == 202 ]]
}

# e2e_full_late_fires: the second writer's Alertmanager has its alert.
e2e_full_late_fires() {
  e2e_full_ask mimir "$F_LATE" /alertmanager/api/v2/alerts | jq -e 'any(.[]; .labels.alertname == "E2eLate")'
}

# e2e_full_late_loaded: Mimir's scraped metrics say that the second writer's config is loaded.
e2e_full_late_loaded() {
  e2e_full_ask mimir "$F_TENANT" /prometheus/api/v1/query --data-urlencode "query=cortex_alertmanager_config_last_reload_successful{user=\"$F_LATE\"} == 1" | jq -e '.data.result | length > 0'
}

# e2e_full_late_rules: the second writer's rules as Mimir's ruler has them; a tenant without any is answered with 404.
e2e_full_late_rules() {
  e2e_forwarded lgtm svc/mimir-gateway 80 /prometheus/config/v1/rules -H "X-Scope-OrgID: $F_LATE" --no-fail -w '\n%{http_code}\n'
}

# e2e_full_late_failures: how many notifications of the second writer's failed, by what Mimir counts; nothing when the ingest's own tenant can't be asked.
e2e_full_late_failures() {
  e2e_full_ask mimir "$F_TENANT" /prometheus/api/v1/query \
    --data-urlencode "query=sum({__name__=~\"cortex_alertmanager_notifications_failed_total|cortex_prometheus_notifications_(errors|dropped)_total\", user=\"$F_LATE\"})" \
    | jq -er 'select(.status == "success") | .data.result[0].value[1] // "0"'
}

# e2e_full_late_pushed <message>: commits what the commands changed, and has Flux apply it.
e2e_full_late_pushed() {
  e2e_push "$1"
  flux --timeout=5m reconcile source git flux-system
  flux --timeout=10m reconcile kustomization apps
}

# Tenants: a cluster added later is a tenant with nothing edited at the ingest; its alerts go nowhere without an error, then to its webhook;
# once it is out of the project it leaves Grafana, and the rule it left behind is reported until it is deleted.
e2e_judge_full_tenants() {
  local p=$E2E_PROJECT jar password line hand failures received rules
  jar=$(e2e_full_signed_in e2e-admin) || e2e_fail tenants "the admin can't sign in to Grafana"
  e2e_full_late_sources "$jar" 0 || e2e_fail tenants "Grafana has a data source of $F_LATE before it is added"

  e2e_adopter autark8s cluster add "$F_LATE" --host "$E2E_HOST_NAME" --api-hostname "api.$F_LATE.$(e2e_init_suffix)" \
    --state-s3-bucket "$E2E_BUCKET" --state-s3-endpoint "$(e2e_s3 .endpoint)" --state-s3-region us-east-1 \
    --modules "$E2E_ROOT/tofu/modules" --tag "$(e2e_newest_release '')"
  hand=$(git -C "$p" status --porcelain --untracked-files=all -- "$F_LGTM" | rg -v "$F_LGTM/(generated/|ingest-htpasswd\.sops\.yaml)" || true)
  [[ -z $hand ]] || e2e_fail tenants "adding a cluster changed more at the ingest than what is derived: $hand"
  git -C "$p" status --short -- "$F_LGTM"
  if e2e_broken full:tenants; then
    git -C "$p" checkout -- "$F_LGTM/generated"
    git -C "$p" clean -fdq -- "$F_LGTM/generated"
  fi
  e2e_full_late_pushed "Add a second writer"
  password=$(e2e_adopter sops decrypt --extract '["stringData"]["password"]' "kubernetes/$F_LATE/controllers/alloy/alloy-ingest.sops.yaml")
  line="e2e late $(openssl rand -hex 8)"
  e2e_wait 300 e2e_full_push_taken "$password" "$line" "$F_LATE" || e2e_fail tenants "the ingest does not take a line of $F_LATE"
  e2e_wait "$(e2e_broken full:tenants && echo 120 || echo 600)" e2e_full_late_sources "$jar" 2 || e2e_fail tenants "Grafana has no data sources of $F_LATE"
  e2e_wait 300 e2e_full_late_seen "$jar" "$line" || e2e_fail tenants "Grafana does not show the line of $F_LATE among the clusters'"
  echo "a second writer: in Grafana, with nothing edited at the ingest"

  # Mimir answers an alert with 500 until it has loaded the config of its tenant.
  e2e_wait 300 e2e_full_late_loaded || e2e_fail tenants "Mimir's metrics do not say that the config of $F_LATE is loaded"
  e2e_wait 60 e2e_full_late_rule "$password" || e2e_fail tenants "the ingest does not take a rule of $F_LATE"
  e2e_wait 600 e2e_full_late_fires || e2e_fail tenants "the alert of $F_LATE is not in its Alertmanager"
  # A group's first notification follows 30 seconds after the alert, and the counters are scraped each minute.
  sleep 180
  e2e_full_late_fires || e2e_fail tenants "the alert of $F_LATE left its Alertmanager"
  failures=$(e2e_full_late_failures) || e2e_fail tenants "Mimir's counters can't be asked"
  [[ $failures == 0 ]] || e2e_fail tenants "$failures notifications of $F_LATE failed, though it has no destination"
  received=$(kubectl --request-timeout=30s -n e2e-alerts exec receiver -- cat /tmp/alerts) || e2e_fail tenants "the receiver can't be read"
  [[ -n $received ]] || e2e_fail tenants "the receiver lost what it got before"
  ! rg "^/$F_LATE " <<<"$received" || e2e_fail tenants "an alert of $F_LATE was sent before it had a webhook"
  kubectl --request-timeout=30s -n lgtm logs mimir-alertmanager-0 --all-containers --since=10m | rg "$F_LATE" || true
  echo "no destination: its alert fires, nothing is sent, and nothing failed"

  e2e_adopter sops set "$F_LGTM/alertmanager-slack.sops.yaml" "[\"stringData\"][\"$F_LATE\"]" "\"$F_ALERTS/$F_LATE\""
  e2e_adopter autark8s cluster sync small --files-only
  e2e_full_late_pushed "Give the second writer a webhook"
  e2e_wait 900 e2e_full_alerted "$F_LATE" "e2e late metric" || e2e_fail tenants "the alert of $F_LATE does not reach its webhook"
  ! e2e_full_alerted "$F_TENANT" "Tenant $F_LATE had" || e2e_fail tenants "$F_LATE is reported while it is still a writer"
  echo "a webhook: its alert arrives"

  rm -r "${p:?}/kubernetes/${F_LATE:?}" "${p:?}/topology/clusters/${F_LATE:?}.yaml"
  e2e_adopter autark8s cluster sync small --files-only | tee "$E2E_WORK/tenant-leaves"
  rg -q "^tenants: $F_LATE leaves the ingest" "$E2E_WORK/tenant-leaves" || e2e_fail tenants "the sync does not say that $F_LATE leaves"
  e2e_full_late_pushed "Take the second writer out"
  e2e_wait 900 e2e_full_late_sources "$jar" 0 || e2e_fail tenants "Grafana still has a data source of $F_LATE"
  echo "a writer that goes: out of Grafana"
  e2e_wait 1500 e2e_full_alerted "$F_TENANT" "Tenant $F_LATE had" || e2e_fail tenants "the rule $F_LATE left behind is not reported"
  echo "a forgotten rule: MimirAlertsNotDelivered names $F_LATE"

  e2e_full_late_rules | rg '^e2e/late:' || e2e_fail tenants "the rules of $F_LATE are not listed"
  e2e_forwarded lgtm svc/mimir-gateway 80 /prometheus/config/v1/rules/e2e%2Flate -X DELETE -H "X-Scope-OrgID: $F_LATE"
  rules=$(e2e_full_late_rules) || e2e_fail tenants "Mimir can't be asked for the rules of $F_LATE"
  rg -q '^(200|404)$' <<<"$rules" || e2e_fail tenants "Mimir does not say which rules $F_LATE has: $rules"
  ! rg '^e2e/late:' <<<"$rules" || e2e_fail tenants "the rules of $F_LATE are still there"
  e2e_full_has_line "$F_LATE" "$line" || e2e_fail tenants "what $F_LATE stored is gone"
  echo "its rules: deleted as the runbook says, and what it stored is still there"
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

# e2e_full_hours: the duration on stdin in hours, in the units of any of the stores.
e2e_full_hours() {
  jq -Rer '[scan("([0-9]+)(ms|[ywdhms])") | (.[0] | tonumber) * {y: 31536000, w: 604800, d: 86400, h: 3600, m: 60, s: 1, ms: 0}[.[1]]] | if length > 0 then add / 3600 else error("no duration") end'
}

# e2e_full_kept <metrics|logs|audit|traces> <tenant>: how many hours the signal's store says it keeps the tenant's.
e2e_full_kept() {
  local answer
  case $1 in
    metrics)
      answer=$(e2e_forwarded lgtm svc/mimir-compactor 8080 /api/v1/user_limits -H "X-Scope-OrgID: $2") || return 1
      answer=$(jq -er '"\(.compactor_blocks_retention_period_seconds)s"' <<<"$answer")
      ;;
    logs | audit)
      answer=$(e2e_full_ask loki "$2" /loki/api/v1/drilldown-limits) || return 1
      answer=$(jq -er --arg signal "$1" '.limits | if $signal == "logs" then .retention_period
        else .retention_stream | map(select(.selector == "{log_type=\"audit\"}")) | max_by(.priority).period end' <<<"$answer")
      ;;
    traces)
      # Tempo lists the tenants with a period of their own apart from the default.
      answer=$(e2e_full_ask tempo "$2" /status/runtime_config) || return 1
      answer=$(TENANT=$2 yq '.overrides[strenv(TENANT)].compaction.block_retention // ""' <<<"$answer") || return 1
      if [[ -z $answer ]]; then
        answer=$(e2e_full_ask tempo "$2" /status/config) || return 1
        answer=$(yq -e '.backend_worker.compaction.block_retention' <<<"$answer") || return 1
      fi
      ;;
  esac
  e2e_full_hours <<<"$answer"
}

# A tenant that states nothing and has sent nothing.
F_UNSTATED=e2e-unstated

# e2e_full_periods: a line for each tenant, with the hours each store keeps its signals. Hosts have no traces.
e2e_full_periods() {
  local tenant signal hours line
  for tenant in "$F_UNSTATED" hosts "$F_TENANT"; do
    line=$tenant:
    for signal in metrics logs audit traces; do
      [[ $tenant/$signal != hosts/traces ]] || continue
      hours=$(e2e_full_kept "$signal" "$tenant") || return 1
      line+=" $signal $hours"
    done
    echo "$line"
  done
}

e2e_full_periods_are() {
  [[ $(e2e_full_periods) == "$1" ]]
}

# e2e_full_deployed <release> <last|first>: when Flux began to deploy the release, in seconds; nothing while it is not Ready.
e2e_full_deployed() {
  kubectl --request-timeout=30s -n lgtm get helmrelease "$1" -o json \
    | jq -er --arg which "$2Deployed" 'any(.status.conditions[]; .type == "Ready" and .status == "True") as $ready | select($ready) | .status.history[0][$which] | fromdate'
}

# e2e_full_tempo_limits <tenant>: whether Tempo holds a tenant with a period of its own to its defaults. Left out is what Tempo reads from the
# defaults for such a tenant too.
e2e_full_tempo_limits() {
  local answer
  answer=$(e2e_full_ask tempo "$1" /status/runtime_config) || return 1
  yq -o=json 'select(.defaults)' <<<"$answer" | jq -e --arg tenant "$1" '
    (.defaults | del(.ingestion["rate_strategy", "retry_info_enabled"], .read.max_condition_groups_per_tag_query,
      .metrics_generator["native_histogram_bucket_factor", "native_histogram_max_bucket_number", "native_histogram_min_reset_duration"])) as $want
    | (.overrides[$tenant] | del(.compaction)) as $got
    | if $got == $want then true else {got: $got, want: $want} | error(tojson) end'
}

# e2e_full_upgraded <seconds>: every store was upgraded after that time, and its pods are ready.
e2e_full_upgraded() {
  local store
  for store in mimir loki tempo; do
    (($(e2e_full_deployed "$store" last || echo 0) >= $1)) || return 1
  done
  e2e_full_workloads_ready
}

# e2e_full_map_changed <store>: when the store's ConfigMap of periods last changed, in seconds.
e2e_full_map_changed() {
  kubectl --request-timeout=30s -n lgtm get configmap "$1-retention" --show-managed-fields -o json | jq -er '[.metadata.managedFields[].time | fromdate] | max'
}

# e2e_full_unwatched: takes Flux's watch label off the ConfigMaps of the periods, by a patch of the project's.
e2e_full_unwatched() {
  local p=$E2E_PROJECT template
  template=$(yq '.spec.resourcesTemplate' "$E2E_ROOT/kubernetes/apps/lgtm/retention/resourceset.yaml" | rg -v '^ *reconcile\.fluxcd\.io/watch:')
  TEMPLATE=$template yq -n '{"apiVersion": "fluxcd.controlplane.io/v1", "kind": "ResourceSet", "metadata": {"name": "retention", "namespace": "lgtm"}, "spec": {"resourcesTemplate": strenv(TEMPLATE)}}' >"$p/$F_LGTM/unwatched.yaml"
  yq -i '.patches += [{"path": "unwatched.yaml"}]' "$p/$F_LGTM/kustomization.yaml"
  e2e_full_late_pushed "Take the watch label off"
  e2e_wait 300 e2e_full_no_label || e2e_fail retention "the watch label can't be taken off"
}

e2e_full_no_label() {
  local maps
  maps=$(kubectl --request-timeout=30s -n lgtm get configmaps mimir-retention loki-retention tempo-retention -o json) || return 1
  jq -e 'all(.items[]; .metadata.labels["reconcile.fluxcd.io/watch"] == null)' <<<"$maps"
}

# Retention: each store keeps today's periods with nothing stated, and those the project states soon after Flux has them.
e2e_judge_full_retention() {
  local p=$E2E_PROJECT store made since trace pods changed followed limit=600
  local before="$F_UNSTATED: metrics 720 logs 720 audit 8760 traces 336
hosts: metrics 8760 logs 8760 audit 8760
$F_TENANT: metrics 720 logs 720 audit 8760 traces 336"
  local after="$F_UNSTATED: metrics 960 logs 840 audit 17520 traces 672
hosts: metrics 8760 logs 2400 audit 8760
$F_TENANT: metrics 1080 logs 48 audit 9600 traces 72"
  for store in mimir loki tempo; do
    made=$(kubectl --request-timeout=30s -n lgtm get configmap "$store-retention" -o json | jq -er '.metadata.creationTimestamp | fromdate') || e2e_fail retention "$store has no ConfigMap of periods"
    since=$(e2e_full_deployed "$store" first) || e2e_fail retention "Flux does not say when it installed $store"
    ((made <= since)) || e2e_fail retention "$store was installed $((made - since)) s before its periods were there"
  done
  e2e_full_periods
  e2e_wait 60 e2e_full_periods_are "$before" || e2e_fail retention "with nothing stated the periods are not today's"
  echo "nothing stated: today's periods, there before each store was installed"

  if e2e_broken full:retention; then
    limit=120
    e2e_full_unwatched
  fi
  yq -i '.observability.retention = {"clusters": {"metrics": "40d", "logs": "5w", "audit": "2y", "traces": "4w"}, "hosts": {"logs": "100d"}}' "$p/autark8s.yaml"
  yq -i '.telemetry.retention = {"metrics": "45d", "logs": "48h", "audit": "400d", "traces": "3d"}' "$p/topology/clusters/small.yaml"
  e2e_adopter autark8s cluster sync small --files-only
  # The cluster of the step tenants left its OpenTofu folder, which other checks refuse.
  e2e_adopter autark8s check --only topology-schema --only cluster-files --only kustomize --only helm-values-refs --only substitution || e2e_fail retention "the project with its periods fails its checks"
  pods=$(kubectl --request-timeout=30s -n lgtm get pods -o json | jq -c '[.items[].metadata.uid]')
  since=$(date +%s)
  e2e_full_late_pushed "State the periods"
  e2e_wait "$limit" e2e_full_upgraded "$since" || {
    kubectl --request-timeout=30s -n lgtm get helmreleases,configmaps || true
    e2e_fail retention "Flux did not upgrade the stores within $limit s of the new periods"
  }
  # At their interval of 30 minutes the three would not all follow their ConfigMap this closely.
  for store in mimir loki tempo; do
    changed=$(e2e_full_map_changed "$store") || e2e_fail retention "$store's ConfigMap does not say when it changed"
    followed=$(($(e2e_full_deployed "$store" last) - changed)) || e2e_fail retention "Flux does not say when it upgraded $store"
    echo "$store: its upgrade began $followed s after its ConfigMap changed"
    ((changed >= since && followed >= 0 && followed <= 120)) || e2e_fail retention "$store did not follow its ConfigMap at once"
  done
  if ! e2e_wait 300 e2e_full_periods_are "$after"; then
    e2e_full_periods || true
    e2e_fail retention "the stores do not keep what the project states"
  fi
  e2e_full_periods
  kubectl --request-timeout=30s -n lgtm get pods -o json | jq -r --argjson old "$pods" '"new pods, by Flux alone:", (.items[] | select(.metadata.uid | IN($old[]) | not) | "  " + .metadata.name)'

  e2e_full_tempo_limits "$F_TENANT" || e2e_fail retention "Tempo does not hold $F_TENANT to its default limits"
  # The cluster has a period of its own for traces, so Tempo no longer reads its defaults for it.
  kubectl --request-timeout=60s -n default delete pod e2e-trace --ignore-not-found
  since=$(date +%s)
  trace=$(openssl rand -hex 16)
  e2e_full_send_trace "$trace" e2e-retention
  e2e_wait 180 e2e_full_has_trace "$trace" || e2e_fail retention "a trace sent after the change does not arrive"
  e2e_wait 300 e2e_full_newer "$since" mimir "$F_TENANT" 'traces_spanmetrics_calls_total{service="e2e-retention"}' || e2e_fail retention "Tempo makes no metrics from the cluster's traces"
  echo "a trace after the change: arrives, with its span metrics"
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
  e2e_full_newer "$stopped" mimir "$F_TENANT" 'up{cluster="small"}' || e2e_fail host-stops "the cluster's metrics stopped too, so the ingest can't show that the host's did"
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
  e2e_schedule_names
  for step in certificates ingest cluster-sends alerts snapshots sign-in tenants host-sends retention host-stops; do
    e2e_step "$step" "$E2E_WORK/$step.log" "e2e_judge_full_${step//-/_}"
  done
  e2e_say "full: every step passed"
}
