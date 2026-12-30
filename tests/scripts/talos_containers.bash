# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Loaded by the tests that run Talos control planes and the hosts' API proxy in rootless podman
# (`load talos_containers`). They set $repo, $project, $runtime, $name and $api.
# shellcheck disable=SC2154

# HAProxy's minor version is AlmaLinux 10's, which the hosts run.
proxy_image=docker.io/library/haproxy:3.0-alpine@sha256:eec148bb95375dd4cc6392b0a6fa29923cbe176a617edbeda95aa65cf4886042

# talos_image: builds the image of images/talos-test-node unless it is there, and sets $talos_image to its name.
talos_image() {
  local folder=$repo/images/talos-test-node version hash
  version=$(yq -er .talos_version "$project/topology/clusters/small.yaml") || return
  grep -q "^FROM ghcr.io/siderolabs/talos:$version@sha256:" "$folder/Containerfile" || {
    echo "the fixture runs Talos $version: pin that version's image in $folder/Containerfile"; return 1
  }
  hash=$(cat "$folder/Containerfile" "$folder/runc.go" "$repo/images/go/mise.toml" "$repo/images/go/mise.lock" | sha256sum) || return
  talos_image=localhost/autark8s-talos-test-node:${hash:0:12}
  ! podman image exists "$talos_image" || return 0
  podman build -q -t "$talos_image" -f "$folder/Containerfile" "$repo" >/dev/null
}

# new_network [podman network create flags]: makes the cluster's node network on the first free 10.32.<id>.0/24, gives the
# project that id and its two other control planes, and sets $net to the network's first three octets.
new_network() {
  local id
  for id in {1..99}; do
    ! podman network create "$@" --subnet "10.32.$id.0/24" "$name" >/dev/null 2>&1 || break
  done
  podman network exists "$name" || {
    echo "no free node network"; return 1
  }
  net=10.32.$id
  id=$id yq -i '.id = env(id) |
    .node_pools.controlplane.nodes.small-cp-2 = (.node_pools.controlplane.nodes.small-cp-1 * {"ip_last_octet": 12}) |
    .node_pools.controlplane.nodes.small-cp-3 = (.node_pools.controlplane.nodes.small-cp-1 * {"ip_last_octet": 13})' \
    "$project/topology/clusters/small.yaml"
}

# start_container <podman run arguments>: starts one on the cluster's network, in the tests' slice. --timeout and --rm
# remove the containers of a run that was killed before its teardown. Its log stays out of the journal, which shows an
# emergency, such as HAProxy's "no server available", on every terminal of the machine.
start_container() {
  local slice=()
  [ -z "$("$repo/scripts/test-slice" --container podman)" ] || slice=(--cgroup-parent "${AUTARK8S_TEST_SLICE-autark8s_tests.slice}")
  podman run -d --rm --log-driver k8s-file --timeout "${containers_timeout:-300}" --network "$name" "${slice[@]}" "$@" >/dev/null
}

# start_node <node> <last octet> <machine config> [podman run flags]: a Talos node, in the container $name-<node>.
start_node() {
  local node=$1 octet=$2 config=$3
  shift 3
  USERDATA=$(base64 -w0 "$config") start_container --name "$name-$node" --hostname "$node" --ip "$net.$octet" "$@" \
    --cap-add all --read-only --security-opt seccomp=unconfined --security-opt unmask=all --security-opt label=disable \
    --tmpfs /run --tmpfs /system --tmpfs /tmp -v /system/state -v /var -v /etc/cni -v /etc/kubernetes \
    -v /usr/libexec/kubernetes -v /opt -e PLATFORM=container -e USERDATA "$talos_image"
}

# start_proxy: the hosts' API proxy, and a hosts file in which the cluster's API name is it.
start_proxy() {
  cat >render.yml <<PLAY
- hosts: localhost
  gather_facts: false
  vars:
    ansible_host: $net.2
    api_proxy_clusters: [{name: small, api_hostname: $api, api_peers: [], controlplanes: [
      {name: small-cp-1, out_ip: $net.10}, {name: small-cp-2, out_ip: $net.12}, {name: small-cp-3, out_ip: $net.13}]}]
  tasks:
    - ansible.builtin.template:
        src: $repo/ansible/ansible_collections/autark8s/host/roles/api_proxy/templates/haproxy.cfg.j2
        dest: $BATS_TEST_TMPDIR/haproxy.cfg
        mode: "0644"
PLAY
  : >ansible.cfg
  ANSIBLE_CONFIG=$BATS_TEST_TMPDIR/ansible.cfg ANSIBLE_LOCAL_TEMP=$BATS_TEST_TMPDIR/ansible \
    ansible-playbook -i localhost, -c local render.yml || return
  start_container --name "$name-proxy" --user root --ip "$net.2" \
    -v "$BATS_TEST_TMPDIR/haproxy.cfg:/usr/local/etc/haproxy/haproxy.cfg:ro,Z" "$proxy_image" || return
  printf '127.0.0.1 localhost\n%s %s\n' "$net.2" "$api" >hosts
}

# there <command>: runs it in the project, in the containers' network, where the API's name is the proxy.
there() {
  podman unshare --rootless-netns env XDG_RUNTIME_DIR="$runtime" \
    bash -c 'mount --bind "$1" /etc/hosts && cd "$2" && shift 2 && exec "$@"' - "$BATS_TEST_TMPDIR/hosts" "$project" "$@"
}
