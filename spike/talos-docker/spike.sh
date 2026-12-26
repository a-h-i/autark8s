#!/usr/bin/env bash
# Spike, not to ship: a Talos cluster in rootful docker with the platform's machine config, Cilium and controllers layer.
# It CHANGES THE HOST'S SYSCTLS until a reboot: see REPORT.md. Don't run it on a shared machine.
# Usage: spike.sh render|up|down|create    Env: WORK=<folder on tmpfs> MEM=4gb
set -euo pipefail
repo=$(cd "$(dirname "$0")/../.." && pwd -P)
work=${WORK:-/dev/shm/tdspike} MEM=${MEM:-4gb}
name=tdspike cp=10.32.1.10 worker=10.32.1.11 image=ghcr.io/siderolabs/talos:v1.15.0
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
    docker logs "$name-$n" 2>&1 | grep -m1 'failed to validate config' && return 0
  done
  return 1
}

up() {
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
  ! refused
  wait_for 40 "talos API answers" tc -n $cp get hostname
  wait_for 60 "bootstrap accepted" tc -n $cp bootstrap
  wait_for 120 "kubeconfig" tc -n $cp kubeconfig --force --merge=false "$KUBECONFIG"
  kubectl config set-cluster small --server https://$cp:6443 --tls-server-name k8s.small.infra.example.com >/dev/null
  wait_for 180 "API server answers" kubectl get --raw /readyz
  wait_for 60 "both nodes registered" kubectl get node small-cp-1 small-worker-1
}

down() {
  docker ps -aq --filter "name=^$name-" | xargs -r docker rm -f -v >/dev/null
  docker network ls -q --filter "name=^$name(-out)?\$" | xargs -r docker network rm >/dev/null
  docker ps -a --filter "name=^$name-" --format 'left: {{.Names}}'
}
"$@"
