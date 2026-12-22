#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# `autark8s cluster add` end to end: a cluster written with flags only, its credentials filled in with throwaway
# values, passes `autark8s check`. Leaves out tofu-validate, which fetches the providers.

setup_file() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  (cd "$repo/cli" && go build -ldflags "-X main.version=v0.2.0" -o "$BATS_FILE_TMPDIR/bin/autark8s" ./autark8s)
}

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_PREFIX
  PATH=$BATS_FILE_TMPDIR/bin:$PATH
  export KUBECONFORM_CACHE=${KUBECONFORM_CACHE:-$repo/.cache/kubeconform}
  export AUTARK8S_PLATFORM=$repo/kubernetes
  fx=$BATS_TEST_TMPDIR/project
  export AUTARK8S_PROJECT=$fx
  age-keygen -o "$BATS_TEST_TMPDIR/age.key" 2>/dev/null
  export SOPS_AGE_KEY_FILE=$BATS_TEST_TMPDIR/age.key
  autark8s init "$fx" >/dev/null
  # Without mise.toml the CLI runs sops and talosctl from PATH, not the project's pins.
  rm "$fx/mise.toml"
  mkdir -p "$fx/topology/hosts"
  cp "$repo/fixture-projects/forgejo/topology/hosts/ryzen-8700.yaml" "$fx/topology/hosts/"
  cd "$fx" || return
  git init -q
  printf 'repo:\n  url: ssh://git@github.com/example-org/example-project\n' >>autark8s.yaml
  autark8s admin add ada --age "$(age-keygen -y "$BATS_TEST_TMPDIR/age.key")" >/dev/null
}

# fill <file> <path>...: sets each key at the path prefix to a throwaway value.
fill() {
  local file=$1 prefix=$2
  shift 2
  for key in "$@"; do
    sops set "$file" "${prefix}[\"$key\"]" '"throwaway"'
  done
}

@test "a cluster written with flags only passes the checks once its credentials are filled in" {
  run autark8s cluster add web --host ryzen-8700 --api-hostname k8s.web.infra.example.com \
    --state-s3-bucket tofu-state --state-s3-endpoint https://s3.example.com --state-s3-region region-1 \
    --modules "$repo/tofu/modules" --digest "sha256:$(printf "ab%.0s" {1..32})"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [[ "$output" == *"    sops edit tofu/clusters/web/backend.sops.yaml"* ]]
  run autark8s check --only sops-encrypted
  [ "$status" -eq 1 ]
  [[ "$output" == *"tofu/clusters/web/backend.sops.yaml: access_key_id is empty: fill it in with sops edit tofu/clusters/web/backend.sops.yaml"* ]]
  fill tofu/clusters/web/backend.sops.yaml "" access_key_id secret_access_key
  autark8s cluster component add web infra:alloy:write-remote >/dev/null
  local ingest=kubernetes/web/controllers/alloy/alloy-ingest.sops.yaml
  autark8s secret new --k8s-secret alloy/alloy-ingest "$ingest" username password >/dev/null
  run autark8s check --only sops-encrypted
  [ "$status" -eq 1 ]
  [[ "$output" == *"$ingest: stringData.username is empty: fill it in with sops edit $ingest"* ]]
  fill "$ingest" '["stringData"]' username password
  run autark8s check --skip tofu-validate
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
}
