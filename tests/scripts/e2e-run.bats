#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# tests/e2e/run's frame, with a stub autark8s-dev: its refusals, the namespace's name, its cleanup and what it leaves.
# The judgements of each step run for real against the dev platform (mise run e2e).

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  for tool in go git ssh ssh-keygen curl jq yq age-keygen sops talosctl tofu; do
    command -v "$tool" >/dev/null || skip "$tool is not installed"
  done
  host_tools=true
  for tool in ansible-galaxy autark8s-ansible virsh openssl ssh-keyscan; do
    command -v "$tool" >/dev/null || host_tools=false
  done
  stub=$BATS_TEST_TMPDIR/bin
  mkdir -p "$stub" "$BATS_TEST_TMPDIR/tmp" "$BATS_TEST_TMPDIR/runtime"
  export STUB_LOG=$BATS_TEST_TMPDIR/calls
  export TMPDIR=$BATS_TEST_TMPDIR/tmp
  export XDG_RUNTIME_DIR=$BATS_TEST_TMPDIR/runtime
  cat >"$stub/autark8s-dev" <<'STUB'
#!/usr/bin/env bash
echo "$*" >>"$STUB_LOG"
case "$1 $2" in
  "" | " ")
    [[ -n ${STUB_OLD:-} ]] || echo "  server create --namespace <name> [--name <name>] --description <file> --image <path> --address <address> --ssh-key <public key file>"
    ;;
  "ca show")
    if [[ -n ${STUB_NO_GROUP:-} ]]; then
      echo "autark8s-dev: you may not open /run/autark8s-dev/net.sock: join the group autark8s-dev" >&2
      exit 1
    fi
    echo "-----BEGIN CERTIFICATE-----"
    echo "-----END CERTIFICATE-----"
    ;;
  "namespace ls")
    if [[ $* == *--json* ]]; then
      echo "${STUB_NAMESPACES:-{\"namespaces\":[]\}}"
    else
      echo "NAME   GATEWAYS   SUFFIX   STATUS"
    fi
    ;;
  "namespace create")
    count=$(cat "$STUB_LOG.creates" 2>/dev/null || echo 0)
    echo $((count + 1)) >"$STUB_LOG.creates"
    if ((count < ${STUB_OVERLAPS:-0})); then
      echo "autark8s-dev: ${STUB_OVERLAP_TEXT:-10.140.1.0/24 overlaps a route of the workstation}" >&2
      exit 1
    fi
    ;;
  "service start")
    [[ $3 != "${STUB_FAIL_START:-}" ]] || {
      echo "autark8s-dev: the $3 service did not start" >&2
      exit 1
    }
    ;;
esac
STUB
  chmod +x "$stub/autark8s-dev"
  PATH=$stub:$PATH
}

# the name of the namespace a run made
made_namespace() {
  awk '$1 == "namespace" && $2 == "create" { print $3; exit }' "$STUB_LOG"
}

@test "without the dev platform it refuses and says where to install it" {
  run env -i PATH="$BATS_TEST_TMPDIR/nothing" "$BASH" "$repo/tests/e2e/run" services
  [ "$status" -eq 1 ]
  [[ "$output" == *"autark8s-dev is not installed"* ]]
  [[ "$output" == *"dev-platform/README.md"* ]]
}

@test "in a session older than its group, where only the network daemon's socket refuses, it refuses and says to join the group" {
  export STUB_NO_GROUP=1
  run "$repo/tests/e2e/run" services
  [ "$status" -eq 1 ]
  [[ "$output" == *"the dev platform does not answer: autark8s-dev: you may not open /run/autark8s-dev/net.sock"* ]]
  [[ "$output" == *"A session older than its group"* ]]
  [[ "$output" == *"Join the group and start a new login session"* ]]
  run grep -c "namespace create" "$STUB_LOG"
  [ "$output" = 0 ]
}

@test "it needs a stage, and only the stages and breaks it knows" {
  run "$repo/tests/e2e/run"
  [ "$status" -eq 1 ]
  [[ "$output" == "e2e: usage: tests/e2e/run services"* ]]
  run "$repo/tests/e2e/run" services --break nothing
  [ "$status" -eq 1 ]
  [[ "$output" == "e2e: usage: tests/e2e/run services"* ]]
}

@test "a namespace's name is e2e, the branch as one label, and a suffix that differs per run" {
  git init -q -b "Feature/Big_Thing" "$BATS_TEST_TMPDIR/repo"
  git -C "$BATS_TEST_TMPDIR/repo" -c user.name=t -c user.email=t@example.invalid commit -q --allow-empty -m x
  E2E_ROOT=$BATS_TEST_TMPDIR/repo
  source "$repo/tests/e2e/lib.sh"
  first=$(e2e_namespace_name)
  second=$(e2e_namespace_name)
  [[ $first =~ ^e2e-feature-big-thing-[0-9a-f]{6}$ ]]
  [[ $second =~ ^e2e-feature-big-thing-[0-9a-f]{6}$ ]]
  [ "$first" != "$second" ]
}

@test "a long branch still gives a name the engine takes: at most 32 characters, whole label" {
  git init -q -b "a-h-i/e2e-services-with-a-really-long-branch-name-$(printf 'x%.0s' {1..60})" "$BATS_TEST_TMPDIR/repo"
  git -C "$BATS_TEST_TMPDIR/repo" -c user.name=t -c user.email=t@example.invalid commit -q --allow-empty -m x
  E2E_ROOT=$BATS_TEST_TMPDIR/repo
  source "$repo/tests/e2e/lib.sh"
  name=$(e2e_namespace_name)
  [ "${#name}" -le 32 ]
  [[ $name =~ ^e2e-[a-z0-9-]+-[0-9a-f]{6}$ && $name != *--* ]]
}

@test "a branch whose cut falls on a hyphen gives no label that ends in one" {
  git init -q -b "abcdefghijklmnopqrstu-vwxyz" "$BATS_TEST_TMPDIR/repo"
  git -C "$BATS_TEST_TMPDIR/repo" -c user.name=t -c user.email=t@example.invalid commit -q --allow-empty -m x
  E2E_ROOT=$BATS_TEST_TMPDIR/repo
  source "$repo/tests/e2e/lib.sh"
  [[ $(e2e_namespace_name) =~ ^e2e-abcdefghijklmnopqrstu-[0-9a-f]{6}$ ]]
}

@test "a service that does not start fails the run, and the namespace and the copy are removed" {
  export STUB_FAIL_START=s3
  run "$repo/tests/e2e/run" services
  [ "$status" -eq 1 ]
  [[ "$output" == *"the s3 service did not start"* ]]
  name=$(made_namespace)
  [[ $name == e2e-* ]]
  grep -qx "namespace rm $name" "$STUB_LOG"
  [ -z "$(ls -A "$TMPDIR")" ]
  [ -z "$(ls -A "$XDG_RUNTIME_DIR/autark8s-e2e")" ]
}

@test "--keep leaves the namespace and the copy, and says how to remove them" {
  export STUB_FAIL_START=s3
  run "$repo/tests/e2e/run" services --keep
  [ "$status" -eq 1 ]
  name=$(made_namespace)
  [[ "$output" == *"kept: namespace $name (autark8s-dev namespace rm $name)"* ]]
  if grep -q "namespace rm" "$STUB_LOG"; then
    echo "removed the namespace"
    return 1
  fi
  [ -n "$(ls -A "$TMPDIR")" ]
}

@test "a gateway that overlaps another route is tried again with another" {
  export STUB_FAIL_START=s3 STUB_OVERLAPS=2
  run "$repo/tests/e2e/run" services
  [ "$status" -eq 1 ]
  [ "$(grep -c '^namespace create' "$STUB_LOG")" -eq 3 ]
  [ "$(grep '^namespace create' "$STUB_LOG" | awk '{print $5}' | sort -u | wc -l)" -ge 2 ]
}

@test "a gateway refused because the workstation has a route there is tried again too" {
  export STUB_FAIL_START=s3 STUB_OVERLAPS=1 STUB_OVERLAP_TEXT="the workstation has a route for 10.140.1.0/24 already"
  run "$repo/tests/e2e/run" services
  [ "$(grep -c '^namespace create' "$STUB_LOG")" -eq 2 ]
}

@test "--keep names no namespace when none was made" {
  export STUB_OVERLAPS=1 STUB_OVERLAP_TEXT="autark8s-dev: the engine is out of namespaces"
  run "$repo/tests/e2e/run" services --keep
  [ "$status" -eq 1 ]
  [[ "$output" != *"kept: namespace"* ]]
  [[ "$output" == *"no namespace was made"* ]]
}

@test "a namespace that was never made is not removed, and nothing says it was left" {
  export STUB_OVERLAPS=1 STUB_OVERLAP_TEXT="autark8s-dev: the engine is out of namespaces"
  run "$repo/tests/e2e/run" services
  [ "$status" -eq 1 ]
  [[ "$output" == *"could not make the namespace"* ]]
  [[ "$output" != *"was not removed"* ]]
  if grep -q "namespace rm" "$STUB_LOG"; then
    echo "removed a namespace it never made"
    return 1
  fi
}

@test "an edit of the copy that matches nothing stops the run, naming the file and the text" {
  E2E_PROJECT=$BATS_TEST_TMPDIR/p
  mkdir -p "$E2E_PROJECT"
  printf 'bucket = "old"\n' >"$E2E_PROJECT/versions.tf"
  source "$repo/tests/e2e/lib.sh"
  e2e_edit "$E2E_PROJECT/versions.tf" '"new"' -e 's#"old"#"new"#'
  [ "$(cat "$E2E_PROJECT/versions.tf")" = 'bucket = "new"' ]
  run e2e_edit "$E2E_PROJECT/versions.tf" '"newer"' -e 's#no such text#"newer"#'
  [ "$status" -eq 1 ]
  [[ "$output" == *"versions.tf no longer has the text this run edits"* ]]
}

@test "a namespace of a run that is gone is named, and not removed" {
  export STUB_FAIL_START=s3 STUB_NAMESPACES='{"namespaces":[{"name":"e2e-old-abc123"},{"name":"dev"}]}'
  run "$repo/tests/e2e/run" services
  [[ "$output" == *"namespace e2e-old-abc123 is left over from a run that is gone: autark8s-dev namespace rm e2e-old-abc123"* ]]
  [[ "$output" != *"namespace dev is left over"* ]]
  if grep -qx "namespace rm e2e-old-abc123" "$STUB_LOG"; then
    echo "removed another run's namespace"
    return 1
  fi
}

@test "a namespace of a run that still runs is not named" {
  export STUB_FAIL_START=s3 STUB_NAMESPACES='{"namespaces":[{"name":"e2e-live-abc123"}]}'
  mkdir -p "$XDG_RUNTIME_DIR/autark8s-e2e"
  echo $$ >"$XDG_RUNTIME_DIR/autark8s-e2e/e2e-live-abc123.pid"
  run "$repo/tests/e2e/run" services
  [[ "$output" != *"left over"* ]]
}

@test "it knows the host stage, and the breaks of each stage only" {
  run "$repo/tests/e2e/run" host --break nothing
  [ "$status" -eq 1 ]
  [[ "$output" == "e2e: usage: tests/e2e/run services"* && "$output" == *"tests/e2e/run host [--keep] [--break install|configure|trust|vms]"* ]]
  run "$repo/tests/e2e/run" host --break issuer
  [ "$status" -eq 1 ]
  [[ "$output" == *"usage:"* ]]
  run "$repo/tests/e2e/run" services --break vms
  [ "$status" -eq 1 ]
  [[ "$output" == *"usage:"* ]]
}

@test "the host stage's namespace is a /28 of a documentation range, and its host's address is inside it" {
  source "$repo/tests/e2e/lib.sh"
  for _ in 1 2 3 4 5 6 7 8; do
    e2e_gateway host
    [[ $E2E_GATEWAY =~ ^(192\.0\.2|198\.51\.100|203\.0\.113)\.([0-9]+)/28$ ]]
    prefix=${BASH_REMATCH[1]} first=$((BASH_REMATCH[2] - 1))
    [ $((first % 16)) -eq 0 ]
    [ "$E2E_HOST_ADDRESS" = "$prefix.$((first + 5))" ]
  done
}

@test "the services stage's namespace stays in a private range" {
  source "$repo/tests/e2e/lib.sh"
  e2e_gateway services
  [[ $E2E_GATEWAY =~ ^10\.[0-9]+\.[0-9]+\.1/24$ ]]
}

@test "the host stage refuses a dev platform that cannot make a server, before anything is made" {
  [[ $host_tools == true ]] || skip "the host stage's tools are not installed"
  export STUB_OLD=1
  run "$repo/tests/e2e/run" host
  [ "$status" -eq 1 ]
  [[ "$output" == *"cannot make a server"* && "$output" == *"dev-platform/README.md"* ]]
  run grep -c "namespace create" "$STUB_LOG"
  [ "$output" = 0 ]
}

@test "the host stage refuses a machine without the memory for its server, and says how much" {
  [[ $host_tools == true ]] || skip "the host stage's tools are not installed"
  export E2E_HOST_MEMORY_MIB=999999999
  run "$repo/tests/e2e/run" host
  [ "$status" -eq 1 ]
  [[ "$output" == *"needs 999999999 MiB of free memory"* && "$output" == *"stop other VMs"* ]]
  run grep -c "namespace create" "$STUB_LOG"
  [ "$output" = 0 ]
}

@test "the host stage refuses a machine without the disk for its server, and says where" {
  [[ $host_tools == true ]] || skip "the host stage's tools are not installed"
  export E2E_HOST_DISK_GIB=999999999
  run "$repo/tests/e2e/run" host
  [ "$status" -eq 1 ]
  [[ "$output" == *"needs 999999999 GiB of free disk under"* ]]
  run grep -c "namespace create" "$STUB_LOG"
  [ "$output" = 0 ]
}

@test "a host run that fails removes the namespace and the copy, and leaves no SSH control folder" {
  [[ $host_tools == true ]] || skip "the host stage's tools are not installed"
  export STUB_FAIL_START=s3
  run "$repo/tests/e2e/run" host
  [ "$status" -eq 1 ]
  name=$(made_namespace)
  grep -qx "namespace rm $name" "$STUB_LOG"
  grep -qE "^namespace create $name --gateway (192\.0\.2|198\.51\.100|203\.0\.113)\." "$STUB_LOG"
  [ -z "$(ls -A "$TMPDIR")" ]
  [ -z "$(ls -A "$XDG_RUNTIME_DIR/autark8s-e2e")" ]
}
