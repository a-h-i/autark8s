#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for the alloy role, run by Ansible on this machine: its guard, which stops before any change, its config, and
# its restart for a trust store newer than Alloy.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  ANSIBLE_PYTHON_INTERPRETER=$(command -v python3)
  export ANSIBLE_CONFIG=$BATS_TEST_TMPDIR/ansible.cfg ANSIBLE_LOCAL_TEMP=$BATS_TEST_TMPDIR/tmp ANSIBLE_PYTHON_INTERPRETER
  export ANSIBLE_COLLECTIONS_PATH=$repo/ansible:$repo/ansible/collections
  : >"$ANSIBLE_CONFIG"
  cat >"$BATS_TEST_TMPDIR/play.yml" <<'PLAY'
- name: Alloy
  hosts: localhost
  gather_facts: false
  roles:
    - autark8s.host.alloy
PLAY
}

@test "the alloy role refuses a host without the ingest password, before any change" {
  run ansible-playbook -i localhost, -c local "$BATS_TEST_TMPDIR/play.yml" -e alloy_ingest_url_unencrypted=https://ingest.example.com
  [ "$status" -ne 0 ]
  [[ "$output" == *"alloy_ingest_password isn't set"* ]]
  [[ "$output" == *"group_vars/hosts.sops.yaml"* ]]
  [[ "$output" != *"Add Grafana's RPM repository"* ]]
}

@test "the alloy role refuses a host without the ingest address, before any change" {
  run ansible-playbook -i localhost, -c local "$BATS_TEST_TMPDIR/play.yml" -e alloy_ingest_password=placeholder
  [ "$status" -ne 0 ]
  [[ "$output" == *"alloy_ingest_url_unencrypted or alloy_ingest_password isn't set"* ]]
  [[ "$output" != *"Add Grafana's RPM repository"* ]]
}

# render_config [extra vars]: renders the role's config into $BATS_TEST_TMPDIR/config.alloy.
render_config() {
  cat >"$BATS_TEST_TMPDIR/render.yml" <<'PLAY'
- name: Render
  hosts: localhost
  gather_facts: false
  tasks:
    - name: Load the role's defaults
      ansible.builtin.include_vars: "{{ repo }}/ansible/ansible_collections/autark8s/host/roles/alloy/defaults/main.yml"
    - name: Render the config
      ansible.builtin.template:
        src: "{{ repo }}/ansible/ansible_collections/autark8s/host/roles/alloy/templates/config.alloy.j2"
        dest: "{{ out }}"
        mode: "0600"
PLAY
  run ansible-playbook -i localhost, -c local "$BATS_TEST_TMPDIR/render.yml" -e "repo=$repo" -e "out=$BATS_TEST_TMPDIR/config.alloy" \
    -e alloy_ingest_url_unencrypted=https://ingest.example.com "$@"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}

@test "the alloy role's config is valid Alloy" {
  render_config
  run alloy validate "$BATS_TEST_TMPDIR/config.alloy"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  grep -q 'url = "https://ingest.example.com/mimir/api/v1/push"' "$BATS_TEST_TMPDIR/config.alloy"
}

@test "a host that runs a control plane scrapes its API proxy on localhost, and valid Alloy; one without does not" {
  render_config -e '{"clusters": [{"name": "c1", "controlplanes": [{"name": "c1-cp-1", "out_ip": "10.33.1.10"}]}]}'
  grep -q '"__address__" = "127.0.0.1:8405"' "$BATS_TEST_TMPDIR/config.alloy"
  run alloy validate "$BATS_TEST_TMPDIR/config.alloy"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  render_config -e '{"clusters": [{"name": "c1", "controlplanes": []}]}'
  if grep -q 8405 "$BATS_TEST_TMPDIR/config.alloy"; then
    echo "a host with no control plane runs no API proxy to scrape"
    return 1
  fi
}

# restart_check <ActiveState> <start, in seconds from the epoch, or "">: runs the role's trust store tasks against a
# bundle last changed at $changed, with a systemctl on PATH that shows Alloy so and records each restart in
# $BATS_TEST_TMPDIR/restarts.
restart_check() {
  local started=""
  [[ -z $2 ]] || started=$(python3 -c 'import sys, time; print(time.strftime("%a %Y-%m-%d %H:%M:%S.000000 UTC", time.gmtime(int(sys.argv[1]))))' "$2")
  mkdir -p "$BATS_TEST_TMPDIR/bin"
  cat >"$BATS_TEST_TMPDIR/bin/systemctl" <<STUB
#!/bin/sh
case "\$*" in
  *restart*) echo "\$*" >>$BATS_TEST_TMPDIR/restarts ;;
  show*) printf 'Id=alloy.service\nLoadState=loaded\nActiveState=%s\nSubState=running\nExecMainStartTimestamp=%s\n' '$1' '$started' ;;
esac
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/systemctl"
  touch "$BATS_TEST_TMPDIR/bundle.pem"
  python3 -c 'import os, sys; os.utime(sys.argv[1], (int(sys.argv[2]),) * 2)' "$BATS_TEST_TMPDIR/bundle.pem" "$changed"
  cat >"$BATS_TEST_TMPDIR/trust.yml" <<'PLAY'
- name: Trust store
  hosts: localhost
  gather_facts: false
  tasks:
    - name: The role's trust store tasks
      ansible.builtin.import_tasks: "{{ repo }}/ansible/ansible_collections/autark8s/host/roles/alloy/tasks/trust_store.yml"
PLAY
  PATH=$BATS_TEST_TMPDIR/bin:$PATH run ansible-playbook -i localhost, -c local "$BATS_TEST_TMPDIR/trust.yml" -e "repo=$repo" \
    -e "alloy_trust_bundle=$BATS_TEST_TMPDIR/bundle.pem"
  [ "$status" -eq 0 ] || {
    echo "$output"
    return 1
  }
}

@test "the alloy role restarts an Alloy that started before the trust store last changed" {
  changed=$(date +%s)
  restart_check active $((changed - 60))
  [ "$(cat "$BATS_TEST_TMPDIR/restarts")" = "restart alloy" ]
}

@test "the alloy role leaves an Alloy that started after the trust store last changed" {
  changed=$(date +%s)
  restart_check active $((changed + 60))
  [ ! -e "$BATS_TEST_TMPDIR/restarts" ]
}

@test "the alloy role restarts an Alloy that started in the same instant as the trust store's last change" {
  changed=$(date +%s)
  restart_check active "$changed"
  [ "$(cat "$BATS_TEST_TMPDIR/restarts")" = "restart alloy" ]
}

@test "the alloy role starts no Alloy that is not running" {
  changed=$(date +%s)
  restart_check inactive ""
  [ ! -e "$BATS_TEST_TMPDIR/restarts" ]
}
