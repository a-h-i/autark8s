#!/usr/bin/env bash
# Spike, not to ship: a Talos cluster in rootful docker with the platform's machine config, Cilium and controllers layer.
# It CHANGES THE HOST'S SYSCTLS until a reboot: see REPORT.md. Don't run it on a shared machine.
# Usage, on a CI runner: spike.sh render, then sysctls, up, cilium_as_is, cilium, network, firewall, layer, alloy, cost, down    Env: WORK=<folder on tmpfs> MEM=4gb
set -euo pipefail
repo=$(cd "$(dirname "$0")/../.." && pwd -P)
work=${WORK:-/dev/shm/tdspike} MEM=${MEM:-4gb}
name=tdspike cp=10.32.1.10 image=ghcr.io/siderolabs/talos:v1.15.0
small=$repo/fixture-projects/small
export SOPS_AGE_KEY_FILE=$small/age.key TALOSCONFIG=$work/talosconfig KUBECONFIG=$work/kubeconfig
export HELM_CACHE_HOME=$work/helm HELM_CONFIG_HOME=$work/helm

t() { printf '%s [%4ds] %s\n' "$(date +%T)" "$SECONDS" "$*"; }
tc() { talosctl --endpoints $cp "$@"; }
wait_for() {
  local end=$((SECONDS + $1)) label=$2
  shift 2
  until "$@" >"$work/last" 2>&1; do
    ((SECONDS < end)) || {
      t "gave up: $label"
      tail -20 "$work/last"; return 1
    }
    sleep 1
  done
  t "$label"
}

# render: the module's configs for small, checked for metal and container, and its patches for docker's addresses.
render() {
  mkdir -p "$work/render" && chmod 700 "$work"
  local node role mode part
  sops -d "$small/talos/small/secrets.sops.yaml" >"$work/secrets.yaml"
  TF_VAR_secrets=$(<"$work/secrets.yaml")
  export TF_VAR_secrets TF_DATA_DIR=$work/tfdata
  cd "$repo/spike/talos-docker/render"
  tofu init -input=false >/dev/null
  tofu apply -auto-approve -input=false -no-color -state="$work/state.json" >/dev/null
  tofu output -state="$work/state.json" -json machine_configs >"$work/configs.json"
  tofu output -state="$work/state.json" -json patches >"$work/patches.json"
  for node in small-cp-1 small-worker-1; do
    jq -r --arg n $node '.[$n]' "$work/configs.json" >"$work/render/$node.yaml"
    for mode in metal container; do
      echo "--- talosctl validate --mode $mode $node"
      talosctl validate --mode $mode -c "$work/render/$node.yaml" || true
    done
  done
  for role in controlplane worker; do for part in common role; do
    jq -r --arg r $role --arg p $part '.[$r][$p]' "$work/patches.json" >"$work/render/$role-$part.yaml"
  done; done
  # Talos refuses false in a container.
  sed -i 's/forwardKubeDNSToHost: false/forwardKubeDNSToHost: true/' "$work"/render/*-common.yaml
}

# create: talosctl's own way. Fails: its etcd documents clash with the module's .cluster.etcd, and the nodes refuse the config.
create() {
  local role part args=()
  for role in controlplane worker; do for part in common role; do
    args+=("--config-patch-${role}s" "@$work/render/$role-$part.yaml")
  done; done
  talosctl cluster create docker --name $name --state "$work/state" --subnet 10.32.1.0/24 --workers 1 \
    --kubernetes-version 1.37.4 --memory-controlplanes "$MEM" --memory-workers "$MEM" \
    --talosconfig-destination "$TALOSCONFIG" "${args[@]}" "$@"
}

# node <name> <last octet>: a container as `talosctl cluster create docker` makes it, with the fixture's NICs and config.
node() {
  local hex
  hex=$(printf %02x "$2")
  docker create --name "$name-$1" --hostname "$1" --privileged --security-opt seccomp=unconfined --security-opt label=disable \
    --read-only --cgroupns private --memory "$MEM" --cpus 4 --sysctl net.ipv6.conf.all.disable_ipv6=0 \
    --mount type=tmpfs,target=/run --mount type=tmpfs,target=/system --mount type=tmpfs,target=/tmp \
    --mount type=volume,target=/var --mount type=volume,target=/system/state --mount type=volume,target=/opt \
    --network "name=$name,ip=10.32.1.$2,mac-address=52:54:00:20:01:$hex" \
    --network "name=$name-out,ip=10.33.1.$2,mac-address=52:54:00:21:01:$hex,gw-priority=1" \
    -e PLATFORM=container -e USERDATA="$(base64 -w0 "$work/render/$1.docker.yaml")" $image >/dev/null
  docker start "$name-$1" >/dev/null
}

# refused: a node that rejected its config never recovers, so waiting stops there.
refused() {
  local n
  for n in small-cp-1 small-worker-1; do
    docker logs "$name-$n" 2>&1 | grep 'failed to validate config' && return 0
  done
  return 1
}

up() {
  [ -n "${CI:-}" ] || {
    echo "spike.sh: the nodes write the host's sysctls; run this on a throwaway machine" >&2
    return 1
  }
  local n
  for n in small-cp-1 small-worker-1; do
    sed 's/forwardKubeDNSToHost: false/forwardKubeDNSToHost: true/' "$work/render/$n.yaml" >"$work/render/$n.docker.yaml"
    talosctl validate --mode container -c "$work/render/$n.docker.yaml"
  done
  talosctl gen config small https://$cp:6443 --with-secrets "$work/secrets.yaml" --output-types talosconfig -o "$TALOSCONFIG" --force
  docker network create --subnet 10.32.1.0/24 $name >/dev/null
  docker network create --subnet 10.33.1.0/24 $name-out >/dev/null
  node small-cp-1 10
  node small-worker-1 11
  t "containers started"
  sleep 5
  if refused; then return 1; fi
  wait_for 40 "talos API answers" tc -n $cp get hostname
  wait_for 60 "bootstrap accepted" tc -n $cp bootstrap
  wait_for 120 "kubeconfig" tc -n $cp kubeconfig --force --merge=false "$KUBECONFIG"
  kubectl config set-cluster small --server https://$cp:6443 --tls-server-name k8s.small.infra.example.com >/dev/null
  wait_for 180 "API server answers" kubectl get --raw /readyz
  wait_for 60 "both nodes registered" kubectl get node small-cp-1 small-worker-1
  # Logs and exec on the worker need its kubelet's certificate. The control plane's stays for the layer's approver.
  wait_for 60 "the worker's serving CSR" worker_csr
  worker_csr | xargs kubectl certificate approve
  kubectl get nodes -o wide
  kubectl get csr
}

worker_csr() {
  kubectl get csr -o json | jq -er '[.items[] | select(.spec.username == "system:node:small-worker-1" and .spec.signerName == "kubernetes.io/kubelet-serving")][0].metadata.name'
}

# sysctls <when>: the host's values, and what changed since the last time.
sysctls() {
  mkdir -p "$work"
  sysctl -a 2>/dev/null | grep -vE '^net\.(ipv[46]\.(conf|neigh)|mptcp)|random|dentry|inode|file-nr|^fs\.(nfs|quota)|ns_last_pid|conntrack_count|sched_domain|perf_|numa_|kernel\.(pty\.nr|hostname)' | sort >"$work/sysctls.$1"
  lsmod | awk '{print $1}' | sort >"$work/modules.$1"
  if [ -f "$work/sysctls.previous" ]; then
    echo "== the host's sysctls that changed: $1"
    diff "$work/sysctls.previous" "$work/sysctls.$1" | grep '^[<>]' || echo none
    echo "== the host's modules that came: $1"
    comm -13 "$work/modules.previous" "$work/modules.$1" | tr '\n' ' '
    echo
  fi
  cp "$work/sysctls.$1" "$work/sysctls.previous"
  cp "$work/modules.$1" "$work/modules.previous"
}

helm_cilium() {
  helm upgrade --install cilium cilium --repo https://helm.cilium.io --namespace kube-system \
    --version "$(yq .spec.chart.spec.version "$repo/kubernetes/controllers/cilium/helmrelease.yaml")" \
    -f "$repo/kubernetes/controllers/cilium/values.yaml" -f "$small/kubernetes/small/controllers/cilium/values.yaml" "$@" >"$work/helm.log" 2>&1 || {
      tail "$work/helm.log"; return 1
    }
}

agents() {
  local pod
  kubectl -n kube-system get pods -o wide
  for pod in $(kubectl -n kube-system get pods -l k8s-app=cilium -o name); do
    echo "--- $pod"
    kubectl -n kube-system get "$pod" -o json | jq -r '.status | ((.initContainerStatuses // []) + (.containerStatuses // []))[] | "\(.name) ready=\(.ready) restarts=\(.restartCount) \(.state | keys[0]) \(((.lastState.terminated // .state.terminated // .state.waiting // {}).message // "")[-700:])"'
  done
}

# cilium_as_is: the platform's values and small's, unchanged. It may fail: that is an answer.
cilium_as_is() {
  helm_cilium
  t "chart applied with no change"
  kubectl -n kube-system rollout status daemonset/cilium --timeout=100s || true
  agents
}

cilium() {
  helm_cilium -f "$repo/spike/talos-docker/cilium-values.yaml"
  t "chart applied with cilium-values.yaml"
  kubectl -n kube-system rollout status daemonset/cilium --timeout=240s || {
    agents
    kubectl -n kube-system logs ds/cilium -c cilium-agent --tail=60 | cut -c1-500
    return 1
  }
  kubectl wait --for=condition=Ready nodes --all --timeout=60s
  t "agents rolled out, nodes Ready"
  agents
  agent cilium-dbg status --verbose | grep -E '^(Kube|Cilium|Routing|Masq|Encryption|Host firewall|Attach|IPAM|Controller|Cluster health|Proxy)|Devices|Direct Routing|Socket LB|Mode|XDP|Status:' || true
  agent cilium-dbg encrypt status || true
  echo "eBPF programs: $(agent bpftool prog show | grep -c '^[0-9]*:')  maps: $(agent bpftool map show | grep -c '^[0-9]*:')"
  agent bpftool net show | head -20
  agent cat /proc/sys/net/core/bpf_jit_enable /host/proc/sys/kernel/unprivileged_bpf_disabled || true
}

# agent <command>: in the worker's Cilium agent.
agent() {
  kubectl -n kube-system exec "$(kubectl -n kube-system get pods -l k8s-app=cilium --field-selector spec.nodeName=small-worker-1 -o name)" -c cilium-agent -- "$@"
}

policies() { kustomize build "$repo/kubernetes/configs/security" | kubectl apply --server-side -f - >/dev/null; }

# try <node> <target> <what>: one connection from a new pod of the namespace spike, told by its exit code, with no kubelet call.
try() {
  local pod="try-$((++tries))" out
  kubectl apply -f - >/dev/null <<YAML
apiVersion: v1
kind: Pod
metadata: { name: $pod, namespace: spike, labels: { app: client } }
spec:
  nodeName: $1
  restartPolicy: Never
  tolerations: [{ operator: Exists }]
  containers:
    - name: c
      image: $agnhost
      args: [connect, "$2", --timeout=5s]
      terminationMessagePolicy: FallbackToLogsOnError
YAML
  for _ in $(seq 60); do
    out=$(kubectl -n spike get pod "$pod" -o json | jq -r '.status.containerStatuses[0].state.terminated // empty | "exit=\(.exitCode) \(.message // "")"')
    [ -z "$out" ] || break
    sleep 1
  done
  printf '%-14s -> %-28s %-38s %s\n' "$1" "$2" "$3" "${out:-no result}"
  [[ $out == exit=0* ]]
}
tries=0 agnhost=registry.k8s.io/e2e-test-images/agnhost:2.53

network() {
  local node ip svc other
  wait_for 60 "the platform's security policies applied" policies
  kubectl create namespace spike
  for node in small-cp-1 small-worker-1; do
    kubectl apply -f - >/dev/null <<YAML
apiVersion: v1
kind: Pod
metadata: { name: on-$node, namespace: spike, labels: { app: server, on: $node } }
spec:
  nodeName: $node
  tolerations: [{ operator: Exists }]
  containers: [{ name: c, image: $agnhost, args: [netexec, --http-port=8080] }]
---
apiVersion: v1
kind: Service
metadata: { name: on-$node, namespace: spike }
spec: { selector: { on: $node }, ports: [{ port: 80, targetPort: 8080 }] }
YAML
  done
  kubectl -n spike wait pod -l app=server --for=condition=Ready --timeout=90s
  ip=$(kubectl -n spike get pod on-small-worker-1 -o 'jsonpath={.status.podIP}')
  echo "== question 4: no policy for these pods yet"
  try small-worker-1 "$ip:8080" "blocked, same node" || true
  try small-cp-1 "$ip:8080" "blocked, other node" || true
  agent hubble observe --verdict DROPPED --namespace spike --last 5 || true
  kubectl apply -f - <<'YAML'
apiVersion: cilium.io/v2
kind: CiliumNetworkPolicy
metadata: { name: client-to-server, namespace: spike }
specs:
  - endpointSelector: { matchLabels: { app: server } }
    ingress: [{ fromEndpoints: [{ matchLabels: { app: client } }], toPorts: [{ ports: [{ port: "8080", protocol: TCP }] }] }]
  - endpointSelector: { matchLabels: { app: client } }
    egress: [{ toEndpoints: [{ matchLabels: { app: server } }], toPorts: [{ ports: [{ port: "8080", protocol: TCP }] }] }]
YAML
  sleep 5
  try small-worker-1 "$ip:8080" "allowed, same node" || true
  try small-cp-1 "$ip:8080" "allowed, other node" || true
  echo "== question 3"
  for node in small-cp-1 small-worker-1; do
    for svc in small-cp-1 small-worker-1; do
      other="other node"
      [ $node != $svc ] || other="own node"
      try $node "$(kubectl -n spike get service on-$svc -o 'jsonpath={.spec.clusterIP}'):80" "Service, backend on its $other" || true
      try $node "$(kubectl -n spike get pod on-$svc -o 'jsonpath={.status.podIP}'):8080" "pod on its $other" || true
    done
  done
  dns
}

# dns: a cluster name and an outside one, as Talos sets CoreDNS up in a container, then past the node's resolver.
dns() {
  echo "== DNS"
  kubectl apply -f - <<'YAML'
apiVersion: cilium.io/v2
kind: CiliumNetworkPolicy
metadata: { name: client-to-world, namespace: spike }
spec:
  endpointSelector: { matchLabels: { app: client } }
  egress: [{ toEntities: [world] }]
YAML
  kubectl -n kube-system rollout status deployment/coredns --timeout=60s || true
  kubectl -n kube-system get configmap coredns -o 'jsonpath={.data.Corefile}'
  try small-worker-1 on-small-worker-1.spike.svc.cluster.local:80 "a cluster name" || true
  if ! try small-worker-1 ghcr.io:443 "an outside name, CoreDNS as it is"; then
    agent hubble observe --verdict DROPPED --last 8 || true
    kubectl -n kube-system get configmap coredns -o json | jq '.data.Corefile |= sub("forward \\. /etc/resolv.conf"; "forward . 9.9.9.9 149.112.112.112")' | kubectl apply -f - 2>/dev/null
    kubectl -n kube-system rollout restart deployment/coredns
    kubectl -n kube-system rollout status deployment/coredns --timeout=90s || true
    try small-worker-1 ghcr.io:443 "an outside name, CoreDNS asks 9.9.9.9" || true
  fi
}

# firewall: the platform's rules, from the runner, which is .1 on both networks. Only 10.32.1.0/24 is the node network.
firewall() {
  local target result
  for target in 10.32.1.11:10250 10.33.1.11:10250 10.33.1.10:50000 10.33.1.11:50000 10.32.1.10:2379 10.33.1.10:2379; do
    result=0
    timeout 3 bash -c "echo >/dev/tcp/${target/://}" 2>/dev/null || result=$?
    case $result in 0) result=open ;; 124) result="dropped (timeout)" ;; *) result=refused ;; esac
    echo "from ${target%.*}.1 to $target: $result"
  done
}

# tree <tag> [no-alloy]: what the ArtifactGenerator autark8s makes, with small's own files, in the registry.
tree() {
  local out=$work/tree.$1 controllers
  rm -rf "$out"
  mkdir -p "$out/kubernetes"
  cp -R "$small/kubernetes/." "$out/kubernetes/"
  cp -R "$repo/kubernetes" "$out/kubernetes/autark8s"
  controllers=$out/kubernetes/small/controllers
  if [ "${2:-}" = no-alloy ]; then
    yq -i 'del(.resources[] | select(test("alloy"))) | del(.components)' "$controllers/kustomization.yaml"
  fi
  yq -i '. *= load("'"$repo/spike/talos-docker/cilium-values.yaml"'")' "$controllers/cilium/values.yaml"
  cat "$controllers/kustomization.yaml"
  flux push artifact "oci://localhost:5001/small:$1" --path "$out" --source spike --revision "$1" >/dev/null
}

layer_state() {
  kubectl get kustomizations.kustomize.toolkit.fluxcd.io,helmreleases.helm.toolkit.fluxcd.io -A
  kubectl get pods -A -o wide | grep -vE '^spike '
}

# layer: Flux's controllers, then small's infra-controllers as kubernetes/cluster defines it, from a registry.
layer() {
  docker run -d --name $name-registry --network "name=$name,ip=10.32.1.20" -p 127.0.0.1:5001:5000 docker.io/library/registry:2 >/dev/null
  wait_for 20 "the registry answers" curl -fsS http://localhost:5001/v2/
  tree no-alloy no-alloy
  kubectl create namespace flux-system --dry-run=client -o yaml | yq '.metadata.labels["autark8s.org/api-server-access"] = "true"' | kubectl apply --server-side -f -
  flux install --components=source-controller,kustomize-controller,helm-controller --export \
    | yq 'select(.kind != "Namespace")' | kubectl apply --server-side -f - >/dev/null
  kubectl -n flux-system wait deployment --all --for=condition=Available --timeout=180s || {
    kubectl -n flux-system describe pods | tail -40
    return 1
  }
  t "Flux's controllers run"
  kubectl -n flux-system create secret generic sops-age --from-file=age.agekey="$small/age.key"
  kustomize build "$work/tree.no-alloy/kubernetes/small" | yq 'select(.kind == "ConfigMap")' | kubectl apply -f -
  kubectl apply -f - <<'YAML'
apiVersion: source.toolkit.fluxcd.io/v1
kind: OCIRepository
metadata: { name: small, namespace: flux-system }
spec: { interval: 1h, insecure: true, url: "oci://10.32.1.20:5000/small", ref: { tag: no-alloy } }
YAML
  kustomize build "$repo/kubernetes/cluster" | CLUSTER_NAME=small REPO_SYNC_URL=none flux envsubst \
    | yq 'select(.kind == "Kustomization" and .metadata.name == "infra-controllers") | .spec.sourceRef = {"kind": "OCIRepository", "name": "small"}' \
    | kubectl apply -f -
  t "layer applied"
  local result=0
  kubectl -n flux-system wait kustomization/infra-controllers --for=condition=Ready --timeout=600s || result=1
  t "layer Ready: $([ $result = 0 ] && echo yes || echo no)"
  layer_state
  kubectl get csr
  [ $result = 0 ] || {
    kubectl get events -A --field-selector type=Warning --sort-by=.lastTimestamp | tail -30
    kubectl get helmreleases.helm.toolkit.fluxcd.io -A -o json | jq -r '.items[] | .metadata.name as $n | .status.conditions[]? | "\($n) \(.type)=\(.status) \(.message[0:400])"'
    kubectl -n flux-system get kustomization infra-controllers -o json | jq -r '.status.conditions[] | "\(.type)=\(.status) \(.message[0:800])"'
  }
  return $result
}

# alloy: the layer as the fixture has it.
alloy() {
  tree full
  kubectl -n flux-system patch ocirepository small --type=merge -p '{"spec": {"ref": {"tag": "full"}}}'
  flux reconcile source oci small
  flux reconcile kustomization infra-controllers --timeout=10s || true
  wait_for 120 "the DaemonSet alloy is there" kubectl -n alloy get daemonset alloy || true
  kubectl -n alloy rollout status daemonset/alloy --timeout=150s || true
  kubectl -n alloy get helmreleases,daemonsets,pods -o wide || true
  kubectl -n alloy get pods -o json | jq -r '.items[] | .metadata.name as $n | .status.containerStatuses[]? | "\($n) \(.name) ready=\(.ready) restarts=\(.restartCount) \(.state)"'
  local pod
  pod=$(kubectl -n alloy get pods -l app.kubernetes.io/name=alloy --field-selector spec.nodeName=small-worker-1 -o name | head -1)
  kubectl -n alloy describe "$pod" | sed -n '/^Events/,$p'
  kubectl -n alloy logs "$pod" -c alloy --tail=25 | cut -c1-400 || true
}

cost() {
  local n scope
  for n in small-cp-1 small-worker-1; do
    scope=$(docker inspect -f '{{.Id}}' $name-$n)
    scope=$(find /sys/fs/cgroup -maxdepth 3 -type d -name "*$scope*" | head -1)
    echo "$n: memory.peak $(($(cat "$scope/memory.peak") / 1048576)) MiB, page cache included"
    kubectl get node $n -o json | jq -r '"\(.status.images | length) images listed, \([.status.images[].sizeBytes] | add / 1048576 | floor) MiB"'
  done
  docker stats --no-stream --format '{{.Name}} {{.MemUsage}} net {{.NetIO}} cpu {{.CPUPerc}}'
  free -m
  df -h /
}

down() {
  docker ps -aq --filter "name=^$name-" | xargs -r docker rm -f -v >/dev/null
  docker network ls -q --filter "name=^$name(-out)?\$" | xargs -r docker network rm >/dev/null
  docker ps -a --filter "name=^$name-" --format 'left: {{.Names}}'
}
"$@"
