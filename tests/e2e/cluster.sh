#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by tests/e2e/run after both hosts pass. All changes to the cluster are in the run's copy.
# The digest from the push stands in for release signature verification. Only a published release proves the release identity.

e2e_cluster_project() {
  local issuer
  issuer=$(e2e_service oidc | jq -er .issuer)
  autark8s-dev user add e2e --role reader --namespace "$E2E_NS" >/dev/null
  go build -C "$E2E_ROOT/dev-platform" -o "$E2E_WORK/bin/oidchelper" ./tests/oidc-live/oidchelper
  ISSUER=$issuer yq -i '.issuer_url = strenv(ISSUER) | .client_id = "oidc-live"' "$E2E_PROJECT/talos/oidc.yaml"
  ISSUER=$issuer yq -i '.data.OIDC_ISSUER_URL = strenv(ISSUER) | .data.OIDC_HOST = (strenv(ISSUER) | split("/") | .[2] | split(":") | .[0]) | .data.OIDC_HOST_PORT = (strenv(ISSUER) | split("/") | .[2] | split(":") | .[1] // "443")' "$E2E_PROJECT/kubernetes/settings/operator-oidc-vars.yaml"
  yq -er .flux_deploy_key_pub_unencrypted "$E2E_PROJECT/talos/small/bootstrap.sops.yaml" >"$E2E_WORK/flux.pub"
  autark8s-dev git-key add flux-small --namespace "$E2E_NS" --key "$E2E_WORK/flux.pub" --access read >/dev/null
}

e2e_cluster_artifact() {
  local registry digest sha
  export DOCKER_CONFIG=$E2E_WORK/registry
  mkdir -m 700 "$DOCKER_CONFIG"
  autark8s-dev service start registry --namespace "$E2E_NS" >/dev/null
  registry=$(e2e_service registry | jq -er '.endpoint | sub("^https://"; "")')
  e2e_service registry | jq --arg registry "$registry" '{auths:{($registry):{auth:(.credential|(.user+":"+.password)|@base64)}}}' >"$DOCKER_CONFIG/config.json"
  sha=$(git -C "$E2E_ROOT" rev-parse HEAD)
  digest=$(flux --timeout=5m push artifact "oci://$registry/kubernetes:e2e" --path "$E2E_ROOT/kubernetes" \
    --source https://github.com/a-h-i/autark8s --revision "e2e@sha1:$sha" --output json | jq -er '.digest | select(test("^sha256:[0-9a-f]{64}$"))')
  URL="oci://$registry/kubernetes" DIGEST=$digest yq -i '
    (select(.kind == "OCIRepository") | .spec) |=
      (.url = strenv(URL) | .ref = {"digest":strenv(DIGEST)} | .certSecretRef.name = "registry-root" | del(.verify))
  ' "$E2E_PROJECT/kubernetes/small/small.autark8s.yaml"
  echo "$digest"
}

e2e_push() {
  git -C "$E2E_PROJECT" add -A
  git -C "$E2E_PROJECT" -c user.name=e2e -c user.email=e2e@example.invalid commit -qm "$1"
  e2e_git -C "$E2E_PROJECT" push -q "$(yq -er .repo.url "$E2E_PROJECT/autark8s.yaml")" HEAD:refs/heads/main
}

e2e_nodes_ready() {
  kubectl --request-timeout=30s get nodes -o json | jq -e --argjson names "${E2E_NODES:-[\"small-cp-1\",\"small-worker-1\"]}" '
    ([.items[].metadata.name] | sort) == ($names | sort) and
    all(.items[]; any(.status.conditions[]; .type == "Ready" and .status == "True"))'
}

e2e_judge_nodes() {
  if e2e_broken cluster:nodes; then
    e2e_select_host small-host-2
    e2e_host_ssh virsh suspend small-worker-1
    kubectl --request-timeout=210s wait --for=condition=Ready=Unknown node/small-worker-1 --timeout=120s
  fi
  kubectl --request-timeout=30s get nodes
  e2e_nodes_ready || e2e_fail nodes "every node must be Ready"
}

e2e_layers_ready() {
  kubectl --request-timeout=30s -n flux-system get kustomizations -o json | jq -e '
    (["flux-system","autark8s","infra-controllers","infra-configs","apps"] - [.items[].metadata.name] == []) and
    all(.items[]; .spec.suspend != true and .status.observedGeneration == .metadata.generation and
      any(.status.conditions[]; .type == "Ready" and .status == "True"))'
}

# jq -s: the objects of the one list that was read, and whether a pod is neither a finished Job's nor running with all of it ready.
E2E_NOT_READY='def objects_read: if length == 1 then .[0].items[] else error("not one list") end;
  def pod_not_ready: .status.phase != "Succeeded" and
  ((.status.phase == "Running" and any(.status.conditions[]?; .type == "Ready" and .status == "True") and all(.status.containerStatuses[]?; .ready)) | not);'

# The pods that are not ready and are not a finished Job's, one per line; "kubectl-failed" when the API gives no answer.
e2e_pods_not_ready() {
  local pods
  pods=$(kubectl --request-timeout=30s get pods -A -o json) || {
    echo kubectl-failed
    return
  }
  jq -rs "$E2E_NOT_READY"' objects_read | select(pod_not_ready) | .metadata.namespace + "/" + .metadata.name' <<<"$pods" || echo jq-failed
}

# Every Deployment, StatefulSet and DaemonSet that is not at its wanted count, and every pod that is not ready and did not end Failed: a Failed pod is left, as the page says.
e2e_workloads_not_ready() {
  local objects
  objects=$(kubectl --request-timeout=30s get deployments,statefulsets,daemonsets,pods -A -o json) || {
    echo kubectl-failed
    return
  }
  jq -rs "$E2E_NOT_READY"' objects_read | select(
      if .kind == "Pod" then .status.phase != "Failed" and pod_not_ready
      elif .kind == "DaemonSet" then (.status.desiredNumberScheduled // 0) != (.status.numberReady // 0)
      else (.spec.replicas // 1) != (.status.readyReplicas // 0) end)
    | .kind + " " + .metadata.namespace + "/" + .metadata.name' <<<"$objects" || echo jq-failed
}

# One line per container: "<pod's UID>/<namespace>/<pod>/<container> <restarts>".
e2e_pods_restarts() {
  kubectl --request-timeout=30s get pods -A -o json \
    | jq -r '.items[] | "\(.metadata.uid)/\(.metadata.namespace)/\(.metadata.name)" as $pod | .status.containerStatuses[]? | "\($pod)/\(.name) \(.restartCount)"' | sort
}

# e2e_pods_restarted <before> <after> [gone]: the containers with more restarts than before, as "<namespace>/<pod>/<container>". One that was not there
# had none. With "gone", also those that left with restarts of their own.
e2e_pods_restarted() {
  join -a1 -a2 -e0 -o 0,1.2,2.2 <(sort <<<"$1") <(sort <<<"$2") | awk -v gone="${3:-}" '$3 > $2 || (gone && $3 < $2) { sub(/^[^\/]*\//, "", $1); print $1 }'
}

# e2e_judge_pods_stay <seconds> <lister> [gone]: the lister of what is not ready is empty within the time, and stays so for a minute in which
# e2e_pods_restarted finds nothing.
e2e_judge_pods_stay() {
  local seconds=$1 lister=$2 before after unready restarted
  e2e_wait "$seconds" eval '[[ -z $("$lister") ]]' || e2e_fail pods "not ready after $seconds seconds: $("$lister" | tr '\n' ' ')"
  before=$(e2e_pods_restarts) || e2e_fail pods "the pods' restarts could not be read"
  for _ in 1 2 3 4 5 6; do
    sleep 10
    unready=$("$lister")
    [[ -z $unready ]] || e2e_fail pods "stopped being ready within a minute: $(tr '\n' ' ' <<<"$unready")"
  done
  after=$(e2e_pods_restarts) || e2e_fail pods "the pods' restarts could not be read"
  [[ -n $before && -n $after ]] || e2e_fail pods "the pods' restarts could not be read"
  restarted=$(e2e_pods_restarted "$before" "$after" "${3:-}")
  [[ -z $restarted ]] || e2e_fail pods "a container restarted, or its pod was replaced, within the minute: $(tr '\n' ' ' <<<"$restarted")"
}

# e2e_no_new_etcd <plan without colours> <step>: the plan leaves talos_cluster alone or changes it in place. Made again, it bootstraps a second etcd.
e2e_no_new_etcd() {
  local other
  other=$(sed -nE '/talos_cluster\.this /{ /^ *# [^ ]*talos_cluster\.this (will be updated in-place|has changed)$/!p; }' "$1")
  [[ -z $other ]] || e2e_fail "$2" "the plan replaces talos_cluster or does something else to it that can bootstrap a new etcd: $other"
}

# e2e_step1_names <control plane>: runs the two commands of step 1 of both recovery pages on every host of the run but a dead one (E2E_DEAD_HOST), and prints on fd 3 what they
# name of the control plane, sorted: "<host> VM <state>" and "<host> volume <name>". A command that fails fails it, as it stops the reader.
e2e_step1_names() {
  local host vms volumes found=''
  for host in "${E2E_HOSTS[@]}"; do
    [[ " ${E2E_DEAD_HOST:-} " != *" $host "* ]] || continue
    e2e_select_host "$host"
    vms=$(e2e_runbook "ssh root@$E2E_HOST_ADDRESS virsh list --all") || return 1
    volumes=$(e2e_runbook "ssh root@$E2E_HOST_ADDRESS 'pools=\$(virsh pool-list --all --name) || exit 1; for p in \$pools; do echo \"== \$p\"; virsh vol-list \"\$p\" || exit 1; done'") || return 1
    printf '%s\n' "$vms" "$volumes"
    found+=$(awk -v host="$host" -v cp="$1" '$2 == cp { $1 = $2 = ""; sub(/^ +/, ""); print host " VM " $0 }' <<<"$vms")$'\n'
    found+=$(awk -v host="$host" -v cp="$1" 'index($1, cp "-") == 1 { print host " volume " $1 }' <<<"$volumes")$'\n'
  done
  sed '/^$/d' <<<"$found" | sort >&3
}

# e2e_step1_finds <step> <control plane> [<line>...]: step 1 of both recovery pages names exactly these of the control plane.
e2e_step1_finds() {
  local step=$1 cp=$2 found
  shift 2
  { found=$(e2e_step1_names "$cp" 3>&1 >&4); } 4>&1 || e2e_fail "$step" "a command of the pages' step 1 failed on a host that answers"
  [[ $found == "$(printf '%s\n' "$@" | sort)" ]] || e2e_fail "$step" "the pages' step 1 must name of $cp: ${*:-nothing}; it names: ${found:-nothing}"
  e2e_say "finding: the pages' step 1 names of $cp: $(tr '\n' ',' <<<"${found:-nothing}" | sed 's/,$//; s/,/, /g')"
}

# e2e_left_on_host <vm>: what the selected host still has of the VM: its domain, a volume of any pool, a logical volume. A listing that fails fails it.
e2e_left_on_host() {
  local listing
  listing=$(e2e_host_ssh 'set -e; virsh list --all --name; pools=$(virsh pool-list --all --name); for pool in $pools; do virsh vol-list "$pool"; done; lvs --noheadings -o lv_name') || return 1
  rg "$1" <<<"$listing" || true
}

# e2e_destroy_vm <host> <vm>: the VM and its volumes are gone from its host; the host and its other VMs stay. On the way, step 1 of both
# recovery pages must name what is left: the running VM, the VM shut off, and the disk without its VM.
e2e_destroy_vm() {
  local disk="$1 volume $2-system" iso="$1 volume $2-config.iso"
  e2e_step1_finds down "$2" "$1 VM running" "$disk" "$iso"
  e2e_select_host "$1"
  e2e_host_ssh virsh destroy "$2" >/dev/null
  e2e_step1_finds down "$2" "$1 VM shut off" "$disk" "$iso"
  e2e_select_host "$1"
  e2e_host_ssh "virsh undefine $2 --nvram && virsh vol-delete $2-config.iso --pool images" >/dev/null
  e2e_step1_finds down "$2" "$disk"
  e2e_select_host "$1"
  e2e_host_ssh virsh vol-delete "$2-system" --pool vms >/dev/null
}

e2e_judge_flux() {
  local url revision
  url=$(yq -er .repo.url "$E2E_PROJECT/autark8s.yaml")
  revision=$(git -C "$E2E_PROJECT" rev-parse HEAD)
  if ! e2e_wait 1200 e2e_layers_ready; then
    kubectl --request-timeout=30s get pods -A --field-selector=status.phase=Pending
    kubectl --request-timeout=30s get helmreleases,kustomizations -A
    e2e_fail flux "the Flux layers did not become Ready"
  fi
  if e2e_broken cluster:flux; then
    flux --timeout=5m suspend kustomization apps
  fi
  kubectl --request-timeout=30s -n flux-system get kustomizations
  e2e_layers_ready || e2e_fail flux "a layer is suspended or not Ready"
  kubectl --request-timeout=30s -n flux-system get gitrepository flux-system -o json | jq -e --arg url "$url" --arg revision "$revision" '
    .spec.url == $url and (.status.artifact.revision | endswith($revision)) and
    any(.status.conditions[]; .type == "Ready" and .status == "True")' || e2e_fail flux "the source is not the namespace repository at $revision"
}

e2e_marker_applied() {
  [[ $(kubectl --request-timeout=30s -n default get configmap e2e-commit -o jsonpath='{.data.run}') == "$1" ]]
}

e2e_judge_commit() {
  local apps=$E2E_PROJECT/kubernetes/small/apps marker
  marker=$(git -C "$E2E_PROJECT" rev-parse HEAD)
  kubectl --request-timeout=30s -n default create configmap e2e-commit --from-literal=run="$marker" --dry-run=client -o yaml >"$apps/e2e.yaml"
  if ! e2e_broken cluster:commit; then
    yq -i '.resources += ["e2e.yaml"]' "$apps/kustomization.yaml"
  fi
  e2e_push "Apply the run's marker"
  flux --timeout=5m reconcile source git flux-system
  e2e_wait 180 e2e_marker_applied "$marker" || e2e_fail commit "the pushed marker did not reach the cluster"
}

e2e_judge_oidc() {
  local issuer audiences='[]'
  issuer=$(e2e_service oidc | jq -er .issuer)
  if e2e_broken cluster:oidc; then
    audiences='["another-client"]'
  fi
  oidchelper signin "$issuer" e2e \
    | jq --argjson audiences "$audiences" '{apiVersion:"authentication.k8s.io/v1",kind:"TokenReview",spec:{token:.token,audiences:$audiences}}' \
    | kubectl --request-timeout=30s create --raw /apis/authentication.k8s.io/v1/tokenreviews -f - \
    | jq -e '.status.authenticated == true and .status.user.username == "oidc:e2e" and (.status.user.groups | index("oidc:reader") != null)' \
    || e2e_fail oidc "the API server did not authenticate the namespace user and role"
}

# The same pod must fail with curl exit 60 on public roots and succeed with the project bundle.
e2e_judge_bundle() {
  local endpoint bundle=/roots/bundle.pem
  endpoint=$(e2e_s3 .endpoint)
  if e2e_broken cluster:bundle; then
    bundle=/etc/ssl/certs/ca-certificates.crt
  fi
  kubectl --request-timeout=30s -n default apply -f - <<YAML
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: e2e-bundle
spec:
  podSelector:
    matchLabels: {app: e2e-bundle}
  policyTypes: [Egress]
  egress:
    - to:
        - ipBlock: {cidr: ${E2E_GATEWAY%/*}/32}
      ports: [{protocol: TCP, port: 9000}]
---
apiVersion: v1
kind: Pod
metadata:
  name: e2e-bundle
  labels: {app: e2e-bundle}
spec:
  automountServiceAccountToken: false
  restartPolicy: Never
  securityContext:
    runAsNonRoot: true
    runAsUser: 100
    seccompProfile: {type: RuntimeDefault}
  containers:
    - name: probe
      image: curlimages/curl:8.12.1
      command: [sh, -c, "sleep 600"]
      securityContext:
        allowPrivilegeEscalation: false
        capabilities: {drop: [ALL]}
      volumeMounts:
        - {name: roots, mountPath: /roots, readOnly: true}
  volumes:
    - name: roots
      configMap: {name: autark8s-trust-roots}
YAML
  kubectl --request-timeout=210s -n default wait --for=condition=Ready pod/e2e-bundle --timeout=180s
  local rc=0
  kubectl --request-timeout=30s -n default exec e2e-bundle -- curl -sS -o /dev/null --max-time 20 "$endpoint/" || rc=$?
  [[ $rc == 60 ]] || e2e_fail bundle "expected an untrusted certificate without the bundle, got curl exit $rc"
  kubectl --request-timeout=30s -n default exec e2e-bundle -- curl -sS -o /dev/null --max-time 20 --cacert "$bundle" "$endpoint/" \
    || e2e_fail bundle "the pod could not reach S3 with the bundle"
  kubectl --request-timeout=30s -n default delete pod,networkpolicy e2e-bundle --wait=false
}

# e2e_forwarded <namespace> <object> <port> <path> [curl argument...]: the answer of a pod or Service, over a port-forward of its own.
e2e_forwarded() {
  local log pid port status=0
  log=$(mktemp "$E2E_WORK/forward.XXXXXX")
  kubectl -n "$1" port-forward --address 127.0.0.1 "$2" ":$3" >"$log" 2>&1 &
  pid=$!
  if e2e_wait 20 rg -q '^Forwarding from' "$log"; then
    port=$(rg -o -m 1 '127\.0\.0\.1:(\d+)' -r '$1' "$log")
    curl -fsS --max-time 20 "${@:5}" "http://127.0.0.1:$port$4" || status=1
  else
    status=1
  fi
  kill "$pid" 2>/dev/null || true
  wait "$pid" 2>/dev/null || true
  rm -f "$log"
  return "$status"
}

e2e_cluster_kept() {
  e2e_host_kept
  e2e_say "the cluster: eval \"\$($E2E_WORK/adopter autark8s cluster kubeconfig small)\""
}

e2e_access() {
  e2e_adopter autark8s cluster kubeconfig small >"$E2E_WORK/access"
}

# e2e_traced <step> <trace> <pattern>...: only its owner can read the trace, and the patterns match lines of it in this order.
e2e_traced() {
  local step=$1 trace=$2 pattern from=1 at
  shift 2
  [[ -n $(find "$trace" -perm 600) ]] || e2e_fail "$step" "only its owner may read the trace"
  for pattern in "$@"; do
    at=$(tail -n "+$from" "$trace" | grep -nEm 1 -- "$pattern" | cut -d: -f1) || true
    [[ -n $at ]] || e2e_fail "$step" "the trace has no line, after line $((from - 1)), with: $pattern"
    from=$((from + at))
  done
}

# e2e_dns_answer <server:port> <name> <type> [<value>]: an authoritative answer, or NXDOMAIN when no value is expected.
e2e_dns_answer() {
  local answer
  answer=$(dig "@${1%:*}" -p "${1##*:}" +norecurse +noall +comments +answer "$2." "$3") || e2e_fail deletes "could not query $2 $3"
  echo "$answer"
  [[ $answer == *"flags: qr aa"* ]] || e2e_fail deletes "no authoritative answer for $2 $3"
  if [[ $# == 4 ]]; then
    [[ $(awk -v type="$3" '$4 == type {print $5}' <<<"$answer") == "$4" ]] || e2e_fail deletes "expected $2 $3 $4"
  else
    [[ $answer == *"status: NXDOMAIN,"* ]] || e2e_fail deletes "$2 must be gone"
  fi
}

# A refused apply leaves the old name in service. The next sync makes the machines and takes that name away.
e2e_cluster_deletes() {
  local api=$1 zone=${1#api.small.} old=old.${1#api.} marker=heritage=autark8s,cluster=small
  local machines deletion address key=$E2E_WORK/dns.tsig trace=$E2E_WORK/apply.trace refused=$E2E_WORK/refused.log
  address=$(e2e_service dns | jq -er .address)
  (umask 077 && e2e_service dns | jq -er '"key \"\(.key.name)\" { algorithm \(.key.algorithm); secret \"\(.key.secret)\"; };"' >"$key")
  nsupdate -k "$key" <<DNS
server ${address%:*} ${address##*:}
zone $zone.
update add $api. 300 A 192.0.2.254
update add _autark8s-a-$api. 300 TXT "$marker"
update add $old. 300 A 192.0.2.253
update add _autark8s-a-$old. 300 TXT "$marker"
send
DNS

  if TF_CLI_ARGS_apply=-e2e-refuse e2e_adopter autark8s cluster sync small --apply >"$refused" 2>&1; then
    e2e_fail deletes "OpenTofu accepted an unknown apply flag"
  fi
  cat "$refused"
  rg -qF 'flag provided but not defined: -e2e-refuse' "$refused" || e2e_fail deletes "apply must fail on the unknown flag"
  rg -qF "change $api A to $E2E_HOST_ADDRESS, from 192.0.2.254" "$refused" || e2e_fail deletes "no change of the API address"
  machines=$(awk '$2 == "Machines" {print int($1)}' "$refused")
  [[ $machines =~ ^[1-9][0-9]*$ ]] || e2e_fail deletes "no numbered Machines step"
  deletion="DNS: DELETE $old A 192.0.2.253 from $zone at main"
  rg -qF "$((machines + 1)). $deletion    after $machines" "$refused" || e2e_fail deletes "no delete after the machines"
  rg -qF "$((machines + 1)). held     $deletion, by $machines" "$refused" || e2e_fail deletes "the machines must hold the delete"
  e2e_dns_answer "$address" "$api" A "$E2E_HOST_ADDRESS"
  e2e_dns_answer "$address" "$old" A 192.0.2.253
  e2e_dns_answer "$address" "_autark8s-a-$old" TXT "\"$marker\""

  e2e_adopter autark8s cluster sync small --apply --trace "$trace"
  e2e_traced deletes "$trace" ': tofu .* apply ' ' step vms: done$' ' step dns-deletes/.*: running$' ' step dns-deletes/.*: done$' ' sync ended well$'
  if e2e_broken cluster:deletes; then
    printf 'server %s %s\nzone %s.\nupdate add %s. 300 TXT "%s"\nsend\n' "${address%:*}" "${address##*:}" "$zone" "_autark8s-a-$old" "$marker" | nsupdate -k "$key"
  fi
  e2e_dns_answer "$address" "$old" A
  e2e_dns_answer "$address" "_autark8s-a-$old" TXT
}

e2e_cluster_stage() {
  local api step access
  e2e_select_host small-host
  export E2E_ON_KEEP=e2e_cluster_kept
  e2e_step project "$E2E_WORK/project.log" e2e_cluster_project
  e2e_step artifact "$E2E_WORK/artifact.log" e2e_cluster_artifact
  e2e_step files "$E2E_WORK/files.log" e2e_adopter autark8s cluster sync small --files-only
  api=$(yq -er .api_hostname "$E2E_PROJECT/topology/clusters/small.yaml")
  if [[ $E2E_STAGE == cluster ]]; then
    e2e_step deletes "$E2E_WORK/apply.log" e2e_cluster_deletes "$api"
  else
    e2e_step apply "$E2E_WORK/apply.log" e2e_adopter autark8s cluster sync small --apply
  fi
  e2e_step resolve "$E2E_WORK/resolve.log" e2e_wait 60 e2e_api_resolves "$api"
  e2e_step push "$E2E_WORK/push.log" e2e_push "Bring up the cluster"
  e2e_step bootstrap "$E2E_WORK/bootstrap.log" e2e_adopter autark8s cluster bootstrap small --apply
  e2e_step access "$E2E_WORK/access.log" e2e_access
  access=$(cat "$E2E_WORK/access")
  unset KUBECONFIG
  eval "$access"
  [[ -s ${KUBECONFIG:-} ]] || e2e_fail access "the cluster kubeconfig is missing"
  e2e_step registry-root "$E2E_WORK/registry-root.log" kubectl --request-timeout=30s -n flux-system create secret generic registry-root --from-file=ca.crt="$E2E_PROJECT/$E2E_ROOT_FILE"
  for step in nodes flux commit oidc bundle; do
    e2e_step "$step" "$E2E_WORK/$step.log" "e2e_judge_$step"
  done
  e2e_say "cluster: every step passed"
}

# The state of etcd's service on a control plane: Running, Preparing, ...
e2e_etcd_state() {
  e2e_adopter talosctl -n "$1" service etcd | awk '$1 == "STATE" { print $2 }'
}

# etcd on a control plane has no data and waits, from what `service etcd` and `get etcdmembershipstatus` print: Talos 1.14 says Preparing, 1.15 has no service yet.
e2e_etcd_no_data() {
  [[ $(awk '$1 == "STATE" { print $2 }' <<<"$1") == Preparing ]] && return
  [[ $1 == *'service "etcd" is not registered on any nodes'* && $(awk '$3 == "EtcdMembershipStatus" { print $6 }' <<<"$2") == joining ]]
}

# The node's stage is running, from what `get machinestatus` prints: a new VM installs itself and restarts, and refuses a bootstrap until then.
e2e_machine_running() {
  [[ $(awk '$3 == "MachineStatus" { print $6 }' <<<"$1") == running ]]
}

# e2e_node_address <node>: its address, as the copy's cluster file states it.
e2e_node_address() {
  yq -er ".id as \$id | .node_pools[].nodes.\"$1\" | select(.) | \"10.32.\" + (\$id | tostring) + \".\" + (.ip_last_octet | tostring)" \
    "$E2E_PROJECT/topology/clusters/small.yaml"
}

# e2e_etcd_waits <address>: a control plane's etcd has no data and waits, and the node takes a bootstrap.
e2e_etcd_waits() {
  e2e_machine_running "$(e2e_adopter talosctl -n "$1" get machinestatus 2>&1)" && e2e_etcd_no_data "$(e2e_adopter talosctl -n "$1" service etcd 2>&1)" "$(e2e_adopter talosctl -n "$1" get etcdmembershipstatus 2>&1)"
}

# e2e_etcd_shown <address>: both of those outputs, for a failure's message.
e2e_etcd_shown() {
  e2e_adopter talosctl -n "$1" service etcd 2>&1 || true
  e2e_adopter talosctl -n "$1" get etcdmembershipstatus 2>&1 || true
}

# The control planes lost and rebuild lose, the first by name first: the only one, or with --three all three.
# shellcheck disable=SC2034
e2e_lost_cps() {
  E2E_CPS=(small-cp-1) E2E_CP_HOSTS=(small-host)
  if [[ ${E2E_THREE:-} == true ]]; then
    E2E_CPS=(small-cp-1 small-cp-2 small-cp-3) E2E_CP_HOSTS=(small-host small-host-2 small-host-3)
  fi
}

# The loss: every control plane's VM and volumes are gone from its host, the hosts and their other VMs stay, and step 1 of the recovery pages names nothing.
e2e_lose_cps() {
  local i
  for i in "${!E2E_CPS[@]}"; do
    e2e_broken "$E2E_STAGE:down" || e2e_destroy_vm "${E2E_CP_HOSTS[i]}" "${E2E_CPS[i]}"
  done
  for i in "${!E2E_CPS[@]}"; do
    e2e_step1_finds down "${E2E_CPS[i]}"
  done
  ! kubectl --request-timeout=20s get --raw /readyz >/dev/null 2>&1 || e2e_fail down "the API still answers with every control plane gone"
}

# e2e_lost_cps_plan <log>: sync's dry run, which applies nothing, makes every lost control plane again, by the pages' rule for the plan (survivor.sh).
e2e_lost_cps_plan() {
  local dry=$1 i vm pairs=() stops
  if e2e_broken "$E2E_STAGE:bootstrap"; then
    e2e_adopter autark8s cluster tofu small -- taint module.cluster.module.talos_cluster.talos_cluster.this
  fi
  e2e_runbook "autark8s cluster sync small --verbose" >"$dry"
  cat "$dry"
  e2e_plain "$dry"
  rg -q '^Plan: ' "$dry.plain" || e2e_fail bootstrap "sync printed no plan"
  for i in "${!E2E_CPS[@]}"; do
    pairs+=("${E2E_CPS[i]}=${E2E_CP_HOSTS[i]}")
    vm="module.host[\"${E2E_CP_HOSTS[i]}\"].module.vm[\"${E2E_CPS[i]}\"]"
    rg -qF "$vm.libvirt_volume.config_iso will be created" "$dry.plain" || e2e_fail bootstrap "the plan does not make ${E2E_CPS[i]}'s config ISO again"
  done
  rg -q '^Note: Objects have changed outside of OpenTofu' "$dry.plain" || e2e_fail bootstrap "sync's refresh did not find the VMs and their volumes gone"
  e2e_no_new_etcd "$dry.plain" bootstrap
  stops=$(e2e_survivor_plan_refused "$dry.plain" "${pairs[@]}")
  [[ -z $stops ]] || e2e_fail bootstrap "the page answers no to this plan: $(tr '\n' ';' <<<"$stops")"
  e2e_say "finding: sync's plan makes the VMs and their volumes again, and leaves talos_cluster alone:"
  rg -n '^Plan:|will be (created|updated|destroyed|replaced)|would change' "$dry.plain" || true
}

# e2e_voters <address> <control plane>...: etcd's members, as the node at the address lists them, are these control planes, and each votes.
e2e_voters() {
  local ip=$1
  shift
  [[ $(e2e_adopter timeout 20 talosctl -n "$ip" etcd members | awk 'NR > 1 { print $3, $NF }' | sort) == "$(printf '%s false\n' "$@" | sort)" ]]
}

# e2e_joined <address> <control plane>...: the same after a recovery. One control plane is a member at once; others join it within the page's five minutes.
e2e_joined() {
  local seconds=0
  (($# <= 2)) || seconds=300
  e2e_wait "$seconds" e2e_voters "$@"
}

# e2e_runbook_repeats <seconds> <command>: runs it as e2e_runbook until it passes, as a page's "repeat" does, and prints the last answer.
e2e_runbook_repeats() {
  local end=$((SECONDS + $1)) out
  until out=$(e2e_runbook "$2" 2>&1); do
    if ((SECONDS >= end)); then
      printf '%s\n' "$out"
      return 1
    fi
    sleep 1
  done
  printf '%s\n' "$out"
}

# e2e_take_snapshot <step> [<control plane>]: the small cluster's snapshot, or that of a control plane without a leader. Its path is in $E2E_WORK/snapshot.
e2e_take_snapshot() {
  local said path
  said=$(e2e_runbook "autark8s cluster snapshot take small${2:+ --node $2}" 2>&1) || e2e_fail "$1" "the snapshot could not be taken: $(tail -n 2 <<<"$said")"
  printf '%s\n' "$said"
  path=${said##*$'\n'}
  [[ $path == "$E2E_PROJECT"/small-*.snap.zst.age && -s $path ]] || e2e_fail "$1" "the command printed no snapshot in the project's root: $path"
  [[ -z ${2:-} || $said == *"warning: etcd on $2 has no leader"* ]] || e2e_fail "$1" "the command did not say that $2 has no leader"
  echo "$path" >"$E2E_WORK/snapshot"
}

# e2e_check_snapshot <step>: the pages' check of the snapshot. A refusal stops the stage here.
e2e_check_snapshot() {
  e2e_runbook "snapshot='$(<"$E2E_WORK/snapshot")'
autark8s cluster snapshot verify small \"\$snapshot\"" || e2e_fail "$1" "the snapshot is missing or refused: the page stops before it changes anything"
}

# e2e_wipe_etcd <address>: the pages' wipe of a control plane, which runs only once the snapshot has passed its check again.
e2e_wipe_etcd() {
  e2e_runbook "snapshot='$(<"$E2E_WORK/snapshot")'
autark8s cluster snapshot verify small \"\$snapshot\" &&
  talosctl -n $1 reset --graceful=false --reboot --system-labels-to-wipe=EPHEMERAL"
}

# e2e_restore_snapshot_beside [lost control plane]...: the pages' recovery on the control plane whose etcd waits, with the others gone.
# shellcheck disable=SC2120 # other files pass the lost ones
e2e_restore_snapshot_beside() {
  local lost gone=''
  for lost in "$@"; do
    gone+=" --gone $lost"
  done
  e2e_runbook "snapshot='$(<"$E2E_WORK/snapshot")'
autark8s cluster snapshot restore small \"\$snapshot\"$gone --apply"
}

# e2e_recover_etcd <stage> <cluster> <control plane's address> <control planes>: once every control plane waits, steps 1 to 3 of
# docs/procedures/start-etcd-from-a-snapshot.md as the adopter, with the credentials taken again from the recovered cluster.
# The address is that of the first of the control planes, given as one word with spaces between them; the others join it.
# A worker that left with its host (E2E_DROPPED_WORKER) has its node deleted once the API answers.
e2e_recover_etcd() {
  local stage=$1 cluster=$2 cp_ip=$3 cp ip
  for cp in $4; do
    ip=$(e2e_node_address "$cp") || e2e_fail recover "the cluster file has no address of $cp"
    e2e_wait 300 e2e_etcd_waits "$ip" || e2e_fail recover "etcd must wait without data on $cp ($(e2e_etcd_shown "$ip"))"
  done
  # Another control plane's apid can answer for 15 seconds more that a restarted one refuses the connection.
  sleep 20
  rm -f "$KUBECONFIG"
  if ! e2e_broken "$stage:recover"; then
    # shellcheck disable=SC2119 # no control plane is gone
    e2e_restore_snapshot_beside
  fi
  e2e_wait 300 eval '[[ $(e2e_etcd_state "$cp_ip") == Running ]]' || e2e_fail recover "etcd is not Running within 5 minutes of the recovery ($(e2e_etcd_shown "$cp_ip"))"
  e2e_runbook "talosctl -n $cp_ip service etcd"
  e2e_runbook 'eval "$(autark8s cluster kubeconfig '"$cluster"')"'
  [[ -s $KUBECONFIG ]] || e2e_fail recover "cluster kubeconfig did not make the kubeconfig the run uses"
  e2e_wait 300 kubectl --request-timeout=20s get --raw /readyz || e2e_fail recover "the API does not answer within 5 minutes of the recovery"
  e2e_runbook_repeats 60 "kubectl get --raw /readyz"
  e2e_recover_rest "$@"
}

# Step 3 of the procedure, with the arguments of e2e_recover_etcd.
e2e_recover_rest() {
  local stage=$1 cp_ip=$3 cps
  read -ra cps <<<"$4"
  if [[ -n ${E2E_DROPPED_WORKER:-} ]]; then
    e2e_runbook "kubectl delete node $E2E_DROPPED_WORKER"
  fi
  e2e_joined "$cp_ip" "${cps[@]}" || e2e_fail recover "etcd must have these voting members and no other after the recovery: ${cps[*]}; it has: $(e2e_adopter talosctl -n "$cp_ip" etcd members 2>&1)"
  e2e_runbook_repeats 60 "talosctl -n $cp_ip etcd members
kubectl get nodes"
  e2e_wait 300 e2e_nodes_ready || e2e_fail recover "a node is not Ready within 5 minutes of the recovery"
  if e2e_broken "$stage:pods"; then
    kubectl --request-timeout=30s -n default create -f - <<<'{"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "e2e-on-no-node"}, "spec": {"nodeSelector": {"e2e": "none"}, "containers": [{"name": "a", "image": "curlimages/curl:8.12.1"}]}}'
  fi
}

# The page's check that a new pod starts on a worker, run as written.
e2e_new_pod_starts() {
  e2e_runbook 'probe=$(kubectl -n default create -o name -f - <<YAML
apiVersion: v1
kind: Pod
metadata:
  generateName: restart-check-
spec:
  nodeSelector: {kubernetes.io/hostname: '"$1"'}
  automountServiceAccountToken: false
  restartPolicy: Never
  containers:
    - name: probe
      image: curlimages/curl:8.12.1
      command: [sleep, "300"]
      securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}, seccompProfile: {type: RuntimeDefault}, runAsNonRoot: true, runAsUser: 100}
YAML
) && kubectl -n default wait --for=condition=Ready "$probe" --timeout=120s &&
  kubectl -n default delete "$probe"'
}

# The Failed pods, as the page lists them: with owner and reason, and none deleted.
e2e_list_failed_pods() {
  e2e_runbook "kubectl get pods -A --field-selector=status.phase=Failed -o 'custom-columns=NAMESPACE:.metadata.namespace,NAME:.metadata.name,OWNER:.metadata.ownerReferences[0].kind,REASON:.status.reason,MESSAGE:.status.message'"
}
