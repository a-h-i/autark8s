#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Ansible inventory from topology/: every host file is a host in group `hosts`.
# Usage: topology.sh --list | --host <name>
#
# Each host gets ansible_host (its address), provider_id (its ID at its provider, or
# null), its storage block, hardware_drives (the by-id names of its hardware
# block's drives), uplink_mac (its uplink NIC's permanent MAC), and clusters:
# for each cluster that lists the host, its bridge, vlan (null in no vSwitch),
# mtu, api_hostname, controlplanes (each control plane on this host, as
# {name, out_ip}, by name) and api_peers (when this host runs one of its control
# planes: each other host that runs one, as {name, address}, by name), and
# resolvers_servers: [primary, secondary], the host file's `dns`, else
# `dns.default.host` of the root autark8s.yaml, else Quad9's.
# The rules are autark8s-tools/lib/lib.sh's.
set -euo pipefail
source "$(dirname -- "${BASH_SOURCE[0]}")/../../autark8s-tools/lib/lib.sh"

case ${1:-} in
  --host)
    echo '{}'; exit 0
    ;;
  --list) ;;
  *) die "usage: topology.sh --list | --host <name>" ;;
esac

root=$(project_root) || exit 1
topology=$root/topology
project=$root/autark8s.yaml

# resolvers <file> <path>: the [primary, secondary] JSON list at the yq path in the file,
# nothing when the file or the path is absent; a pair missing an address fails.
resolvers() {
  local pair
  [[ -f $1 ]] || return 0
  [[ $(yq "($2) == null" "$1") == false ]] || return 0
  pair=$(yq -o json -I0 "[($2).primary, ($2).secondary]" "$1")
  [[ $pair != *null* ]] || die "$2 needs a primary and a secondary: ${1#"$root"/}"
  echo "$pair"
}
default_resolvers=$(resolvers "$project" .dns.default.host)
[[ -n $default_resolvers ]] || default_resolvers='["9.9.9.9","149.112.112.112"]'

# Every host's address, by name.
declare -A address=()
for f in "$topology"/hosts/*.yaml; do
  [[ -e $f ]] || continue
  address[$(yq '.name' "$f")]=$(yq '.address // ""' "$f")
done

# What every host of a cluster shares, as the start of a JSON object; the
# control planes on each host, keyed "<cluster> <host>"; and the hosts that run them.
clusters=()
declare -A shared=() local_cps=() cp_hosts=()
for f in "$topology"/clusters/*.yaml; do
  [[ -e $f ]] || continue
  c=${f##*/}
  c=${c%.yaml}
  clusters+=("$c")
  vlan=$(cluster_vlan "$c")
  shared[$c]=$(printf '"name": "%s", "bridge": "%s", "vlan": %s, "mtu": %s, "api_hostname": %s' \
    "$c" "$(cluster_bridge "$c")" "${vlan:-null}" "$(node_mtu)" "$(yq -o json -I0 '.api_hostname // null' "$f")")
  cp_hosts[$c]=''
  while read -r cp; do
    h=$(N=$cp yq '.node_pools[].nodes | to_entries[] | select(.key == strenv(N)) | .value.host' "$f")
    local_cps["$c $h"]+="${local_cps["$c $h"]:+,}{\"name\": \"$cp\", \"out_ip\": \"$(node_out_ip "$c" "$cp")\"}"
    [[ " ${cp_hosts[$c]} " == *" $h "* ]] || cp_hosts[$c]+=" $h"
  done < <(controlplanes "$c")
done

# peers <cluster> <host>: the other hosts that run a control plane of the cluster, as JSON objects, by name.
peers() {
  local h list=()
  for h in $(tr ' ' '\n' <<<"${cp_hosts[$1]}" | sort); do
    [[ $h != "$2" ]] || continue
    [[ -n ${address[$h]:-} ]] || die "host $h runs a control plane of cluster $1 but has no address"
    list+=("{\"name\": \"$h\", \"address\": \"${address[$h]}\"}")
  done
  (
    IFS=,
    echo "${list[*]}"
  )
}

names=() vars=()
for f in "$topology"/hosts/*.yaml; do
  [[ -e $f ]] || continue
  host=$(yq '.name' "$f")
  entries=()
  for c in "${clusters[@]}"; do
    # any_c, not contains(): yq's contains() matches substrings.
    [[ $(H=$host yq '(.hosts // []) | any_c(. == strenv(H))' "$topology/clusters/$c.yaml") == true ]] || continue
    cps=${local_cps["$c $host"]:-}
    api_peers=''
    [[ -z $cps ]] || api_peers=$(peers "$c" "$host")
    entries+=("{${shared[$c]}, \"controlplanes\": [$cps], \"api_peers\": [$api_peers]}")
  done
  mac=$(yq '.hardware.uplink.mac // ""' "$f")
  ((${#entries[@]} == 0)) || [[ -n $mac ]] || die "host $host has clusters but no hardware.uplink.mac: ${f#"$root"/}"
  servers=$(resolvers "$f" .dns)
  names+=("\"$host\"")
  vars+=("\"$host\": {\"ansible_host\": $(yq -o json -I0 '.address' "$f"), \"provider_id\": $(yq -o json -I0 '.provider_id // null' "$f"), \"storage\": $(yq -o json -I0 '.storage // {}' "$f"), \"hardware_drives\": $(yq -o json -I0 '[(.hardware.drives // [])[].id]' "$f"), \"uplink_mac\": $(yq -o json -I0 '.hardware.uplink.mac // null' "$f"), \"resolvers_servers\": ${servers:-$default_resolvers}, \"clusters\": [$(
    IFS=,
    echo "${entries[*]}"
  )]}")
done

printf '{"hosts": {"hosts": [%s]}, "_meta": {"hostvars": {%s}}}\n' "$(
  IFS=,
  echo "${names[*]}"
)" "$(
  IFS=,
  echo "${vars[*]}"
)" \
  | yq -p json -o json
