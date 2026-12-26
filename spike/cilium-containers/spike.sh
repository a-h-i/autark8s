#!/usr/bin/env bash
# Spike, not to ship: a Talos cluster in rootless podman without a CNI or kube-proxy, and the platform's Cilium on it.
# Usage: spike.sh up|cilium [extra helm args]|agent|probe|evidence|down    Env: MEM=3g WORK=/dev/shm/ciliumspike
set -euo pipefail
repo=$(cd "$(dirname "$0")/../.." && pwd -P)
# The containers go in the tests' slice, not this script: test-slice stops conmon, and so the nodes, when a script ends.
slice=${AUTARK8S_TEST_SLICE-autark8s_tests.slice}
"$repo/scripts/test-slice" "$(
  sleep 2 >/dev/null &
  echo $!
)"
work=${WORK:-/dev/shm/ciliumspike} MEM=${MEM:-3g}
name=ciliumspike net=10.32.77
small=$repo/fixture-projects/small
export SOPS_AGE_KEY_FILE=$small/age.key

t() { printf '%s [%4ds] %s\n' "$(date +%T)" "$SECONDS" "$*"; }
there() { podman unshare --rootless-netns env XDG_RUNTIME_DIR="$work" HELM_CACHE_HOME="$work/helm" HELM_CONFIG_HOME="$work/helm" "$@"; }
tc() { there talosctl --talosconfig "$work/gen/talosconfig" "$@"; }
kc() { there kubectl --kubeconfig "$work/kubeconfig" --request-timeout=10s "$@"; }
wait_for() {
  local end=$((SECONDS + $1)) label=$2
  shift 2
  until "$@" >"$work/last" 2>&1; do
    ((SECONDS < end)) || {
      t "gave up: $label"
      tail -20 "$work/last"; return 1
    }
    if podman logs --tail 40 $name-cp-1 2>&1 | grep -m1 'failed to validate config'; then return 1; fi
    sleep 1
  done
  t "$label"
}

image() {
  local folder=$repo/images/talos-test-node hash
  hash=$(cat "$folder/Containerfile" "$folder/runc.go" "$repo/mise.lock" | sha256sum)
  talos_image=localhost/autark8s-talos-test-node:${hash:0:12}
  podman image exists "$talos_image" || podman build -q -t "$talos_image" -f "$folder/Containerfile" "$repo"
}

# node <name> <ip> <role>
node() {
  local parent=()
  [ -n "${CI:-}" ] || parent=(--cgroup-parent "$slice")
  USERDATA=$(base64 -w0 "$work/gen/$3.yaml") podman run -d --name "$name-$1" --hostname "small-$1" \
    --network $name --ip "$2" --memory "$MEM" "${parent[@]}" \
    --cap-add all --read-only --security-opt seccomp=unconfined --security-opt unmask=all --security-opt label=disable \
    --tmpfs /run --tmpfs /system --tmpfs /tmp -v /system/state -v /var -v /etc/cni -v /etc/kubernetes \
    -v /usr/libexec/kubernetes -v /opt -e PLATFORM=container -e USERDATA "$talos_image" >/dev/null
}

up() {
  mkdir -p "$work" && chmod 700 "$work"
  image
  # The network documents of tofu/modules/talos-config/patches. Not its forwardKubeDNSToHost: false, which Talos
  # refuses in a container: "forwardKubeDNSToHost must be enabled in container mode".
  cat >"$work/common.yaml" <<'YAML'
apiVersion: v1alpha1
kind: KubeNetworkConfig
podSubnets: ["10.129.0.0/16"]
---
apiVersion: v1alpha1
kind: KubeFlannelCNIConfig
$patch: delete
YAML
  cat >"$work/cp.yaml" <<'YAML'
apiVersion: v1alpha1
kind: KubeProxyConfig
enabled: false
YAML
  sops -d "$small/talos/small/secrets.sops.yaml" >"$work/secrets.yaml"
  talosctl gen config small "https://$net.10:6443" --with-secrets "$work/secrets.yaml" --kubernetes-version 1.37.4 \
    --config-patch @"$work/common.yaml" --config-patch-control-plane @"$work/cp.yaml" \
    --output-types controlplane,worker,talosconfig --with-docs=false --with-examples=false -o "$work/gen"
  podman network create --subnet $net.0/24 $name >/dev/null
  node cp-1 $net.10 controlplane
  node worker-1 $net.11 worker
  talosctl --talosconfig "$work/gen/talosconfig" config endpoint $net.10
  t "containers started"
  wait_for 90 "talos API answers" tc -n $net.10 get hostname
  wait_for 90 "bootstrap accepted" tc -n $net.10 bootstrap
  wait_for 240 "kubeconfig" tc -n $net.10 kubeconfig --force --merge=false "$work/kubeconfig"
  wait_for 300 "API server answers" kc get --raw /readyz
  wait_for 120 "both nodes registered" kc get node small-cp-1 small-worker-1
}

# cilium [helm args]: the platform's chart and values, then the cluster's, then the arguments.
cilium() {
  local version
  version=$(yq .spec.chart.spec.version "$repo/kubernetes/controllers/cilium/helmrelease.yaml")
  there helm --kubeconfig "$work/kubeconfig" upgrade --install cilium cilium --repo https://helm.cilium.io \
    --version "$version" --namespace kube-system -f "$repo/kubernetes/controllers/cilium/values.yaml" \
    -f "$small/kubernetes/small/controllers/cilium/values.yaml" "$@" >"$work/helm.log" 2>&1 || {
      tail "$work/helm.log"; return 1
    }
  t "chart $version applied"
}

evidence() {
  kc get nodes
  kc -n kube-system get pods -o wide
  local pod c
  for pod in $(kc -n kube-system get pods -l k8s-app=cilium -o name); do
    for c in $(kc -n kube-system get "$pod" -o 'jsonpath={.spec.initContainers[*].name} {.spec.containers[*].name}'); do
      echo "--- $pod $c"
      kc -n kube-system logs "$pod" -c "$c" --tail=15 2>&1 || true
    done
  done
}

# agent: why the newest agent pod is not running.
agent() {
  local pod
  pod=$(kc -n kube-system get pods -l k8s-app=cilium --sort-by=.metadata.creationTimestamp -o name | tail -1)
  kc -n kube-system get "$pod" --no-headers
  kc -n kube-system get "$pod" -o json | jq -r '.status | (.initContainerStatuses + .containerStatuses)[] | "\(.name) ready=\(.ready) restarts=\(.restartCount) \(.state | keys[0]) \((.lastState.terminated // .state.terminated // {}).exitCode)"'
  { kc -n kube-system logs "$pod" -c cilium-agent --previous 2>/dev/null || kc -n kube-system logs "$pod" -c cilium-agent; } | grep -E 'level=(error|fatal)|bpf\(|not permitted|denied' | cut -c1-600 | tail -12
}

# probe: asks the kernel for eBPF from a privileged pod on the node.
probe() {
  kc delete --ignore-not-found -f "$repo/spike/cilium-containers/probe-pod.yaml" >/dev/null
  kc apply -f "$repo/spike/cilium-containers/probe-pod.yaml" >/dev/null
  wait_for 40 "probe pod ended" kc -n kube-system wait pod/bpf-probe --for=jsonpath='{.status.phase}'=Succeeded --timeout=5s
  kc -n kube-system logs bpf-probe
}

down() {
  podman ps -aq --filter "name=^$name-" | xargs -r podman rm -f -v -t 0 >/dev/null
  ! podman network exists $name || podman network rm $name >/dev/null
  rm -rf -- "$work"
}
"$@"
