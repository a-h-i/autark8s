# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Loaded by the tests that run Talos control planes and the hosts' API proxy in rootless podman
# (`load talos_containers`). They set $repo, $project, $runtime, $name, $api and $net.
# shellcheck disable=SC2154

proxy_image=docker.io/library/haproxy:3.2-alpine@sha256:b0277d2d1dd31051fc74fe5f81b3ed1c9df10046b43a5ec3cf7eb3ce1e7a7d62

# talos_image: builds the image of images/talos-test-node unless it is there, and sets $talos_image to its name.
talos_image() {
  local folder=$repo/images/talos-test-node version hash
  version=$(yq -er .talos_version "$project/topology/clusters/small.yaml") || return
  grep -q "^FROM ghcr.io/siderolabs/talos:$version@sha256:" "$folder/Containerfile" || {
    echo "the fixture runs Talos $version: pin that version's image in $folder/Containerfile"; return 1
  }
  hash=$(cat "$folder/Containerfile" "$folder/runc.go" "$repo/mise.lock" | sha256sum) || return
  talos_image=localhost/autark8s-talos-test-node:${hash:0:12}
  ! podman image exists "$talos_image" || return 0
  podman build -q -t "$talos_image" -f "$folder/Containerfile" "$repo" >/dev/null
}

# start_proxy: the hosts' API proxy, and a hosts file in which the cluster's API name is it.
start_proxy() {
  local slice=()
  [ -z "$("$repo/scripts/test-slice" --container podman)" ] || slice=(--cgroup-parent "${AUTARK8S_TEST_SLICE-autark8s_tests.slice}")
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
  podman run -d --rm --timeout "${containers_timeout:-300}" --name "$name-proxy" --user root --network "$name" --ip "$net.2" "${slice[@]}" \
    -v "$BATS_TEST_TMPDIR/haproxy.cfg:/usr/local/etc/haproxy/haproxy.cfg:ro,Z" "$proxy_image" >/dev/null || return
  printf '127.0.0.1 localhost\n%s %s\n' "$net.2" "$api" >hosts
}

# there <command>: runs it in the project, in the containers' network, where the API's name is the proxy.
there() {
  podman unshare --rootless-netns env XDG_RUNTIME_DIR="$runtime" \
    bash -c 'mount --bind "$1" /etc/hosts && cd "$2" && shift 2 && exec "$@"' - "$BATS_TEST_TMPDIR/hosts" "$project" "$@"
}
