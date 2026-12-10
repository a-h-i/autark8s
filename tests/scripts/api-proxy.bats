#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the api_proxy role's HAProxy config, rendered by Ansible on this machine from the
# inventory's clusters for one host: one cluster, two clusters that share the host, a cluster
# whose control planes run on two hosts, and a host with no control plane. With a haproxy
# binary on PATH, haproxy -c checks each rendered config.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  out=$BATS_TEST_TMPDIR/haproxy.cfg
  ANSIBLE_PYTHON_INTERPRETER=$(command -v python3)
  export ANSIBLE_CONFIG=$BATS_TEST_TMPDIR/ansible.cfg ANSIBLE_LOCAL_TEMP=$BATS_TEST_TMPDIR/tmp ANSIBLE_PYTHON_INTERPRETER
  export ANSIBLE_COLLECTIONS_PATH=$repo/ansible:$repo/ansible/collections
  : >"$ANSIBLE_CONFIG"
  cat >"$BATS_TEST_TMPDIR/render.yml" <<'PLAY'
- name: Render
  hosts: localhost
  gather_facts: false
  tasks:
    - name: Load the role's defaults
      ansible.builtin.include_vars: "{{ repo }}/ansible/ansible_collections/autark8s/host/roles/api_proxy/defaults/main.yml"
    - name: Say which clusters the proxy serves
      ansible.builtin.copy:
        content: "{{ api_proxy_clusters | map(attribute='name') | join(' ') }}"
        dest: "{{ out }}.clusters"
        mode: "0600"
    - name: Render the config
      ansible.builtin.template:
        src: "{{ repo }}/ansible/ansible_collections/autark8s/host/roles/api_proxy/templates/haproxy.cfg.j2"
        dest: "{{ out }}"
        mode: "0600"
      when: api_proxy_clusters | length > 0
PLAY
}

# cluster <name> <control planes as name=address,...> <peers as name=address,...>: one inventory cluster entry.
cluster() {
  local cps=() peers=() x
  for x in ${2//,/ }; do cps+=("{\"name\": \"${x%%=*}\", \"out_ip\": \"${x#*=}\"}"); done
  for x in ${3//,/ }; do peers+=("{\"name\": \"${x%%=*}\", \"address\": \"${x#*=}\"}"); done
  printf '{"name": "%s", "bridge": "br-x", "vlan": null, "mtu": 1400, "api_hostname": "k8s.%s.example.com", "controlplanes": [%s], "api_peers": [%s]}' \
    "$1" "$1" "$(
      IFS=,
      echo "${cps[*]}"
    )" "$(
      IFS=,
      echo "${peers[*]}"
    )"
}

# render <host address> <cluster entry>...: renders the config for a host with those clusters into $out.
render() {
  local address=$1
  shift
  printf '{"ansible_host": "%s", "clusters": [%s]}\n' "$address" "$(
    IFS=,
    echo "$*"
  )" >"$BATS_TEST_TMPDIR/vars.json"
  rm -f "$out"
  run ansible-playbook -i localhost, -c local "$BATS_TEST_TMPDIR/render.yml" -e "repo=$repo" -e "out=$out" -e "@$BATS_TEST_TMPDIR/vars.json"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

# section <header>: the lines of one section of the rendered config, without blank lines.
section() { awk -v h="$1" '$0 == h { on = 1; next } /^[^ ]/ { on = 0 } on && NF' "$out"; }

# valid: haproxy -c accepts the rendered config, when there is a haproxy binary.
valid() {
  command -v haproxy >/dev/null || return 0
  run haproxy -c -f "$out"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

@test "one cluster on one host: both API ports route its name to its control plane, with no backup" {
  render 192.0.2.1 "$(cluster c1 c1-cp-1=10.33.1.10)"
  [ "$(section 'frontend kubernetes')" = "$(
    cat <<'CFG'
  bind 192.0.2.1:6443
  option tcplog
  tcp-request inspect-delay 5s
  tcp-request content accept if { req.ssl_hello_type 1 }
  use_backend kubernetes_c1 if { req.ssl_sni -i k8s.c1.example.com }
CFG
  )" ]
  [ "$(section 'backend kubernetes_c1')" = "$(
    cat <<'CFG'
  option httpchk GET /readyz
  server c1-cp-1 10.33.1.10:6443 check check-ssl verify none
CFG
  )" ]
  [ "$(section 'frontend talos' | grep -c '^  bind 192.0.2.1:50000$')" = 1 ]
  [ "$(section 'backend talos_c1')" = "  server c1-cp-1 10.33.1.10:50000 check" ]
  if grep -E -q 'backup|_here|src ' "$out"; then
    echo "a cluster on one host has no backup and no rule by source"
    return 1
  fi
  valid
}

@test "two clusters that share a host: each name goes to its own cluster's control planes" {
  render 192.0.2.1 "$(cluster c1 c1-cp-1=10.33.1.10)" "$(cluster c2 c2-cp-1=10.33.2.10,c2-cp-2=10.33.2.11)"
  for api in kubernetes talos; do
    section "frontend $api" | grep -qx "  use_backend ${api}_c1 if { req.ssl_sni -i k8s.c1.example.com }"
    section "frontend $api" | grep -qx "  use_backend ${api}_c2 if { req.ssl_sni -i k8s.c2.example.com }"
  done
  [ "$(section 'backend talos_c2')" = "$(printf '  server c2-cp-1 10.33.2.10:50000 check\n  server c2-cp-2 10.33.2.11:50000 check')" ]
  [ "$(section 'backend kubernetes_c1' | grep -c '^  server ')" = 1 ]
  valid
}

@test "a connection with no known name has no backend, so it is closed" {
  render 192.0.2.1 "$(cluster c1 c1-cp-1=10.33.1.10)"
  if grep -E -q 'default_backend|use_backend [^ ]+$' "$out"; then
    echo "every use_backend needs the cluster's name"
    return 1
  fi
}

@test "a cluster on two hosts: each host's config lists the other as backup, and never for a connection from it" {
  render 192.0.2.1 "$(cluster c1 c1-cp-1=10.33.1.10 b=192.0.2.2)"
  [ "$(section 'frontend kubernetes' | grep use_backend)" = "$(
    cat <<'CFG'
  use_backend kubernetes_c1_here if { req.ssl_sni -i k8s.c1.example.com } { src 192.0.2.2 }
  use_backend kubernetes_c1 if { req.ssl_sni -i k8s.c1.example.com }
CFG
  )" ]
  [ "$(section 'backend kubernetes_c1')" = "$(
    cat <<'CFG'
  option httpchk GET /readyz
  server c1-cp-1 10.33.1.10:6443 check check-ssl verify none
  server b 192.0.2.2:6443 backup check check-ssl verify none check-sni k8s.c1.example.com
CFG
  )" ]
  [ "$(section 'backend kubernetes_c1_here')" = "  server c1-cp-1 10.33.1.10:6443 track kubernetes_c1/c1-cp-1" ]
  [ "$(section 'backend talos_c1')" = "$(printf '  server c1-cp-1 10.33.1.10:50000 check\n  server b 192.0.2.2:50000 backup check')" ]
  [ "$(section 'backend talos_c1_here')" = "  server c1-cp-1 10.33.1.10:50000 track talos_c1/c1-cp-1" ]
  valid

  render 192.0.2.2 "$(cluster c1 c1-cp-2=10.33.1.11 a=192.0.2.1)"
  section 'frontend talos' | grep -qx '  use_backend talos_c1_here if { req.ssl_sni -i k8s.c1.example.com } { src 192.0.2.1 }'
  section 'backend talos_c1' | grep -qx '  server a 192.0.2.1:50000 backup check'
  valid
}

@test "the metrics listen on localhost only" {
  render 192.0.2.1 "$(cluster c1 c1-cp-1=10.33.1.10)"
  [ "$(grep -c '^  bind ' "$out")" = 3 ]
  section 'frontend metrics' | grep -qx '  bind 127.0.0.1:8405'
}

@test "a host with no control plane gets no proxy" {
  render 192.0.2.3 "$(cluster c1 '' a=192.0.2.1)" "$(cluster c2 '')"
  [ "$(<"$out.clusters")" = "" ]
  [ ! -e "$out" ]
}
