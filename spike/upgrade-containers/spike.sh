#!/usr/bin/env bash
# Spike, not to ship: a Talos cluster in rootless podman, and `autark8s cluster upgrade small` on it.
# Usage: spike.sh up|wait|upgrade|down|state   Env: CPS=3 MEM=3g FROM=1.37.3 WORK=/dev/shm/spikeupg
set -euo pipefail
repo=$(cd "$(dirname "$0")/../.." && pwd -P)
here=$repo/spike/upgrade-containers
work=${WORK:-/dev/shm/spikeupg}
CPS=${CPS:-3} WORKERS=${WORKERS:-1} MEM=${MEM:-3g} FROM=${FROM:-1.37.3}
name=spikeupg net=10.32.1 api=k8s.small.infra.example.com
project=$work/project runtime=$work/run
proxy_image=docker.io/library/haproxy:3.2-alpine@sha256:b0277d2d1dd31051fc74fe5f81b3ed1c9df10046b43a5ec3cf7eb3ce1e7a7d62
export SOPS_AGE_KEY_FILE=$project/age.key PATH=$repo/.cache/bin:$PATH

t() { printf '%s [%4ds] %s\n' "$(date +%T)" "$SECONDS" "$*"; }
there() {
  podman unshare --rootless-netns env XDG_RUNTIME_DIR="$runtime" \
    bash -c 'mount --bind "$1" /etc/hosts && cd "$2" && shift 2 && exec "$@"' - "$work/hosts" "$project" "$@"
}
tc() { there talosctl --talosconfig "$runtime/talosconfig" "$@"; }
kc() { there kubectl --kubeconfig "$runtime/kubeconfig" --request-timeout=10s "$@"; }
cp_ips() {
  local i
  for ((i = 1; i <= CPS; i++)); do echo "$net.$((i == 1 ? 10 : 10 + i))"; done
}
node_ips() {
  cp_ips
  [ "$WORKERS" = 0 ] || echo "$net.11"
}
nodes=$((CPS + WORKERS))

image() {
  local folder=$repo/images/talos-test-node hash
  hash=$(cat "$folder/Containerfile" "$folder/runc.go" "$repo/mise.lock" | sha256sum)
  talos_image=localhost/autark8s-talos-test-node:${hash:0:12}
  podman image exists "$talos_image" || podman build -q -t "$talos_image" -f "$folder/Containerfile" "$repo"
}

# node <container> <hostname> <ip> <role>
node() {
  USERDATA=$(base64 -w0 "$runtime/gen/$4.yaml") podman run -d --name "$1" \
    --hostname "$2" --network $name --ip "$3" --memory "$MEM" \
    --cap-add all --read-only --security-opt seccomp=unconfined --security-opt unmask=all --security-opt label=disable \
    --tmpfs /run --tmpfs /system --tmpfs /tmp -v /system/state -v /var -v /etc/cni -v /etc/kubernetes \
    -v /usr/libexec/kubernetes -v /opt -e PLATFORM=container -e USERDATA "$talos_image" >/dev/null
}

up() {
  SECONDS=0
  mkdir -p "$work" "$runtime" && chmod 700 "$work"
  cp -R "$repo/fixture-projects/small" "$project"
  local peers='' i ip
  for ((i = 2; i <= CPS; i++)); do
    id=$i yq -i '.node_pools.controlplane.nodes["small-cp-" + strenv(id)] = {"host": "small-host", "ip_last_octet": 10 + env(id)}' \
      "$project/topology/clusters/small.yaml"
  done
  image
  podman image exists "$proxy_image" || podman pull -q "$proxy_image"
  podman network create --subnet $net.0/24 $name >/dev/null
  sops -d "$project/talos/small/secrets.sops.yaml" >"$runtime/secrets.yaml"
  talosctl gen config small "https://$api:6443" --with-secrets "$runtime/secrets.yaml" --additional-sans "$api" \
    --kubernetes-version "$FROM" ${PATCH:+--config-patch @"$PATCH"} ${PATCH2:+--config-patch @"$PATCH2"} \
    --output-types controlplane,worker,talosconfig --with-docs=false --with-examples=false -o "$runtime/gen"
  i=0
  for ip in $(cp_ips); do
    i=$((i + 1))
    node $name-cp-$i small-cp-$i "$ip" controlplane
    peers+="{name: small-cp-$i, out_ip: $ip},"
  done
  [ "$WORKERS" = 0 ] || node $name-worker-1 small-worker-1 $net.11 worker
  cat >"$work/render.yml" <<PLAY
- hosts: localhost
  gather_facts: false
  vars:
    ansible_host: $net.2
    api_proxy_clusters: [{name: small, api_hostname: $api, api_peers: [], controlplanes: [${peers%,}]}]
  tasks:
    - ansible.builtin.template:
        src: $repo/ansible/ansible_collections/autark8s/host/roles/api_proxy/templates/haproxy.cfg.j2
        dest: $work/haproxy.cfg
        mode: "0644"
PLAY
  : >"$work/ansible.cfg"
  (cd "$work" && ANSIBLE_CONFIG=$work/ansible.cfg ANSIBLE_LOCAL_TEMP=$work/ansible ansible-playbook -i localhost, -c local render.yml >/dev/null)
  podman run -d --name $name-proxy --user root --network $name --ip $net.2 \
    -v "$work/haproxy.cfg:/usr/local/etc/haproxy/haproxy.cfg:ro,Z" "$proxy_image" >/dev/null
  printf '127.0.0.1 localhost\n%s %s\n' $net.2 $api >"$work/hosts"
  talosctl --talosconfig "$runtime/gen/talosconfig" config endpoint $(cp_ips)
  cp "$runtime/gen/talosconfig" "$runtime/talosconfig"
  t "containers started ($CPS control planes, $WORKERS workers, $MEM each)"
}

# wait_for <seconds> <label> <command...>
wait_for() {
  local end=$((SECONDS + $1)) label=$2
  shift 2
  until "$@" >"$work/last" 2>&1; do
    ((SECONDS < end)) || {
      t "gave up: $label"
      tail -20 "$work/last"; return 1
    }
    sleep 2
  done
  t "$label"
}
talos_up() {
  local ip
  for ip in $(node_ips); do tc -e "$ip" -n "$ip" get hostname; done
}
all_ready() { [ "$(kc get nodes --no-headers | awk '$2=="Ready"' | wc -l)" = "$nodes" ]; }
pods_ready() { ! kc get pods -A --no-headers | awk '{split($3,r,"/")} r[1]!=r[2] || $4!="Running"' | grep . && [ "$(kc get pods -A --no-headers | wc -l)" -ge $((CPS * 3 + nodes * 2 + 2)) ]; }

wait_up() {
  SECONDS=0
  wait_for 90 "talos API answers" talos_up
  wait_for 90 "bootstrap accepted" tc -n $net.10 bootstrap
  wait_for 240 "kubeconfig" tc -n $net.10 kubeconfig --force --merge=false "$runtime/kubeconfig"
  wait_for 300 "API server answers" kc get --raw /readyz
  wait_for 300 "all nodes Ready" all_ready
  wait_for 300 "all pods Running and ready" pods_ready
}

state() {
  kc get nodes -o wide
  kc get pods -A -o custom-columns=NS:.metadata.namespace,POD:.metadata.name,IMAGE:.spec.containers[*].image,PHASE:.status.phase
}

upgrade() {
  SECONDS=0
  t "upgrade start"
  there python3 "$here/answer.py" autark8s cluster upgrade small 2>&1 | tee "$work/upgrade.log" | awk '{ print strftime("%T"), $0; fflush() }'
  t "upgrade command ended"
  wait_for 300 "all nodes Ready" all_ready
  wait_for 300 "all pods Running and ready" pods_ready
}

# verify: every component, on every node, by what runs and by each node's machine config.
verify() {
  local bad=0 ip
  kc get nodes -o 'custom-columns=NODE:.metadata.name,KUBELET:.status.nodeInfo.kubeletVersion,PROXY:.status.nodeInfo.kubeProxyVersion'
  kc -n kube-system get pods -o 'custom-columns=POD:.metadata.name,IMAGE:.spec.containers[0].image' | grep -E 'kube-(apiserver|controller|scheduler|proxy)'
  kc version
  for ip in $(node_ips); do
    echo "$ip machine config:"
    tc -n "$ip" get mc v1alpha1 -o yaml | grep -oE '(kube-apiserver|kube-controller-manager|kube-scheduler|kube-proxy|kubelet):v[0-9.]+' | sort -u | tr '\n' ' '
    echo
  done
  [ "$(kc get nodes -o 'jsonpath={.items[*].status.nodeInfo.kubeletVersion}' | tr ' ' '\n' | grep -cx v1.37.4)" = "$nodes" ] || bad=1
  [ "$(kc -n kube-system get pods -o 'jsonpath={.items[*].spec.containers[0].image}' | tr ' ' '\n' | grep -E '/kube-(apiserver|controller-manager|scheduler|proxy):' | grep -c ':v1.37.4$')" = $((CPS * 3 + nodes)) ] || bad=1
  [ $bad = 0 ] && echo "VERIFIED: all on v1.37.4" || {
    echo "NOT VERIFIED"; return 1
  }
}

# measure: memory peaks, disk, images and received bytes of each node.
measure() {
  local c ip group
  for c in $(podman ps --filter "name=^$name-" --format '{{.Names}}' | sort); do
    group=/sys/fs/cgroup$(podman inspect -f '{{.State.CgroupPath}}' "$c")
    printf '%s peak=%sMiB now=%sMiB anon=%sMiB oom=%s ' "$c" $(($(cat "$group/memory.peak") >> 20)) \
      $(($(cat "$group/memory.current") >> 20)) $(($(awk '$1=="anon"{print $2}' "$group/memory.stat") >> 20)) \
      "$(awk '$1=="oom_kill"{print $2}' "$group/memory.events")"
    podman stats --no-stream --format 'net={{.NetIO}}' "$c"
    for v in $(podman inspect -f '{{range .Mounts}}{{if eq .Type "volume"}}{{.Source}}:{{.Destination}} {{end}}{{end}}' "$c"); do
      podman unshare du -sm "${v%%:*}" | awk -v d="${v##*:}" '$1>0 {print "    " d " " $1 "MiB"}'
    done
  done
  for ip in $(node_ips); do
    for ns in cri system; do
      tc -n "$ip" image list --namespace $ns 2>/dev/null | tail -n +2 | awk -v ip="$ip" -v ns=$ns '{print ip, ns, $0}'
    done
  done >"$work/images"
  echo "images held, by node:"
  awk '{print $1, $4}' "$work/images" | grep -v 'sha256:' | sort -u | awk '{n[$1]++} END {for (i in n) print "   ", i, n[i]}'
  awk '{print $4}' "$work/images" | grep -v 'sha256:' | sort | uniq -c
  podman image list --format '{{.Repository}}:{{.Tag}} {{.Size}}' | grep -E "haproxy|talos-test-node" | head -3
}

# all: one whole run, from nothing to nothing.
all() {
  local start
  start=$(date +%s)
  up
  wait_up
  upgrade
  verify
  measure
  t "whole run: $(($(date +%s) - start)) s"
  down
}

down() {
  podman ps -aq --filter "name=^$name-" | xargs -r podman rm -f -v -t 0 >/dev/null
  podman network exists $name && podman network rm $name >/dev/null
  rm -rf -- "$work"
}
"$@"
