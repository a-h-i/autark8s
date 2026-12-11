#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-tofu, with stubs: sops answers each --extract key and
# records it, talosconfig records its calls, and tofu prints its -chdir, its
# arguments, TF_ENCRYPTION, the AWS_* variables and TF_VAR_build_dir.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  [[ $(findmnt -no FSTYPE --target /dev/shm 2>/dev/null) == tmpfs ]] || skip "/dev/shm is not tmpfs"
  shm_dir=$(mktemp -d /dev/shm/autark8s-test.XXXXXX)
  export XDG_RUNTIME_DIR=$shm_dir
  export CALLS=$BATS_TEST_TMPDIR/calls
  : >"$CALLS"

  fx=$(cd "$BATS_TEST_TMPDIR" && pwd -P)/repo
  mkdir -p "$fx/tofu/clusters/c"
  mkdir -p "$fx" && touch "$fx/autark8s.yaml" && export HOME=$BATS_TEST_TMPDIR && cd "$fx" || return
  printf 'passphrase: ENC[x]\n' >"$fx/tofu/clusters/c/state.sops.yaml"
  mkdir -p "$BATS_TEST_TMPDIR/bin"
  cat >"$BATS_TEST_TMPDIR/bin/autark8s-talosconfig" <<'STUB'
#!/usr/bin/env bash
echo "talosconfig $*" >> "$CALLS"
echo '{}'
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/autark8s-talosconfig"
  cat >"$BATS_TEST_TMPDIR/bin/sops" <<'STUB'
#!/usr/bin/env bash
echo "sops $*" >> "$CALLS"
[[ -z ${SOPS_FAIL:-} ]] || exit 1
case "$*" in
  *'["passphrase"]'*) echo stub-passphrase ;;
  *'["access_key_id"]'*) echo stub-key-id ;;
  *'["secret_access_key"]'*) echo stub-secret ;;
esac
STUB
  cat >"$BATS_TEST_TMPDIR/bin/tofu" <<'STUB'
#!/usr/bin/env bash
echo "chdir=${1#-chdir=}"
shift
echo "args=$*"
echo "TF_VAR_build_dir=${TF_VAR_build_dir:-}"
echo "AWS_ACCESS_KEY_ID=${AWS_ACCESS_KEY_ID:-}"
echo "AWS_SECRET_ACCESS_KEY=${AWS_SECRET_ACCESS_KEY:-}"
echo "passphrase_in_env=${passphrase+yes}"
echo "TF_ENCRYPTION_BEGIN"
echo "$TF_ENCRYPTION"
echo "TF_ENCRYPTION_END"
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/"*
  export PATH=$BATS_TEST_TMPDIR/bin:$PATH
}

teardown() {
  [[ -z ${shm_dir:-} ]] || rm -rf -- "$shm_dir"
}

@test "exports the bucket credentials from backend.sops.yaml" {
  printf 'access_key_id: ENC[x]\nsecret_access_key: ENC[x]\n' >"$fx/tofu/clusters/c/backend.sops.yaml"
  run "$repo/autark8s-tools/bin/autark8s-tofu" c init
  [ "$status" -eq 0 ]
  [[ "$output" == *"AWS_ACCESS_KEY_ID=stub-key-id"* ]]
  [[ "$output" == *"AWS_SECRET_ACCESS_KEY=stub-secret"* ]]
}

@test "runs without backend.sops.yaml" {
  run "$repo/autark8s-tools/bin/autark8s-tofu" c init
  [ "$status" -eq 0 ]
  if grep -q access_key_id "$CALLS"; then
    echo "sops was asked for the bucket credentials"; return 1
  fi
}

@test "encrypts state and plans with the passphrase from state.sops.yaml, and does not leave it in the environment" {
  run "$repo/autark8s-tools/bin/autark8s-tofu" c init
  [ "$status" -eq 0 ]
  grep -q 'tofu/clusters/c/state.sops.yaml' "$CALLS"
  [[ "$output" == *'passphrase = "stub-passphrase"'* ]]
  [[ "$output" == *'method "aes_gcm" "main"'* ]]
  [ "$(grep -c 'enforced = true' <<<"$output")" -eq 2 ]
  grep -qx 'passphrase_in_env=' <<<"$output"
}

@test "passes the tofu arguments through to the cluster's root" {
  run "$repo/autark8s-tools/bin/autark8s-tofu" c plan -out=x
  [ "$status" -eq 0 ]
  grep -qx "chdir=$fx/tofu/clusters/c" <<<"$output"
  grep -qx 'args=plan -out=x' <<<"$output"
}

@test "a cluster's root gets a Talos certificate and the build folder" {
  run "$repo/autark8s-tools/bin/autark8s-tofu" c plan
  [ "$status" -eq 0 ]
  grep -qx "TF_VAR_build_dir=$shm_dir/autark8s/c/build" <<<"$output"
  grep -q '^talosconfig c --hours 2 --print-client-json' "$CALLS"
}

@test "init needs no Talos certificate" {
  run "$repo/autark8s-tools/bin/autark8s-tofu" c init
  [ "$status" -eq 0 ]
  if grep -q '^talosconfig' "$CALLS"; then
    echo "talosconfig was called"; return 1
  fi
}

@test "stops when the passphrase can't be decrypted" {
  SOPS_FAIL=1 run "$repo/autark8s-tools/bin/autark8s-tofu" c plan
  [ "$status" -eq 1 ]
  [[ "$output" == *"cannot decrypt tofu/clusters/c/state.sops.yaml"* ]]
}

@test "fails for a cluster without a root, and without arguments" {
  run "$repo/autark8s-tools/bin/autark8s-tofu" nowhere plan
  [ "$status" -eq 1 ]
  [[ "$output" == *"no root module for nowhere: tofu/clusters/nowhere"* ]]
  run "$repo/autark8s-tools/bin/autark8s-tofu" c
  [ "$status" -eq 1 ]
  [[ "$output" == *"usage: autark8s-tofu <cluster> <tofu args...>"* ]]
}
