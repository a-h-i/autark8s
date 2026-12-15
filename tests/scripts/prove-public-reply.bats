#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-prove-public-reply against stub kubectl, talosctl, tcpdump,
# curl and sleep. The stubs replay text captures; nothing touches a cluster.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$BATS_TEST_TMPDIR/repo
  bin=$BATS_TEST_TMPDIR/bin
  export PCAP_DIR=$BATS_TEST_TMPDIR/pcap
  mkdir -p "$fx" "$bin" "$PCAP_DIR"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && export HOME=$BATS_TEST_TMPDIR && cd "$fx" || return
  cat >"$bin/autark8s" <<'STUB'
#!/bin/sh
case "$3 $4" in
  "cluster kubeconfig") echo "export KUBECONFIG=/dev/null" ;;
  "cluster talosconfig") echo /dev/null ;;
  *) echo "unexpected autark8s $*" >&2; exit 1 ;;
esac
STUB
  cat >"$bin/kubectl" <<'STUB'
#!/bin/sh
case "$*" in
  "get svc -A -o json") cat "$PCAP_DIR/services.json" ;;
  # Cilium names the lease cilium-l2announce-<namespace>.<name>.
  "-n kube-system get lease cilium-l2announce-envoy-gateway-system.envoy "*) [ -f "$PCAP_DIR/no-lease" ] || printf 'node-a' ;;
  "-n envoy-gateway-system get endpointslices -l kubernetes.io/service-name=envoy -o json") cat "$PCAP_DIR/endpoints.json" ;;
  "get node node-a"*) printf '10.32.1.21' ;;
  "get node node-b"*) printf '10.32.1.22' ;;
  *) echo "unexpected kubectl $*" >&2; exit 1 ;;
esac
STUB
  cat >"$bin/curl" <<'STUB'
#!/bin/sh
for a in "$@"; do [ "$a" = -w ] && printf '203.0.113.5'; done
exit 0
STUB
  cat >"$bin/talosctl" <<'STUB'
#!/bin/sh
# Each node's captures are $PCAP_DIR/<node address>/<nic>.
while [ $# -gt 0 ]; do [ "$1" = --interface ] && nic=$2; [ "$1" = -n ] && node=$2; shift; done
if [ -f "$PCAP_DIR/$node/$nic.fail" ]; then cat "$PCAP_DIR/$node/$nic.fail" >&2; exit 1; fi
cat "$PCAP_DIR/$node/$nic"
STUB
  cat >"$bin/tcpdump" <<'STUB'
#!/bin/sh
while [ $# -gt 0 ]; do [ "$1" = -r ] && f=$2; shift; done
[ -s "$f" ] || { echo "tcpdump: truncated dump file" >&2; exit 1; }
grep -v '^#' "$f" || true
if grep -q '^# cut mid-frame' "$f"; then
  echo "tcpdump: pcap_loop: truncated dump file; tried to read 4096 captured bytes, only got 0" >&2; exit 1
fi
STUB
  printf '#!/bin/sh\nexit 0\n' >"$bin/sleep"
  chmod +x "$bin"/*
  export PATH=$bin:$PATH
  cat >"$PCAP_DIR/services.json" <<'JSON'
{"items":[
 {"metadata":{"namespace":"a","name":"other"},"status":{"loadBalancer":{"ingress":[{"ip":"203.0.113.9"}]}}},
 {"metadata":{"namespace":"envoy-gateway-system","name":"envoy"},"status":{"loadBalancer":{"ingress":[{"ip":"203.0.113.5"}]}}}
]}
JSON
  a=$PCAP_DIR/10.32.1.21 b=$PCAP_DIR/10.32.1.22
  mkdir -p "$a" "$b"
  backends node-a
}

# backends <node>...: the Service's ready endpoints run on these nodes; a not-ready one runs on node-c.
backends() {
  {
    printf '{"items":[{"endpoints":['
    for n in "$@"; do printf '{"nodeName":"%s","conditions":{"ready":true}},' "$n"; done
    printf '{"nodeName":"node-c","conditions":{"ready":false}}]}]}\n'
  } >"$PCAP_DIR/endpoints.json"
}

# frame <src mac> <dst mac> <src ip.port> <dst ip.port> <flags>: one tcpdump -e line.
frame() { printf '12:00:00.000000 %s > %s, ethertype IPv4 (0x0800), length 74: %s > %s: Flags [%s], seq 0\n' "$@"; }

good_capture() {
  frame 02:00:00:00:00:01 52:54:00:00:00:01 198.51.100.7.40000 203.0.113.5.443 S >"$a/enp1s0"
  frame 52:54:00:00:00:01 02:00:00:00:00:01 203.0.113.5.443 198.51.100.7.40000 S. >>"$a/enp1s0"
  echo "# a pcap with a header and no packets" >"$a/enp2s0"
}

@test "prove-public-reply passes when replies go to the MAC the SYN came from and enp2s0 is quiet" {
  good_capture
  run "$repo/autark8s-tools/bin/autark8s-prove-public-reply" t grafana.example
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [[ "$output" == "PASS public reply on node-a"* ]]
}

@test "prove-public-reply passes on a capture that ends mid-frame" {
  good_capture
  echo "# cut mid-frame" >>"$a/enp1s0"
  echo "# cut mid-frame" >>"$a/enp2s0"
  run "$repo/autark8s-tools/bin/autark8s-prove-public-reply" t grafana.example
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [[ "$output" == "PASS public reply on node-a"* ]]
}

@test "prove-public-reply names the MAC when a reply goes to another MAC" {
  good_capture
  frame 52:54:00:00:00:01 02:00:00:00:00:99 203.0.113.5.443 198.51.100.7.40000 . >>"$a/enp1s0"
  run "$repo/autark8s-tools/bin/autark8s-prove-public-reply" t grafana.example
  [ "$status" -eq 1 ]
  [[ "$output" == *"went to 02:00:00:00:00:99, the SYN came from 02:00:00:00:00:01"* ]]
}

@test "prove-public-reply fails when the address shows traffic on enp2s0" {
  good_capture
  frame 52:54:00:21:01:15 02:00:00:00:00:02 203.0.113.5.443 198.51.100.7.40000 S. >"$a/enp2s0"
  run "$repo/autark8s-tools/bin/autark8s-prove-public-reply" t grafana.example
  [ "$status" -eq 1 ]
  [[ "$output" == *"traffic for 203.0.113.5 on enp2s0"* ]]
}

# dsr_capture: the SYN reaches node-a, and node-b, which runs the backend, replies (Cilium DSR).
dsr_capture() {
  backends node-b
  frame 02:00:00:00:00:01 52:54:00:00:00:01 198.51.100.7.40000 203.0.113.5.443 S >"$a/enp1s0"
  echo "# a pcap with a header and no packets" >"$a/enp2s0"
  frame 52:54:00:00:00:02 02:00:00:00:00:01 203.0.113.5.443 198.51.100.7.40000 S. >"$b/enp1s0"
  echo "# a pcap with a header and no packets" >"$b/enp2s0"
}

@test "prove-public-reply passes when another node runs the backend and replies to the MAC the SYN came from" {
  dsr_capture
  run "$repo/autark8s-tools/bin/autark8s-prove-public-reply" t grafana.example
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$output" = "PASS public reply on node-a: replies from 203.0.113.5 leave enp1s0 of node-b to 02:00:00:00:00:01, enp2s0 saw none" ]
}

@test "prove-public-reply names the node when its reply goes to another MAC" {
  dsr_capture
  frame 52:54:00:00:00:02 02:00:00:00:00:99 203.0.113.5.443 198.51.100.7.40000 . >>"$b/enp1s0"
  run "$repo/autark8s-tools/bin/autark8s-prove-public-reply" t grafana.example
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: a reply from 203.0.113.5 on enp1s0 of node-b went to 02:00:00:00:00:99, the SYN came from 02:00:00:00:00:01" ]
}

@test "prove-public-reply fails when the backend's node shows traffic on enp2s0" {
  dsr_capture
  frame 52:54:00:21:01:15 02:00:00:00:00:02 203.0.113.5.443 198.51.100.7.40000 S. >"$b/enp2s0"
  run "$repo/autark8s-tools/bin/autark8s-prove-public-reply" t grafana.example
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: traffic for 203.0.113.5 on enp2s0 of node-b" ]
}

@test "prove-public-reply fails when no node replies" {
  dsr_capture
  echo "# a pcap with a header and no packets" >"$b/enp1s0"
  run "$repo/autark8s-tools/bin/autark8s-prove-public-reply" t grafana.example
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: no reply from 203.0.113.5 on enp1s0 of node-a, node-b" ]
}

@test "prove-public-reply fails when the Service has no ready endpoint" {
  good_capture
  backends
  run "$repo/autark8s-tools/bin/autark8s-prove-public-reply" t grafana.example
  [ "$status" -eq 1 ]
  [ "$output" = "FAIL: no ready endpoint for envoy-gateway-system/envoy" ]
}

@test "prove-public-reply fails when no lease is found" {
  good_capture
  touch "$PCAP_DIR/no-lease"
  run "$repo/autark8s-tools/bin/autark8s-prove-public-reply" t grafana.example
  [ "$status" -eq 1 ]
  [[ "$output" == "FAIL: no lease holder for envoy-gateway-system/envoy" ]]
}

@test "prove-public-reply names the NIC when its capture fails" {
  good_capture
  echo "apid: no such interface" >"$a/enp2s0.fail"
  run "$repo/autark8s-tools/bin/autark8s-prove-public-reply" t grafana.example
  [ "$status" -eq 1 ]
  [[ "$output" == "FAIL: the capture on enp2s0 of node-a failed: apid: no such interface" ]]
}

@test "prove-public-reply names the NIC when its capture is empty" {
  good_capture
  : >"$a/enp1s0"
  run "$repo/autark8s-tools/bin/autark8s-prove-public-reply" t grafana.example
  [ "$status" -eq 1 ]
  [[ "$output" == "FAIL: cannot read the enp1s0 capture of node-a: tcpdump: truncated dump file" ]]
}
