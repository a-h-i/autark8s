#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-kubeconfig --oidc, which uses no secret.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  fx=$BATS_TEST_TMPDIR/repo
  mkdir -p "$fx/talos/t" "$fx/topology/clusters" "$BATS_TEST_TMPDIR/bin"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && export HOME=$BATS_TEST_TMPDIR && cd "$fx"
  cp "$repo/fixture-projects/forgejo/.sops.yaml" "$fx/.sops.yaml"
  printf 'issuer_url: https://issuer.example.com/realm\nclient_id: clusters\n' >"$fx/talos/oidc.yaml"
  talosctl gen secrets --talos-version v1.14 -o "$BATS_TEST_TMPDIR/bundle.yaml" >/dev/null
  yq '.certs.k8s.crt' "$BATS_TEST_TMPDIR/bundle.yaml" | base64 --decode >"$fx/talos/t/kubernetes-ca.crt"
  topology api.t.example
  export XDG_CONFIG_HOME=$BATS_TEST_TMPDIR/config
}

# topology <api_hostname>: a cluster t with two control planes.
topology() {
  cat >"$fx/topology/clusters/t.yaml" <<EOF
name: t
id: 7
talos_version: v1.14.4
api_hostname: $1
node_pools:
  controlplane:
    role: controlplane
    nodes:
      t-cp-2: { ip_last_octet: 11 }
      t-cp-1: { ip_last_octet: 10 }
EOF
}

# oidc_kubeconfig: run kubeconfig --oidc t and set $kc to the file it exports.
oidc_kubeconfig() {
  run "$repo/autark8s-tools/bin/autark8s-kubeconfig" t --oidc
  [ "$status" -eq 0 ]
  kc=$(eval "$output" && printf '%s' "$KUBECONFIG")
  [ -f "$kc" ]
}

@test "kubeconfig --oidc points at the API name with the committed CA" {
  oidc_kubeconfig
  [ "$(yq '.clusters[0].cluster.server' "$kc")" = "https://api.t.example:6443" ]
  [ "$(yq '.clusters[0].cluster.certificate-authority-data' "$kc" | base64 --decode)" = "$(cat "$fx/talos/t/kubernetes-ca.crt")" ]
  [ "$(yq '.current-context' "$kc")" = "$(yq '.contexts[0].name' "$kc")" ]
}

@test "kubeconfig --oidc signs in with kubelogin, PKCE, the profile scope and the keyring" {
  oidc_kubeconfig
  [ "$(yq '.users[0].user.exec.command' "$kc")" = kubectl ]
  [ "$(yq '.users[0].user.exec.args | join(" ")' "$kc")" = "oidc-login get-token --oidc-issuer-url=https://issuer.example.com/realm --oidc-client-id=clusters --oidc-pkce-method=S256 --oidc-extra-scope=profile --token-cache-storage=keyring" ]
}

@test "kubeconfig --oidc uses no secret" {
  for tool in sops talosctl; do
    printf '#!/bin/sh\necho "%s $*" >> "%s"\nexit 1\n' "$tool" "$BATS_TEST_TMPDIR/calls" >"$BATS_TEST_TMPDIR/bin/$tool"
    chmod +x "$BATS_TEST_TMPDIR/bin/$tool"
  done
  PATH=$BATS_TEST_TMPDIR/bin:$PATH oidc_kubeconfig
  if [[ -e $BATS_TEST_TMPDIR/calls ]]; then
    cat "$BATS_TEST_TMPDIR/calls"; return 1
  fi
}

@test "kubeconfig --oidc fails without the cluster's CA certificate" {
  rm "$fx/talos/t/kubernetes-ca.crt"
  run "$repo/autark8s-tools/bin/autark8s-kubeconfig" t --oidc
  [ "$status" -ne 0 ]
  [[ "$output" == *"talos/t/kubernetes-ca.crt"* ]]
}

@test "kubeconfig rejects an unknown option" {
  run "$repo/autark8s-tools/bin/autark8s-kubeconfig" t --nope
  [ "$status" -ne 0 ]
  [[ "$output" == *"usage: autark8s-kubeconfig <cluster> [--oidc]"* ]]
}

@test "kubeconfig --oidc fails when talos/oidc.yaml names no issuer" {
  printf 'issuer_url: ""\nclient_id: ""\n' >"$fx/talos/oidc.yaml"
  run "$repo/autark8s-tools/bin/autark8s-kubeconfig" t --oidc
  [ "$status" -ne 0 ]
  [[ "$output" == *"talos/oidc.yaml names no issuer_url and client_id"* ]]
}
