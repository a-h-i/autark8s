# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# public-reply.sh <hostname>: run by `autark8s cluster prove public-reply`, with KUBECONFIG and TALOSCONFIG set.
#
# Proves that a public address answers on the node NIC. Finds the Cilium L2
# lease holder of the address `<hostname>` resolves to and the nodes that run the
# Service's ready endpoints, which reply directly under Cilium's DSR. Captures
# 10 s on each one's `enp1s0` (node NIC) and `enp2s0` (way-out NIC) with
# `talosctl pcap` while curling the hostname, and prints PASS when the SYN
# reaches the lease holder, every reply on an `enp1s0` goes to the MAC the SYN
# came from, and no `enp2s0` saw the address. Otherwise it prints one line naming
# what failed and exits 1. Changes nothing on the cluster.
set -euo pipefail
hostname=$1
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT

fail() {
  echo "FAIL: $*"
  exit 1
}

url=https://$hostname/
ip=$(curl -sS -o /dev/null -m 10 -w '%{remote_ip}' "$url") || fail "curl $url did not connect"
[[ -n $ip ]] || fail "curl $url gave no address"

service=$(kubectl get svc -A -o json | yq -p json -r \
  ".items[] | select(.status.loadBalancer.ingress[]?.ip == \"$ip\") | .metadata.namespace + \"/\" + .metadata.name" | head -n 1)
[[ -n $service ]] || fail "no Service holds $ip"
holder=$(kubectl -n kube-system get lease "cilium-l2announce-${service%/*}.${service#*/}" -o jsonpath='{.spec.holderIdentity}') || holder=
[[ -n $holder ]] || fail "no lease holder for $service"
backends=$(kubectl -n "${service%/*}" get endpointslices -l "kubernetes.io/service-name=${service#*/}" -o json \
  | yq -p json -r '[.items[].endpoints[]? | select(.conditions.ready) | .nodeName] | unique | .[]')
[[ -n $backends ]] || fail "no ready endpoint for $service"
# shellcheck disable=SC2086 # $backends is a list of node names
mapfile -t nodes < <(printf '%s\n' "$holder" $backends | awk '!seen[$0]++')

nics=(enp1s0 enp2s0)
pids=()
names=()
for node in "${nodes[@]}"; do
  node_ip=$(kubectl get node "$node" -o jsonpath='{.status.addresses[?(@.type=="InternalIP")].address}')
  [[ -n $node_ip ]] || fail "no address for node $node"
  for nic in "${nics[@]}"; do
    talosctl --talosconfig "$TALOSCONFIG" -n "$node_ip" pcap --interface "$nic" --duration 10s -o - \
      >"$work/$node-$nic.pcap" 2>"$work/$node-$nic.err" &
    pids+=($!)
    names+=("$node $nic")
  done
done
sleep 2
curl -sS -o /dev/null -m 6 "$url" || fail "curl $url failed during the capture"
for i in "${!pids[@]}"; do
  # shellcheck disable=SC2086 # a name is "<node> <nic>"
  set -- ${names[$i]}
  wait "${pids[$i]}" || fail "the capture on $2 of $1 failed: $(head -n 1 "$work/$1-$2.err")"
done

# frames <node> <nic>: writes tcpdump's link-level lines for the address to $work/<node>-<nic>.txt, or fails naming the capture.
# talosctl ends a capture mid-frame, so a truncated end is not a failure.
frames() {
  tcpdump -nn -e -r "$work/$1-$2.pcap" ip host "$ip" >"$work/$1-$2.txt" 2>"$work/$1-$2.tcpdump" \
    || grep -q 'truncated dump file; tried to read [0-9]* captured bytes' "$work/$1-$2.tcpdump" \
    || fail "cannot read the $2 capture of $1: $(tail -n 1 "$work/$1-$2.tcpdump")"
}
# shellcheck disable=SC2086 # a name is "<node> <nic>"
for i in "${!names[@]}"; do frames ${names[$i]}; done

# Each line reads: <time> <src mac> > <dst mac>, ethertype ..., <src ip>.<port> > <dst ip>.<port>: Flags [..]
syn_mac=$(awk -v ip="$ip" '$0 ~ "> " ip "\\.[0-9]+: Flags \\[S\\]" { print $2; exit }' "$work/$holder-enp1s0.txt")
[[ -n $syn_mac ]] || fail "no SYN to $ip on enp1s0 of $holder"

repliers=()
for node in "${nodes[@]}"; do
  replies=$(awk -v ip="$ip" '$0 ~ " " ip "\\.[0-9]+ > " { sub(",", "", $4); print $4 }' "$work/$node-enp1s0.txt")
  if [[ -n $replies ]]; then
    wrong=$(grep -vx "$syn_mac" <<<"$replies" | head -n 1 || true)
    [[ -z $wrong ]] || fail "a reply from $ip on enp1s0 of $node went to $wrong, the SYN came from $syn_mac"
    repliers+=("$node")
  fi
  [[ ! -s $work/$node-enp2s0.txt ]] || fail "traffic for $ip on enp2s0 of $node"
done
list() {
  local IFS=, joined
  joined="$*"
  echo "${joined//,/, }"
}
[[ ${#repliers[@]} -gt 0 ]] || fail "no reply from $ip on enp1s0 of $(list "${nodes[@]}")"
echo "PASS public reply on $holder: replies from $ip leave enp1s0 of $(list "${repliers[@]}") to $syn_mac, enp2s0 saw none"
