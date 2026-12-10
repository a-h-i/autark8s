#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-talosconfig.
# The talosconfig tests mint certificates from a throwaway bundle and age key.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  [[ $(findmnt -no FSTYPE --target /dev/shm 2>/dev/null) == tmpfs ]] || skip "/dev/shm is not tmpfs"
  shm_dir=$(mktemp -d /dev/shm/autark8s-test.XXXXXX)
  export XDG_RUNTIME_DIR=$shm_dir
}

teardown() {
  [[ -z ${shm_dir:-} ]] || rm -rf -- "$shm_dir"
}

# throwaway_cluster: a fixture repo with cluster t and a fresh secrets bundle,
# encrypted to an age key made here, which SOPS_AGE_KEY_FILE names.
throwaway_cluster() {
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx/topology/clusters" "$fx/talos/t"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && export HOME=$BATS_TEST_TMPDIR && cd "$fx" || return
  cat >"$fx/topology/clusters/t.yaml" <<EOF
name: t
id: 7
talos_version: v1.14.4
api_hostname: api.t.example
node_pools:
  controlplane:
    role: controlplane
    nodes:
      t-cp-1: { ip_last_octet: 10 }
EOF
  age-keygen -o "$BATS_TEST_TMPDIR/age.key" 2>/dev/null
  export SOPS_AGE_KEY_FILE=$BATS_TEST_TMPDIR/age.key
  printf 'creation_rules:\n  - age: %s\n' "$(age-keygen -y "$SOPS_AGE_KEY_FILE")" >"$BATS_TEST_TMPDIR/sops.yaml"
  talosctl gen secrets --talos-version v1.14 -o "$BATS_TEST_TMPDIR/bundle.yaml" >/dev/null
  sops --config "$BATS_TEST_TMPDIR/sops.yaml" -e "$BATS_TEST_TMPDIR/bundle.yaml" >"$fx/talos/t/secrets.sops.yaml"
}

# cert_of <talosconfig>: print the client certificate (PEM) of the t context.
cert_of() {
  yq '.contexts.t.crt' "$1" | base64 --decode
}

# mode_of <path>: the permission bits in octal, such as 600 (GNU stat, else BSD stat).
mode_of() {
  stat -c %a "$1" 2>/dev/null || stat -f %Lp "$1"
}

# epoch_of <date>: seconds since the epoch of a date as openssl prints it, such as
# "Nov 23 21:05:09 2026 GMT" (GNU date, else BSD date).
epoch_of() {
  date -d "$1" +%s 2>/dev/null || LC_ALL=C date -j -f '%b %e %T %Y %Z' "$1" +%s
}

# A fixture repo with the scripts, .sops.yaml and topology.
fixture_repo() {
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx"
  cp -R "$repo/topology" "$fx/"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && export HOME=$BATS_TEST_TMPDIR && cd "$fx" || return
  cp "$repo/.sops.yaml" "$fx/.sops.yaml"
}

@test "the certificate expires within the requested hours" {
  throwaway_cluster
  run "$repo/autark8s-tools/bin/autark8s-talosconfig" t --hours 1
  [ "$status" -eq 0 ]
  end=$(cert_of "$output" | openssl x509 -noout -enddate | cut -d= -f2)
  left=$(($(epoch_of "$end") - $(date +%s)))
  [ "$left" -le 3660 ]
  [ "$left" -gt 0 ]
}

@test "the certificate carries the requested role" {
  throwaway_cluster
  run "$repo/autark8s-tools/bin/autark8s-talosconfig" t --role os:operator
  [ "$status" -eq 0 ]
  subject=$(cert_of "$output" | openssl x509 -noout -subject -nameopt sep_multiline)
  [[ "$subject" == *"O=os:operator"* ]]
}

@test "the certificate chains to the cluster OS CA" {
  throwaway_cluster
  run "$repo/autark8s-tools/bin/autark8s-talosconfig" t
  [ "$status" -eq 0 ]
  cert_of "$output" >"$BATS_TEST_TMPDIR/client.crt"
  yq '.certs.os.crt' "$BATS_TEST_TMPDIR/bundle.yaml" | base64 --decode >"$BATS_TEST_TMPDIR/os.crt"
  run openssl verify -CAfile "$BATS_TEST_TMPDIR/os.crt" "$BATS_TEST_TMPDIR/client.crt"
  [ "$status" -eq 0 ]
  [[ "$output" == *": OK" ]]
}

@test "only talosconfig remains in the runtime dir" {
  throwaway_cluster
  run "$repo/autark8s-tools/bin/autark8s-talosconfig" t
  [ "$status" -eq 0 ]
  [ "$output" = "$shm_dir/autark8s/t/talosconfig" ]
  [ "$(ls -A "$shm_dir/autark8s/t")" = "talosconfig" ]
  [ "$(mode_of "$shm_dir/autark8s/t/talosconfig")" = 600 ]
  [ "$(mode_of "$shm_dir/autark8s/t")" = 700 ]
}

@test "--print-client-json prints three base64 PEM fields" {
  throwaway_cluster
  run "$repo/autark8s-tools/bin/autark8s-talosconfig" t --print-client-json
  [ "$status" -eq 0 ]
  for field in ca_certificate client_certificate client_key; do
    value=$(yq -p json ".$field" <<<"$output")
    [[ $(base64 --decode <<<"$value" | head -1) == "-----BEGIN "* ]] || {
      echo "bad $field"; return 1
    }
  done
  [ ! -e "$shm_dir/autark8s/t/talosconfig" ]
}
