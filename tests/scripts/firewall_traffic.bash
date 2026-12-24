#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Usage: unshare --user --map-root-user --net --pid --fork --mount-proc bash tests/scripts/firewall_traffic.bash <ruleset> <uplink group> grouped|renamed|ungrouped|rerouted
#
# Sends connections through a host's firewall and prints, for each, `open` or `closed`. It runs in private namespaces
# and changes nothing on this machine. The namespace it starts in is the host, 198.51.100.1, with these interfaces,
# each with a peer in a namespace of its own:
#   enp0s4         the uplink's card: the internet, and a server in the host's own subnet
#   enp0s9         a second card
#   other0         an interface the rules don't know
#   enp0s4.100     a VLAN someone added to the uplink's card by hand, with no bridge
#   br-vlan4000    the vSwitch's bridge; the host has an address of the public subnet 203.0.114.0/24 on it
#   br-out-61      a cluster's way-out bridge, with a node at 10.33.61.10
# The uplink's card is in the group (grouped), in it and then renamed (renamed), or in no group (ungrouped).
# With `rerouted` it is in the group, and the script prints one line instead: whether an answered flow of a node goes on
# by the vSwitch when a route there takes over its destination.
set -euo pipefail
rules=$1 group=$2 state=$3
uplink_mac=02:00:00:00:00:01
host=198.51.100.1
declare -A pid=()

for peer in internet neighbour second other byhand vswitch node; do
  unshare --net sleep infinity &
  pid[$peer]=$!
done
# await <what> <command...>: runs the command until it succeeds, for 10 seconds at most.
await() {
  local deadline=$((SECONDS + 10))
  until "${@:2}"; do
    ((SECONDS < deadline)) || {
      echo "firewall_traffic: after 10 seconds, $1" >&2; exit 1
    }
    sleep 0.05
  done
}
own_network() { [[ $(readlink "/proc/${pid[$1]}/ns/net") != "$(readlink /proc/self/ns/net)" ]]; }
for peer in "${!pid[@]}"; do await "$peer has no network namespace" own_network "$peer"; done
work=$(mktemp -d)
trap 'kill "${pid[@]}" $(jobs -p) 2>/dev/null; rm -rf -- "${work:?}"' EXIT

# on <peer> <command...>: runs it in the peer's namespace.
on() {
  nsenter --net="/proc/${pid[$1]}/ns/net" "${@:2}"
}

# cable <the host's interface> <peer> <the host's address> <the peer's address>: joins the two.
cable() {
  ip link add "$1" type veth peer name eth0 netns "${pid[$2]}"
  ip link set "$1" up
  [[ $3 == - ]] || ip addr add "$3" dev "$1"
  on "$2" ip addr add "$4" dev eth0
  on "$2" ip link set eth0 up
}

for peer in "${!pid[@]}"; do on "$peer" ip link set lo up; done
ip link set lo up

# The uplink's segment is a switch in the internet's namespace, which also carries the two VLANs.
ip link add enp0s4 address "$uplink_mac" type veth peer name port0 netns "${pid[internet]}"
on internet ip link add switch type bridge
on internet ip link set port0 master switch up
on internet ip link add port1 type veth peer name eth0 netns "${pid[neighbour]}"
on internet ip link set port1 master switch up
on internet ip link set switch up
on internet ip addr add 198.51.100.254/24 dev switch
on internet ip addr add 192.0.2.7/32 dev lo
on neighbour ip addr add 198.51.100.77/24 dev eth0
on neighbour ip link set eth0 up
ip link set enp0s4 up

# tagged <peer> <VLAN> <address>: the peer's end of a VLAN on the uplink's segment.
tagged() {
  on internet ip link add link switch name "tag$2" type vlan id "$2"
  on internet ip link set "tag$2" netns "${pid[$1]}"
  on "$1" ip addr add "$3" dev "tag$2"
  on "$1" ip link set "tag$2" up
  # A machine on the segment can send a frame for the host's address to the uplink's MAC.
  on "$1" ip route add "$host/32" dev "tag$2"
  on "$1" ip neigh replace "$host" lladdr "$uplink_mac" dev "tag$2" nud permanent
}
tagged byhand 100 198.18.1.2/24
tagged vswitch 4000 203.0.114.2/24
ip link add link enp0s4 name enp0s4.100 type vlan id 100
ip addr add 198.18.1.1/24 dev enp0s4.100
ip link add link enp0s4 name vlan4000 type vlan id 4000
ip link add br-vlan4000 address 02:00:00:00:00:aa type bridge
ip link set vlan4000 master br-vlan4000
ip addr add 203.0.114.1/24 dev br-vlan4000

cable enp0s9 second 203.0.113.1/24 203.0.113.2/24
cable other0 other 198.18.9.1/24 198.18.9.2/24
for peer in second:203.0.113.1 other:198.18.9.1; do on "${peer%%:*}" ip route add default via "${peer#*:}"; done
ip link add br-out-61 type bridge
cable tap0 node - 10.33.61.10/24
ip link set tap0 master br-out-61
ip addr add 10.33.61.1/24 dev br-out-61
on node ip route add default via 10.33.61.1

[[ $state == ungrouped ]] || ip link set enp0s4 group "$group"
uplink=enp0s4
if [[ $state == renamed ]]; then
  ip link set enp0s4 down
  ip link set enp0s4 name enp0s5
  uplink=enp0s5
fi
ip addr add "$host/24" dev "$uplink"
for device in "$uplink" enp0s4.100 vlan4000 br-vlan4000 br-out-61; do ip link set "$device" up; done
ip addr replace 198.18.1.1/24 dev enp0s4.100
ip route add default via 198.51.100.254
echo 1 >/proc/sys/net/ipv4/ip_forward
for filter in /proc/sys/net/ipv4/conf/*/rp_filter; do echo 0 >"$filter"; done
nft -f "$rules"

# rerouted: a node's flow to 192.0.2.7 is answered over the uplink, then the vSwitch gets a more specific route to it.
if [[ $state == rerouted ]]; then
  on vswitch ip addr add 192.0.2.7/32 dev lo
  # Without NAT, a peer needs a way back to the node to accept its packets.
  on internet ip route add 10.33.61.0/24 via "$host"
  on vswitch ip route add 10.33.61.0/24 via 203.0.114.1
  answer='
import socket, sys
server = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
server.bind(("192.0.2.7", 9))
print("ready", file=open(sys.argv[1], "a"), flush=True)
while True:
    data, client = server.recvfrom(99)
    print(data.decode(), file=open(sys.argv[1], "a"), flush=True)
    server.sendto(data, client)
'
  for peer in internet vswitch; do
    on "$peer" python3 -I -c "$answer" "$work/$peer" &
    await "$peer does not listen on UDP port 9" test -s "$work/$peer"
  done
  on node python3 -I -c '
import socket, sys, time
flow = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
flow.settimeout(3)
flow.connect(("192.0.2.7", 9))
for _ in range(2):
    flow.send(b"before")
    flow.recv(99)
open(sys.argv[1] + "/answered", "w").write("yes")
if sys.stdin.readline() != "moved\n":
    sys.exit("firewall_traffic: the route to the vSwitch was not added")
for _ in range(4):
    flow.send(b"after")
    time.sleep(0.2)
' "$work" < <(
    await "the node's flow is not answered over the uplink" test -s "$work/answered"
    ip route add 192.0.2.7/32 via 203.0.114.2 && echo moved
  )
  [[ $(grep -c before "$work/internet") == 2 ]] || {
    echo "firewall_traffic: the flow did not start on the uplink" >&2; exit 1
  }
  if grep -q after "$work/vswitch"; then moved=open; else moved=closed; fi
  echo "a node's answered flow, once its route is by the vSwitch: $moved"
  exit
fi

serve='
import socket, sys, threading
def serve(port):
    server = socket.create_server(("0.0.0.0", port))
    while True:
        connection, client = server.accept()
        connection.sendall(client[0].encode())
        connection.close()
for port in sys.argv[1:]:
    threading.Thread(target=serve, args=(int(port),)).start()
'
python3 -I -c "$serve" 22 6443 50000 &
for peer in internet neighbour second other byhand vswitch; do on "$peer" python3 -I -c "$serve" 443 & done
on node python3 -I -c "$serve" 6443 &

# Every server listens before the first connection.
# listening <port> <command...>: something listens on that TCP port where the command runs.
listening() { grep -q ":$1 " <<<"$("${@:2}" ss -Hltn)"; }
for port in 22 6443 50000; do await "the host does not listen on port $port" listening "$port" env; done
for peer in internet neighbour second other byhand vswitch; do
  await "$peer does not listen on port 443" listening 443 on "$peer"
done
await "the node does not listen on port 6443" listening 6443 on node

connect='
import socket, sys
try:
    connection = socket.create_connection((sys.argv[1], int(sys.argv[2])), 3)
    client = connection.recv(99).decode()
    print("open, seen as " + client if len(sys.argv) > 3 else "open")
except OSError:
    print("closed")
'
count=0
# try <what> <command...>: connects in the background; the results are printed in this order.
try() {
  count=$((count + 1))
  {
    printf '%s: ' "$1"
    "${@:2}"
  } >"$work/$(printf '%02d' "$count")" &
  tries+=("$!")
}
tries=()
for port in 22 6443 50000; do try "internet to the host, $port" on internet python3 -I -c "$connect" "$host" "$port"; done
try "second card to the host, 6443" on second python3 -I -c "$connect" "$host" 6443
try "unknown interface to the host, 6443" on other python3 -I -c "$connect" "$host" 6443
try "VLAN added by hand to the host, 6443" on byhand python3 -I -c "$connect" "$host" 6443
try "vSwitch to the host, 6443" on vswitch python3 -I -c "$connect" "$host" 6443
try "node to the host, 6443" on node python3 -I -c "$connect" "$host" 6443
try "node to the internet" on node python3 -I -c "$connect" 192.0.2.7 443 seen
try "node to a server in the host's subnet" on node python3 -I -c "$connect" 198.51.100.77 443
try "node out of a second card" on node python3 -I -c "$connect" 203.0.113.2 443
try "node out of an unknown interface" on node python3 -I -c "$connect" 198.18.9.2 443
try "node out of a VLAN added by hand" on node python3 -I -c "$connect" 198.18.1.2 443
try "node to a public subnet on the vSwitch" on node python3 -I -c "$connect" 203.0.114.2 443
try "host to a node, 6443" python3 -I -c "$connect" 10.33.61.10 6443
wait "${tries[@]}"
cat "$work"/*
