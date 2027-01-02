# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# What every kind test shares, sourced by the tasks in mise-tasks/kind/: a cluster made for the run with the platform's
# Cilium, its network policies and Flux's controllers, waiting with a limit, the report of a failure, and the cleanup.
# A task calls `start`, installs its component with `apply` and `released`, and does its job with `eventually`.
# A store of the LGTM stack calls `project_root`, `object_store`, `outside_names`, `copy_project`, `build_store` and `install_store` between them.

node_image=kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5
# shellcheck disable=SC2034
receiver_image=docker.io/library/python:3.13.18-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e
sample=fixture-projects/forgejo/kubernetes/observability/apps/lgtm

# start <component> <namespace>...: the cluster, of one node, or with a worker beside it where `worker=true` is set.
# `kubelet_settings` adds lines to every kubelet's settings. The namespaces are the ones a failure reports the logs of.
start() {
  component=$1
  shift
  namespaces=("$@" flux-system)
  name=kt-$component-$$-$RANDOM
  if [[ -n ${KIND_TEST_WORK_DIR:-} ]]; then
    work=$KIND_TEST_WORK_DIR/$name
    (
      umask 077
      mkdir -p -- "$work"
    )
  else
    work=$(mktemp -d)
  fi
  containers=()
  forwards=()
  interrupted=false
  export KUBECONFIG=$work/kubeconfig KIND_EXPERIMENTAL_DOCKER_NETWORK=$name
  trap cleanup EXIT
  trap 'interrupted=true; exit 130' INT TERM HUP
  open_kind_logs

  step "the cluster is made"
  docker network create "$name" >>"$work/quiet.log"
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 2 -subj /CN=kind-test-root \
    -keyout "$work/ca.key" -out "$work/ca.crt" 2>/dev/null
  {
    printf 'kind: Cluster\napiVersion: kind.x-k8s.io/v1alpha4\n'
    printf 'networking: { disableDefaultCNI: true, kubeProxyMode: none, podSubnet: 10.200.0.0/16 }\n'
    # One node holds nearly every pod: its images are pulled side by side.
    printf 'kubeadmConfigPatches:\n  - "kind: KubeletConfiguration\\nserializeImagePulls: false%s"\n' "${kubelet_settings:-}"
    printf 'nodes:\n  - role: control-plane\n'
    if ${worker:-false}; then printf '  - role: worker\n'; fi
  } >"$work/kind.yaml"
  if ! kind create cluster --retain --name "$name" --image "$node_image" --config "$work/kind.yaml" >"$work/create.log" 2>&1; then
    cat "$work/create.log" >&2
    return 1
  fi

  step "pods reserve next to nothing"
  kubectl apply -f tests/kind/requests-policy.yaml >>"$work/quiet.log"
  # The API server takes a moment to enforce a new policy.
  eventually 60 "a new pod's reservation is lowered" reservation_is_lowered

  step "Cilium is installed"
  # The four settings kind forces: the API server's address and port, the network card, and the way to kind's DNS.
  helm install cilium cilium --repo https://helm.cilium.io/ --namespace kube-system \
    --version "$(yq --expression .spec.chart.spec.version kubernetes/controllers/cilium/helmrelease.yaml)" \
    --values kubernetes/controllers/cilium/values.yaml \
    --set "k8sServiceHost=$name-control-plane" --set k8sServicePort=6443 \
    --set devices=eth0 --set bpf.hostLegacyRouting=true >>"$work/quiet.log"

  step "Flux's controllers are installed"
  # A release looks at its dependencies again after 30 seconds unless told otherwise. flux reads files where it runs.
  (cd "$work" && flux install --components=source-controller,helm-controller --network-policy=false --export) \
    | sed 's/^\( *\)- --watch-all-namespaces.*/&\n\1- --requeue-dependency=5s/' \
    | kubectl apply --server-side -f - >>"$work/quiet.log"

  local crd
  for crd in ciliumnetworkpolicies ciliumclusterwidenetworkpolicies; do
    eventually 300 "Cilium's CRD $crd exists" kubectl get crd "$crd.cilium.io"
  done
  kubectl apply -f tests/kind/flux-policy.yaml >>"$work/quiet.log"
  apply 120 kubernetes/configs/security kubernetes/controllers/cilium/policies
  # The volumes' provisioner calls the API server.
  kubectl label namespace local-path-storage autark8s.org/api-server-access=true >>"$work/quiet.log"
}

reservation_is_lowered() {
  [[ $(kubectl -n kube-system run reservation --image=none --dry-run=server \
    --overrides='{"spec":{"containers":[{"name":"reservation","image":"none","resources":{"requests":{"memory":"1Gi"}}}]}}' \
    -o jsonpath='{.spec.containers[0].resources.requests.memory}') == 1Mi ]]
}

step() {
  current=$1
  printf '\n== %4ss %s: %s\n' "$SECONDS" "$component" "$current"
}

# eventually <seconds> <step> <command...>: until the command succeeds, or the step fails with its last output.
eventually() {
  local deadline=$((SECONDS + $1))
  step "$2"
  shift 2
  local attempt=1
  until "$@" >"$work/last" 2>&1; do
    save_attempt "$attempt"
    if ((SECONDS >= deadline)); then
      echo "not in time: $current" >&2
      exit 1
    fi
    attempt=$((attempt + 1))
    sleep 2
  done
  save_attempt "$attempt"
  rm -f -- "$work/last"
}

# build <folder>...: the manifests of each kustomization, one stream.
build() {
  local folder
  for folder in "$@"; do
    kustomize build "$folder" || return 1
    echo ---
  done
}

# apply_file <file>: applies the manifests of a file, as Flux does.
apply_file() {
  kubectl apply --server-side --force-conflicts -f "$1"
}

apply_folders() {
  build "$@" >"$work/build.yaml" && apply_file "$work/build.yaml"
}

# apply <seconds> <folder>...: again until it works: an object can come before its CRD or its webhook.
apply() {
  local seconds=$1
  shift
  eventually "$seconds" "$* is applied" apply_folders "$@"
}

# released <namespace> <release>: waits for Flux to have the release installed and healthy.
released() {
  eventually 420 "the release $2 is healthy" kubectl -n "$1" wait helmrelease "$2" --for=condition=Ready --timeout=2s
}

# container <suffix> <docker run arguments...>: a service outside the cluster, on its network, removed with it.
container() {
  local container=$name-$1
  shift
  containers+=("$container")
  if [[ -n ${KIND_TEST_WORK_DIR:-} ]]; then
    printf '%s\n' "$container" >>"$work/containers" || echo "Could not record $container for cleanup" >&2
  fi
  docker run --detach --name "$container" --network "$name" "$@" >>"$work/quiet.log"
}

address_of() { docker inspect "$name-$1" | jq -r --arg network "$name" '.[0].NetworkSettings.Networks[$network].IPAddress'; }

# forward <namespace> <workload> <port>: a port-forward, whose local address it puts in `forwarded`.
forward() {
  local log=$work/forward-${#forwards[@]}.log
  kubectl -n "$1" port-forward "$2" ":$3" >"$log" 2>&1 &
  forwards+=($!)
  eventually 60 "the port-forward to $2 listens" grep -q '^Forwarding from 127.0.0.1:' "$log"
  # shellcheck disable=SC2034
  forwarded=http://127.0.0.1:$(sed -n 's/^Forwarding from 127.0.0.1:\([0-9]*\) .*/\1/p' "$log" | head -n 1)
}

# project_root: trust-manager, with the run's own root as the sample project's.
project_root() {
  apply 180 kubernetes/controllers/gateway-api-crds kubernetes/controllers/prometheus-operator-crds kubernetes/controllers/cert-manager
  released prometheus-operator-crds prometheus-operator-crds
  released cert-manager cert-manager
  step "trust-manager gets the project's root"
  kubectl create namespace trust-manager >/dev/null
  kubectl -n trust-manager create configmap project-roots --from-file=roots.pem="$work/ca.crt" >>"$work/quiet.log"
  apply 300 kubernetes/controllers/trust-roots
  released trust-manager trust-manager
}

# object_store <key of the bucket's name>: the sample project's object store, with a certificate the project's root signed
# and one bucket. It sets `s3_host` and `s3_address`.
object_store() {
  local image
  image=$(sed -n 's/^const S3Image = "\(.*\)"$/\1/p' dev-platform/internal/engine/s3.go)
  [[ -n $image ]] || {
    echo "dev-platform/internal/engine/s3.go names no S3Image" >&2
    exit 1
  }
  step "the object store runs"
  s3_host=$(yq --expression .data.S3_ENDPOINT "$sample/object-storage.yaml")
  s3_region=$(yq --expression .data.S3_REGION "$sample/object-storage.yaml")
  bucket=$(yq --expression ".data.$1" "$sample/object-storage.yaml")
  mkdir "$work/s3"
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj /CN=s3 \
    -keyout "$work/s3/rustfs_key.pem" -out "$work/s3.csr" 2>/dev/null
  openssl x509 -req -in "$work/s3.csr" -CA "$work/ca.crt" -CAkey "$work/ca.key" -days 2 \
    -extfile <(echo "subjectAltName=DNS:$s3_host,DNS:*.$s3_host") -out "$work/s3/rustfs_cert.pem" 2>/dev/null
  printf kind-test >"$work/s3/access-key"
  openssl rand -hex 20 | tr -d '\n' >"$work/s3/secret-key"
  chmod -R a+rX "$work/s3"
  container s3 --user 0 --volume "$work/s3:/etc/s3:ro,z" --tmpfs /data \
    --env RUSTFS_CONSOLE_ENABLE=false --env RUSTFS_CHECK_UPDATE=false --env RUSTFS_OBS_LOG_DIRECTORY= \
    --env "RUSTFS_REGION=$s3_region" --entrypoint /usr/bin/rustfs "$image" \
    server --address=0.0.0.0:443 "--server-domains=$s3_host" --tls-path=/etc/s3 \
    --access-key-file=/etc/s3/access-key --secret-key-file=/etc/s3/secret-key /data
  s3_address=$(address_of s3)
  eventually 60 "the object store has the bucket $bucket" in_bucket "" -X PUT
}

# in_bucket <query> <curl arguments...>: a request to the run's bucket.
in_bucket() {
  local query=$1
  shift
  curl --fail --silent --show-error --max-time 20 --cacert "$work/ca.crt" --resolve "$bucket.$s3_host:443:$s3_address" \
    --aws-sigv4 "aws:amz:$s3_region:s3" --user "kind-test:$(<"$work/s3/secret-key")" "$@" "https://$bucket.$s3_host/$query"
}

# outside_names <name>=<address>...: the cluster's DNS answers for each name, and the names under it, with its address.
outside_names() {
  local entry zones=
  step "the cluster's DNS answers for the outside services"
  for entry in "$@"; do
    zones+="
${entry%%=*}:53 {
  template IN A {
    answer \"{{ .Name }} 5 IN A ${entry#*=}\"
  }
  template IN AAAA {
    rcode NOERROR
  }
}"
  done
  kubectl -n kube-system get configmap coredns -o json \
    | jq --arg zones "$zones" '.data.Corefile += $zones + "\n"' | kubectl apply -f - >>"$work/quiet.log" 2>&1
  kubectl -n kube-system rollout restart deployment/coredns >>"$work/quiet.log"
  eventually 120 "CoreDNS is back" kubectl -n kube-system rollout status deployment/coredns --timeout=2s
}

# stand_in <component> <service port>: takes what a store sends to that component of Mimir, under the name, labels and port
# name that the network policies select by.
stand_in() {
  cat <<YAML
---
apiVersion: v1
kind: Pod
metadata:
  name: mimir-$1
  namespace: lgtm
  labels: { app.kubernetes.io/name: mimir, app.kubernetes.io/instance: mimir, app.kubernetes.io/component: $1 }
spec:
  automountServiceAccountToken: false
  containers:
    - name: receiver
      image: $receiver_image
      command: [python, -u, /receiver/receiver.py, "8080"]
      ports: [{ name: http-metrics, containerPort: 8080 }]
      volumeMounts: [{ name: receiver, mountPath: /receiver }]
  volumes: [{ name: receiver, configMap: { name: receiver } }]
---
apiVersion: v1
kind: Service
metadata: { name: mimir-$1, namespace: lgtm }
spec:
  selector: { app.kubernetes.io/name: mimir, app.kubernetes.io/instance: mimir, app.kubernetes.io/component: $1 }
  ports: [{ port: $2, targetPort: http-metrics }]
YAML
}

# mimir_stand_ins <component>:<service port>...: a stand-in for each of those components of Mimir.
mimir_stand_ins() {
  local each
  step "a stand-in for Mimir runs"
  kubectl -n lgtm create configmap receiver --from-file=tests/kind/receiver.py >/dev/null
  for each in "$@"; do stand_in "${each%:*}" "${each#*:}"; done >"$work/stand-in.yaml"
  apply_file "$work/stand-in.yaml" >>"$work/quiet.log"
}

# copy_project: the sample project's kubernetes/ folder, with the platform's in place, as `autark8s cluster sync` leaves it.
copy_project() {
  project=$work/project/kubernetes
  step "the sample project is copied"
  mkdir -p "$project/observability/apps" "$project/autark8s/apps" "$project/autark8s/controllers"
  cp -R fixture-projects/forgejo/kubernetes/settings "$project/settings"
  cp fixture-projects/forgejo/kubernetes/observability/cluster-vars.yaml "$project/cluster-vars.yaml"
  cp -R "$sample" "$project/observability/apps/lgtm"
  cp -R kubernetes/apps/lgtm "$project/autark8s/apps/lgtm"
  cp -R kubernetes/controllers/trust-roots "$project/autark8s/controllers/trust-roots"
}

# build_store <store>: the copied project's manifests of one store of the LGTM stack, and its namespace with what the store reads.
build_store() {
  local disabled vars=()
  step "the sample project's manifests are built"
  printf 'apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources:\n  - observability/apps/lgtm\ncomponents:\n  - autark8s/controllers/trust-roots/callers\n' \
    >"$project/kustomization.yaml"
  build "$project" >"$work/all.yaml"
  # One store's part of the stack: the other stores, Grafana, and what needs a gateway or an issuer are left out.
  store=$1 yq --expression 'select((.metadata.namespace == "lgtm" or (.kind == "Namespace" and .metadata.name == "lgtm"))
    and .kind != "Secret" and .kind != "Certificate" and .kind != "ResourceSet" and .kind != "ResourceSetInputProvider"
    and (.apiVersion | test("^gateway\.") | not)
    and ((.kind != "HelmRelease" and .kind != "OCIRepository") or .metadata.name == strenv(store)))' "$work/all.yaml" >"$work/store.yaml"
  # Flux substitutes the cluster's settings into all that doesn't turn it off.
  build "$project/settings" >"$work/settings.yaml"
  cat "$project/cluster-vars.yaml" >>"$work/settings.yaml"
  # yq looks for a file named - where it reads its input from a pipe, so it gets a file.
  mapfile -t vars < <(yq -N -r --expression 'select(.kind == "ConfigMap") | .data | to_entries | .[] | .key + "=" + .value' "$work/settings.yaml")
  disabled='.metadata.annotations["kustomize.toolkit.fluxcd.io/substitute"] == "disabled"'
  # flux and flux-operator read files where they run.
  yq --expression "select($disabled | not)" "$work/store.yaml" | (cd "$work" && env "${vars[@]}" flux envsubst --strict) >"$work/substituted.yaml"
  yq --expression "select($disabled)" "$work/store.yaml" >"$work/as-written.yaml"
  # The periods each store keeps, which the Flux Operator renders in a cluster.
  yq --expression 'select(.kind == "ResourceSet" and .metadata.name == "retention")' "$work/all.yaml" >"$work/rset.yaml"
  yq --expression 'select(.kind == "ResourceSetInputProvider" and .metadata.name == "retention")' "$work/all.yaml" >"$work/inputs.yaml"
  (cd "$work" && flux-operator build rset -f rset.yaml --inputs-from-provider inputs.yaml) >"$work/retention.yaml"
  kubectl create namespace lgtm >/dev/null
  kubectl -n lgtm apply -f "$work/retention.yaml" >>"$work/quiet.log"
  kubectl -n lgtm create secret generic observability-s3 \
    --from-literal=AWS_ACCESS_KEY_ID=kind-test --from-file=AWS_SECRET_ACCESS_KEY="$work/s3/secret-key" >>"$work/quiet.log"
}

# install_store <store>: what build_store built, until every pod is ready.
install_store() {
  eventually 60 "the manifests of $1 are applied" apply_file "$work/substituted.yaml"
  eventually 60 "the release of $1 is applied" apply_file "$work/as-written.yaml"
  released lgtm "$1"
  eventually 300 "every pod of $1 is ready" kubectl -n lgtm wait pod --all --for=condition=Ready --timeout=30s
}

# had_values <store> <yq expression>: the store's release as an older version of the platform left it, with the values the
# expression sets. Suspended, so Flux installs none of it.
had_values() {
  step "the release of $1 has the values of an older version"
  yq --expression "select(.kind == \"HelmRelease\") | .spec.suspend = true | $2" "$work/as-written.yaml" >"$work/older.yaml"
  apply_file "$work/older.yaml"
}

# as <tenant> <curl arguments...>: a request in the tenant's name.
as() {
  local tenant=$1
  shift
  curl --fail-with-body --silent --show-error --max-time 20 -H "X-Scope-OrgID: $tenant" "$@"
}

# What a reader needs to see why: the step, the pods, and the last lines of their logs, errors apart.
report() {
  local namespace pod log container
  export KUBECTL_REQUEST_TIMEOUT=10s
  echo
  echo "== kind test of $component failed at: $current"
  if [[ -s $work/last ]]; then
    echo "== its last output"
    tail -n 30 "$work/last"
    echo
  fi
  [[ -s $KUBECONFIG ]] || return 0
  echo "== pods"
  kubectl --request-timeout=10s get pods -A -o wide
  kubectl --request-timeout=10s get helmreleases -A
  echo "== warning events"
  kubectl --request-timeout=10s get events -A --field-selector type=Warning --sort-by=.lastTimestamp | tail -n 25
  # The pods of the component's namespaces, and any other that isn't ready.
  local listed=" ${namespaces[*]} "
  while read -r namespace pod ready; do
    [[ $listed == *" $namespace "* || $ready != True ]] || continue
    log=$(kubectl --request-timeout=10s -n "$namespace" logs "$pod" --all-containers --prefix 2>&1)
    echo "== logs of $namespace/$pod: its errors and warnings, each once"
    # The whole log, a line that differs only in its numbers once: the reason may be written once, at the start.
    grep -E 'level=(error|warn)|"level":"(error|warn)|\] E[0-9]{4} ' <<<"$log" \
      | awk '{ line = $0; gsub(/[0-9]+/, "", line) } !seen[line]++' | tail -n 40 | cut -c 1-600
    echo "== logs of $namespace/$pod: its last lines"
    tail -n 8 <<<"$log" | cut -c 1-600
  done < <(kubectl --request-timeout=10s get pods -A -o json | jq -r '.items[] | [.metadata.namespace, .metadata.name,
    (first(.status.conditions[]? | select(.type == "Ready") | .status) // "False")] | join(" ")')
  for container in ${containers[@]+"${containers[@]}"}; do
    echo "== logs of $container"
    docker logs "$container" 2>&1 | tail -n 20 | cut -c 1-600
  done
}

open_kind_logs() {
  kind_logs=
  if [[ -n ${KIND_TEST_LOG_DIR:-} ]]; then
    kind_logs=$KIND_TEST_LOG_DIR/$component/$name
    if ! (
      umask 077
      mkdir -p -- "$kind_logs"
    ); then kind_logs=; fi
  else
    local dir=${XDG_CACHE_HOME:-$HOME/.cache}/autark8s/kind/$component
    kind_logs=$(
      umask 077
      mkdir -p -- "$dir" && mktemp -d "$dir/.running-$name.XXXXXX"
    ) || kind_logs=
  fi
  if [[ -z $kind_logs ]]; then
    echo "Could not open the kind logs for $component" >&2
    return 0
  fi
  exec {kind_stdout}>&1 {kind_stderr}>&2
  exec > >(
    trap '' INT TERM HUP
    exec tee -a -- "$kind_logs/steps.log"
  ) 2>&1
  kind_tee_pid=$!
}

save_attempt() {
  [[ -n $kind_logs ]] || return 0
  {
    printf '\n== %s (attempt %s)\n' "$current" "$1"
    cat "$work/last"
  } >>"$kind_logs/retries.log" || echo "Could not save an attempt for $component" >&2
}

collect_kind_logs() {
  [[ -n $kind_logs ]] || return 0
  local started=$SECONDS
  if ! timeout -k 2s 60s tests/kind/save-logs "$name" "$work" "$kind_logs" "${containers[@]}"; then
    echo "Could not save all kind logs for $name" >&2
  fi
  echo "Kind log collection for $name took $((SECONDS - started))s"
}

remove_kind_resources() {
  local container left=0
  kind delete cluster --name "$name" >"$work/removal" 2>&1 || left=1
  for container in "${containers[@]}"; do
    docker rm --force --volumes "$container" >>"$work/removal" 2>&1 || left=1
  done
  if docker network inspect "$name" >/dev/null 2>&1; then
    docker network rm "$name" >>"$work/removal" 2>&1 || left=1
  fi
  if ((left)); then
    echo "not all of $name is removed:" >&2
    cat "$work/removal" >&2
  fi
  return "$left"
}

prune_kind_failures() (
  shopt -s nullglob
  local failures=("$1"/failure-*)
  local older=$(("${#failures[@]}" - 3))
  if ((older > 0)); then rm -rf -- "${failures[@]:0:older}"; fi
)

finish_kind_logs() {
  [[ -n $kind_logs ]] || return 0
  exec 1>&"$kind_stdout" 2>&"$kind_stderr" {kind_stdout}>&- {kind_stderr}>&-
  wait "$kind_tee_pid" || echo "Could not write all kind test output for $component" >&2
  [[ -z ${KIND_TEST_LOG_DIR:-} ]] || return 0
  local dir=${kind_logs%/*} final
  if (($1)); then
    final=$dir/failure-$(date -u +%Y%m%dT%H%M%SZ)-$name
  else
    rm -rf -- "$kind_logs" || echo "Could not remove kind logs at $kind_logs" >&2
    return 0
  fi
  if mv -- "$kind_logs" "$final"; then
    kind_logs=$final
    prune_kind_failures "$dir"
  else
    echo "Could not move kind logs to $final" >&2
  fi
  echo "Kind logs: $kind_logs"
}

# Removes what the run made and nothing else, also after a failure or an interrupt.
cleanup() {
  local status=$? pid
  trap '' INT TERM HUP
  set +e
  if ((status)) && ! $interrupted; then report >&2; fi
  collect_kind_logs
  for pid in "${forwards[@]}"; do kill "$pid" 2>/dev/null; done
  step "what the run made is removed"
  if remove_kind_resources; then
    rm -rf -- "$work"
  else
    status=1
    if [[ -z ${KIND_TEST_WORK_DIR:-} ]]; then rm -rf -- "$work"; fi
  fi
  echo "$component: $([[ $status == 0 ]] && echo passed || echo failed) after ${SECONDS}s"
  finish_kind_logs "$status"
  exit "$status"
}
