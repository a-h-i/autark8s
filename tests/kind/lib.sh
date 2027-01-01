# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# What every kind test shares, sourced by the tasks in mise-tasks/kind/: a cluster made for the run with the platform's
# Cilium, its network policies and Flux's controllers, waiting with a limit, the report of a failure, and the cleanup.
# A task calls `start`, installs its component with `apply` and `released`, and does its job with `eventually`.

node_image=kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5

# start <component> <namespace>...: the cluster, of one node. The namespaces are the ones a failure reports the logs of.
start() {
  component=$1
  shift
  namespaces=("$@" flux-system)
  name=kt-$component-$$-$RANDOM
  work=$(mktemp -d)
  containers=()
  forwards=()
  interrupted=false
  export KUBECONFIG=$work/kubeconfig KIND_EXPERIMENTAL_DOCKER_NETWORK=$name
  trap cleanup EXIT
  trap 'interrupted=true; exit 130' INT TERM HUP

  step "the cluster is made"
  docker network create "$name" >/dev/null
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 2 -subj /CN=kind-test-root \
    -keyout "$work/ca.key" -out "$work/ca.crt" 2>/dev/null
  {
    printf 'kind: Cluster\napiVersion: kind.x-k8s.io/v1alpha4\n'
    printf 'networking: { disableDefaultCNI: true, kubeProxyMode: none, podSubnet: 10.200.0.0/16 }\n'
    # One node holds every pod of a component: its images are pulled side by side.
    printf 'kubeadmConfigPatches:\n  - "kind: KubeletConfiguration\\nserializeImagePulls: false"\n'
    printf 'nodes:\n  - role: control-plane\n'
  } >"$work/kind.yaml"
  kind create cluster --quiet --name "$name" --image "$node_image" --config "$work/kind.yaml"

  step "pods reserve next to nothing"
  kubectl apply -f tests/kind/requests-policy.yaml >/dev/null
  # The API server takes a moment to enforce a new policy.
  eventually 60 "a new pod's reservation is lowered" reservation_is_lowered

  step "Cilium is installed"
  # The four settings kind forces: the API server's address and port, the network card, and the way to kind's DNS.
  helm install cilium cilium --repo https://helm.cilium.io/ --namespace kube-system \
    --version "$(yq --expression .spec.chart.spec.version kubernetes/controllers/cilium/helmrelease.yaml)" \
    --values kubernetes/controllers/cilium/values.yaml \
    --set "k8sServiceHost=$name-control-plane" --set k8sServicePort=6443 \
    --set devices=eth0 --set bpf.hostLegacyRouting=true >/dev/null

  step "Flux's controllers are installed"
  # A release looks at its dependencies again after 30 seconds unless told otherwise. flux reads files where it runs.
  (cd "$work" && flux install --components=source-controller,helm-controller --network-policy=false --export) \
    | sed 's/^\( *\)- --watch-all-namespaces.*/&\n\1- --requeue-dependency=5s/' \
    | kubectl apply --server-side -f - >/dev/null

  local crd
  for crd in ciliumnetworkpolicies ciliumclusterwidenetworkpolicies; do
    eventually 300 "Cilium's CRD $crd exists" kubectl get crd "$crd.cilium.io"
  done
  kubectl apply -f tests/kind/flux-policy.yaml >/dev/null
  apply 120 kubernetes/configs/security kubernetes/controllers/cilium/policies
  # The volumes' provisioner calls the API server.
  kubectl label namespace local-path-storage autark8s.org/api-server-access=true >/dev/null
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
  until "$@" >"$work/last" 2>&1; do
    if ((SECONDS >= deadline)); then
      echo "not in time: $current" >&2
      exit 1
    fi
    sleep 2
  done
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
  docker run --detach --name "$container" --network "$name" "$@" >/dev/null
}

address_of() { docker inspect "$name-$1" | jq -r --arg network "$name" '.[0].NetworkSettings.Networks[$network].IPAddress'; }

# forward <namespace> <workload> <port>: a port-forward, whose local address it puts in `forwarded`.
forward() {
  kubectl -n "$1" port-forward "$2" ":$3" >"$work/forward" 2>&1 &
  forwards+=($!)
  eventually 60 "the port-forward to $2 listens" grep -q '^Forwarding from 127.0.0.1:' "$work/forward"
  # shellcheck disable=SC2034
  forwarded=http://127.0.0.1:$(sed -n 's/^Forwarding from 127.0.0.1:\([0-9]*\) .*/\1/p' "$work/forward" | head -n 1)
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

# Removes what the run made and nothing else, also after a failure or an interrupt.
cleanup() {
  local status=$? left=0 pid
  trap '' INT TERM HUP
  set +e
  if ((status)) && ! $interrupted; then report >&2; fi
  for pid in ${forwards[@]+"${forwards[@]}"}; do kill "$pid" 2>/dev/null; done
  step "what the run made is removed"
  kind delete cluster --name "$name" >"$work/removal" 2>&1 || left=1
  for pid in ${containers[@]+"${containers[@]}"}; do docker rm --force --volumes "$pid" >>"$work/removal" 2>&1 || left=1; done
  if docker network inspect "$name" >/dev/null 2>&1; then docker network rm "$name" >>"$work/removal" 2>&1 || left=1; fi
  if ((left)); then
    echo "not all of $name is removed:" >&2
    cat "$work/removal" >&2
    status=1
  fi
  rm -rf -- "$work"
  echo "$component: $([[ $status == 0 ]] && echo passed || echo failed) after ${SECONDS}s"
  exit "$status"
}
