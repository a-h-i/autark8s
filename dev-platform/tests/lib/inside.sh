# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Reads and enters a namespace's network, as dev-platform/README.md says. Sourced by a run script.
# shellcheck shell=bash

# holder <namespace>: the unit that holds a namespace's network.
holder() {
  echo "autark8s-dev-net-$1.service"
}

# inside <namespace> <command...>: runs a command in a namespace's network, as its user.
inside() {
  local pid
  pid=$(systemctl --user show --property MainPID --value "$(holder "$1")")
  [[ -n $pid && $pid != 0 ]] || {
    echo "namespace $1's network is not held" >&2
    return 1
  }
  shift
  nsenter --preserve-credentials --user="/proc/$pid/ns/user" --net="/proc/$pid/ns/net" -- "$@"
}

# inside_holds <namespace> <interface> <address>: whether an interface in a namespace's network holds an address.
inside_holds() {
  inside "$1" ip -brief address show dev "$2" | grep -F -- " $3 "
}

# link_of <namespace> [uid]: the name of the workstation's link to a namespace of this user, or of another.
link_of() {
  local alias
  for alias in /sys/class/net/a8s*/ifalias; do
    if [[ -r $alias && $(<"$alias") == "autark8s-dev link uid=${2:-$UID} namespace=$1 "* ]]; then
      basename "$(dirname "$alias")"
      return
    fi
  done
  return 1
}

# links_left: the links to this user's namespaces still on the workstation.
links_left() {
  local alias
  for alias in /sys/class/net/a8s*/ifalias; do
    if [[ -r $alias && $(<"$alias") == "autark8s-dev link uid=$UID "* ]]; then basename "$(dirname "$alias")"; fi
  done
}

# networks_left: the units that hold a namespace's network, and those of its way to the internet.
networks_left() {
  systemctl --user list-units --all --no-legend --plain 'autark8s-dev-net-*' 'autark8s-dev-internet-*' | awk '{ print $1 }'
}

# end_network <namespace>: ends what holds a namespace's network, with SIGKILL, and waits until its link went with it.
end_network() {
  local deadline=$((SECONDS + 20))
  systemctl --user kill --signal=KILL "$(holder "$1")" || return 1
  while link_of "$1" >/dev/null; do
    ((SECONDS < deadline)) || return 1
    sleep 0.2
  done
}

# link_table: the network daemon's table of rules, as `nft list tables` prints it.
link_table='table inet autark8s_dev_links'

# link_tables: the tables of rules of the dev platform on the workstation.
link_tables() { sudo nft list tables | grep autark8s; }

# only_links <namespace...>: whether the workstation has one link for each of these namespaces and the daemon's one table
# of rules, and no other interface or table of the dev platform's.
only_links() {
  local links namespace
  links=$(links_left | sort)
  echo "links: $(paste -sd' ' <<<"$links")"
  [[ $links == "$(for namespace in "$@"; do link_of "$namespace"; done | sort)" ]] || return 1
  [[ $(grep -c . <<<"$links") == "$#" ]] || return 1
  [[ $(link_tables) == "$link_table" ]] || return 1
  ! ip -brief link show type bridge | grep '^a8s'
}

# reaches_none <command...>: serves a TCP port and a UDP port on every address of the workstation, and fails when a
# namespace's server reaches either at any of them. The command runs a script on the server. It first holds that the
# workstation reaches the ports itself, so that a silent server proves something.
reaches_none() {
  local port=18099 address addresses log listener status=0
  log=$(mktemp) || return 1
  python3 -c 'import selectors, socket, sys
port, waiting = int(sys.argv[1]), selectors.DefaultSelector()
for kind in (socket.SOCK_STREAM, socket.SOCK_DGRAM):
    s = socket.socket(socket.AF_INET, kind)
    s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    s.bind(("0.0.0.0", port))
    if kind == socket.SOCK_STREAM:
        s.listen()
    waiting.register(s, selectors.EVENT_READ, kind)
print("ready", flush=True)
while True:
    for key, _ in waiting.select():
        if key.data == socket.SOCK_STREAM:
            c, peer = key.fileobj.accept()
            print("tcp", peer[0], flush=True)
            c.close()
        else:
            data, peer = key.fileobj.recvfrom(64)
            print("udp", data.decode().strip(), peer[0], flush=True)' "$port" >"$log" &
  listener=$!
  until grep -q ready "$log"; do sleep 0.1; done
  addresses=$(ip -json -4 address | jq -r '.[].addr_info[].local' | grep -v '^127\.')
  timeout 3 bash -c "</dev/tcp/127.0.0.1/$port && echo control >/dev/udp/127.0.0.1/$port"
  sleep 0.5
  grep -q '^tcp' "$log" && grep -q '^udp control' "$log" || status=1
  [[ $status == 0 ]] || echo "the workstation does not reach its own ports"
  for address in $addresses; do
    echo "trying $address"
    "$@" "timeout 2 bash -c 'echo server >/dev/udp/$address/$port' 2>/dev/null; timeout 3 bash -c '</dev/tcp/$address/$port' 2>/dev/null; true" || status=1
  done
  sleep 0.5
  kill "$listener"
  wait "$listener" 2>/dev/null
  echo "what the ports took: $(paste -sd';' "$log")"
  [[ $(grep -c . "$log") == 3 ]] || status=1
  rm -f "$log"
  return $status
}
