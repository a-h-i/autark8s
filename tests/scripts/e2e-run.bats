#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# tests/e2e/run's frame, with a stub autark8s-dev: its refusals, the namespace's name, its cleanup and what it leaves, and the host stage's
# gateway, adopter script and kept lines. The judgements of each step run for real against the dev platform (docs/contributing/dev-platform-tests.md).

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  for tool in go git ssh ssh-keygen curl jq yq age-keygen sops talosctl tofu; do
    command -v "$tool" >/dev/null || skip "$tool is not installed"
  done
  host_tools=true
  [[ $(uname) == Linux ]] || host_tools=false
  for tool in ansible-galaxy ansible-playbook openssl ssh-keyscan; do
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
    [[ -n ${STUB_NO_SWITCH:-} ]] || echo "vswitch create vswitch attach"
    [[ -n ${STUB_NO_CLUSTER:-} ]] || echo "service show dns|git|acme|s3|registry|oidc user add"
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
  [ "$(ls "$XDG_RUNTIME_DIR/autark8s-e2e")" = "logs-$name" ]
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

@test "the host stage's namespace is a /28 of a documentation range, and its host's address is four above the gateway" {
  source "$repo/tests/e2e/lib.sh"
  for _ in 1 2 3 4 5 6 7 8; do
    e2e_gateway documentation
    [[ $E2E_GATEWAY =~ ^(192\.0\.2|198\.51\.100|203\.0\.113)\.([0-9]+)/28$ ]]
    prefix=${BASH_REMATCH[1]} first=$((BASH_REMATCH[2] - 1))
    [ $((first % 16)) -eq 0 ]
    [ "$(e2e_host_address)" = "$prefix.$((first + 5))" ]
  done
}

@test "the services stage's namespace stays in a private range" {
  source "$repo/tests/e2e/lib.sh"
  e2e_gateway private
  [[ $E2E_GATEWAY =~ ^10\.[0-9]+\.[0-9]+\.1/24$ ]]
}

@test "a break belongs to its stage: the same step name in the other stage does not trigger it" {
  source "$repo/tests/e2e/lib.sh"
  E2E_BREAK=host:trust
  e2e_broken host:trust
  if e2e_broken services:trust; then
    echo "services broke on the host's break"
    return 1
  fi
}

@test "the host stage refuses a dev platform that cannot make a server, before anything is made" {
  [[ $host_tools == true ]] || skip "the host stage runs on Linux with its tools installed"
  export STUB_OLD=1
  run "$repo/tests/e2e/run" host
  [ "$status" -eq 1 ]
  [[ "$output" == *"cannot make a server"* && "$output" == *"dev-platform/README.md"* ]]
  run grep -c "namespace create" "$STUB_LOG"
  [ "$output" = 0 ]
}

@test "the host stage refuses a machine without the memory for its server, and says how much" {
  [[ $host_tools == true ]] || skip "the host stage runs on Linux with its tools installed"
  run env E2E_HOST_MEMORY_MIB=999999999 "$repo/tests/e2e/run" host
  [ "$status" -eq 1 ]
  [[ "$output" == *"needs 999999999 MiB of free memory"* && "$output" == *"stop other VMs"* ]]
  run grep -c "namespace create" "$STUB_LOG"
  [ "$output" = 0 ]
}

@test "the host stage refuses a machine without the disk for its server, and says where" {
  [[ $host_tools == true ]] || skip "the host stage runs on Linux with its tools installed"
  run env E2E_HOST_MEMORY_MIB=1 E2E_HOST_DISK_GIB=999999999 "$repo/tests/e2e/run" host
  [ "$status" -eq 1 ]
  [[ "$output" == *"needs 999999999 GiB of free disk under"* ]]
  run grep -c "namespace create" "$STUB_LOG"
  [ "$output" = 0 ]
}

@test "a run that fails removes the namespace and the copy, and keeps its logs where it says" {
  [[ $host_tools == true ]] || skip "the host stage runs on Linux with its tools installed"
  run env STUB_FAIL_START=s3 E2E_HOST_MEMORY_MIB=1 E2E_HOST_DISK_GIB=1 "$repo/tests/e2e/run" host
  [ "$status" -eq 1 ]
  name=$(made_namespace)
  grep -qx "namespace rm $name" "$STUB_LOG"
  grep -qE "^namespace create $name --gateway (192\.0\.2|198\.51\.100|203\.0\.113)\." "$STUB_LOG"
  [ -z "$(ls -A "$TMPDIR")" ]
  [[ "$output" == *"logs of this run: $XDG_RUNTIME_DIR/autark8s-e2e/logs-$name"* ]]
  [ -e "$XDG_RUNTIME_DIR/autark8s-e2e/logs-$name/create.log" ]
}

@test "a kept namespace is marked, and the next run says it was kept, not left over" {
  export STUB_FAIL_START=s3
  run "$repo/tests/e2e/run" services --keep
  name=$(made_namespace)
  [ -e "$XDG_RUNTIME_DIR/autark8s-e2e/$name.kept" ]
  export STUB_NAMESPACES="{\"namespaces\":[{\"name\":\"$name\"}]}"
  run "$repo/tests/e2e/run" services
  [[ "$output" == *"namespace $name was kept by a run (--keep)"* ]]
  [[ "$output" != *"left over"* ]]
}

@test "the adopter's script runs a command in the copy with the run's home, ssh and keys, and --keep says how to use it" {
  source "$repo/tests/e2e/lib.sh"
  E2E_WORK=$BATS_TEST_TMPDIR/work E2E_NS=e2e-x-123456 E2E_ROOT=$repo E2E_RUNS=$BATS_TEST_TMPDIR/runs
  E2E_PROJECT=$E2E_WORK/project SOPS_AGE_KEY_FILE=$E2E_WORK/project/age.key AUTARK8S_PLATFORM=$repo/kubernetes E2E_HOST_ADDRESS=192.0.2.5
  mkdir -p "$E2E_PROJECT"
  e2e_host_home
  run e2e_adopter bash -c 'pwd; echo "$HOME"; echo "$PATH" | cut -d: -f1; echo "$SOPS_AGE_KEY_FILE"; echo "$AUTARK8S_PLATFORM"; echo "$ANSIBLE_SSH_CONTROL_PATH_DIR"'
  [ "$status" -eq 0 ]
  [ "${lines[0]}" = "$E2E_PROJECT" ]
  [ "${lines[1]}" = "$E2E_WORK/home" ]
  [ "${lines[2]}" = "$E2E_WORK/ssh-bin" ]
  [ "${lines[3]}" = "$E2E_PROJECT/age.key" ]
  [ "${lines[4]}" = "$repo/kubernetes" ]
  [ "${lines[5]}" = "$E2E_RUNS/cp-$E2E_NS" ]
  grep -q "^  IdentityFile $E2E_WORK/host-key$" "$E2E_WORK/home/.ssh/config"
  grep -q -- "-F $E2E_WORK/home/.ssh/config" "$E2E_WORK/ssh-bin/ssh"
  run e2e_host_kept
  [[ "$output" == *"ssh -F $E2E_HOME/.ssh/config root@192.0.2.5"* ]]
  [[ "$output" == *"$E2E_WORK/adopter autark8s host unlock small-host"* ]]
  touch "$E2E_RUNS/$E2E_NS.kept"
  run bash -ec "${output##*to remove everything: }"
  [ "$status" -eq 0 ]
  rg -qx "namespace rm $E2E_NS" "$STUB_LOG"
  [ ! -e "$E2E_WORK" ]
  [ ! -e "$E2E_RUNS/cp-$E2E_NS" ]
  [ ! -e "$E2E_RUNS/$E2E_NS.kept" ]
}

@test "an interrupt stops the step and the children it started" {
  cat >"$BATS_TEST_TMPDIR/step" <<SCRIPT
source "$repo/tests/e2e/lib.sh"
E2E_STEP_PID=''
trap 'e2e_stop_step; exit 130' TERM
spawn() { sleep 300 & echo \$! >"$BATS_TEST_TMPDIR/child"; wait; }
e2e_step slow "$BATS_TEST_TMPDIR/slow.log" spawn
SCRIPT
  bash "$BATS_TEST_TMPDIR/step" 2>/dev/null &
  pid=$!
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    [ -s "$BATS_TEST_TMPDIR/child" ] && break
    sleep 0.5
  done
  child=$(cat "$BATS_TEST_TMPDIR/child")
  kill -0 "$child"
  kill "$pid"
  status=0
  wait "$pid" || status=$?
  [ "$status" -eq 130 ]
  sleep 0.5
  if kill -0 "$child" 2>/dev/null; then
    kill "$child"
    echo "the step's child outlived the run"
    return 1
  fi
}

@test "a failed step stops the children it left running, and fails with its step" {
  cat >"$BATS_TEST_TMPDIR/step" <<SCRIPT
source "$repo/tests/e2e/lib.sh"
E2E_STEP_PID=''
leave() { sleep 300 & echo \$! >"$BATS_TEST_TMPDIR/child"; exit 3; }
e2e_step bad "$BATS_TEST_TMPDIR/bad.log" leave
SCRIPT
  run bash "$BATS_TEST_TMPDIR/step"
  [ "$status" -eq 1 ]
  [[ "$output" == *"FAIL bad"* ]]
  child=$(cat "$BATS_TEST_TMPDIR/child")
  sleep 0.5
  if kill -0 "$child" 2>/dev/null; then
    kill "$child"
    echo "the failed step's child outlived it"
    return 1
  fi
}

@test "the adopter's commands run without the user's agent or ssh overrides" {
  source "$repo/tests/e2e/lib.sh"
  E2E_WORK=$BATS_TEST_TMPDIR/work E2E_NS=e2e-x-123456 E2E_ROOT=$repo E2E_RUNS=$BATS_TEST_TMPDIR/runs
  E2E_PROJECT=$E2E_WORK/project SOPS_AGE_KEY_FILE=$E2E_WORK/project/age.key AUTARK8S_PLATFORM=$repo/kubernetes
  mkdir -p "$E2E_PROJECT"
  e2e_host_home
  export SSH_AUTH_SOCK=/tmp/agent SSH_ASKPASS=/bin/true SSH_ASKPASS_REQUIRE=force GIT_SSH=/bin/true GIT_SSH_COMMAND=/bin/true
  run e2e_adopter bash -c 'env | grep -E "^(SSH_AUTH_SOCK|SSH_ASKPASS|SSH_ASKPASS_REQUIRE|GIT_SSH|GIT_SSH_COMMAND)=" || echo none'
  [ "$output" = none ]
}

require_cluster_tools() {
  [[ $host_tools == true ]] && command -v flux kubectl >/dev/null || skip "the cluster stage needs Linux and its tools"
}

@test "cluster refuses a host-only dev platform before making a namespace" {
  require_cluster_tools
  run env STUB_NO_CLUSTER=1 "$repo/tests/e2e/run" cluster
  [ "$status" -eq 1 ]
  [[ "$output" == *"cluster stage needs DNS, registry and OIDC users"* ]]
  run rg -q "namespace create" "$STUB_LOG"
  [ "$status" -eq 1 ]
}

@test "cluster refuses insufficient memory or disk before making a namespace" {
  require_cluster_tools
  run env E2E_HOST_MEMORY_MIB=999999999 "$repo/tests/e2e/run" cluster
  [ "$status" -eq 1 ]
  [[ "$output" == *"cluster stage needs 999999999 MiB"* ]]
  run env E2E_HOST_MEMORY_MIB=1 E2E_HOST_DISK_GIB=999999999 "$repo/tests/e2e/run" cluster
  [ "$status" -eq 1 ]
  [[ "$output" == *"cluster stage needs 999999999 GiB"* ]]
  run rg -q "namespace create" "$STUB_LOG"
  [ "$status" -eq 1 ]
}

cluster_after_setup() {
  require_cluster_tools
  cp "$repo/tests/e2e/"{run,lib.sh} "$BATS_TEST_TMPDIR/"
  cat >>"$BATS_TEST_TMPDIR/lib.sh" <<'STUB'
e2e_make_project() { mkdir "$E2E_PROJECT"; }
e2e_judge_trust() { :; }
e2e_judge_state() { :; }
e2e_judge_repository() { :; }
e2e_judge_issuer() { :; }
e2e_host_project() {
  test -d "$E2E_PROJECT"
  test -d "$E2E_RUNS/cp-$E2E_NS"
  echo ready >>"$STUB_LOG"
  if [[ ${HANG:-} ]]; then
    sleep 60 &
    echo $! >"$STUB_LOG.child"
    wait
  fi
  exit 3
}
STUB
  run env E2E_HOST_MEMORY_MIB=1 E2E_HOST_DISK_GIB=1 "$BATS_TEST_TMPDIR/run" cluster
  [ "$status" -eq 1 ]
  rg -qx ready "$STUB_LOG"
  name=$(made_namespace)
  [[ -n $name ]]
  rg -qx "namespace rm $name" "$STUB_LOG"
  [ -z "$(ls -A "$TMPDIR")" ]
  [ ! -e "$XDG_RUNTIME_DIR/autark8s-e2e/cp-$name" ]
}

@test "a failed cluster run removes its namespace, project and private runtime" {
  cluster_after_setup
  [[ "$output" == *"FAIL host-project"* ]]
}

@test "a deadline ends the hanging child and cleans up the cluster run" {
  export HANG=1 E2E_STEP_SECONDS=2
  cluster_after_setup
  [[ "$output" == *"FAIL host-project: timed out"* ]]
  run kill -0 "$(cat "$STUB_LOG.child")"
  [ "$status" -ne 0 ]
}

@test "a log directory failure preserves the exit status and cleanup" {
  cat >"$stub/mkdir" <<'STUB'
#!/usr/bin/env bash
[[ $* != *'/logs-e2e-'* ]] || exit 73
exec /bin/mkdir "$@"
STUB
  chmod +x "$stub/mkdir"
  cluster_after_setup
  [[ "$output" == *"could not keep logs"* ]]
}

@test "repository push, clone and cluster pushes trust only the run key and known hosts" {
  source "$repo/tests/e2e/lib.sh"
  source "$repo/tests/e2e/cluster.sh"
  E2E_WORK=$BATS_TEST_TMPDIR E2E_PROJECT=$BATS_TEST_TMPDIR/project E2E_NS=test E2E_BREAK=
  export SSH_AUTH_SOCK=$stub/agent GIT_SSH_VARIANT=ssh
  export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
  export TEST_REMOTE=$BATS_TEST_TMPDIR/remote
  TEST_SSH=$(command -v ssh)
  export TEST_SSH
  git init -q --bare -b main "$TEST_REMOTE"
  git init -q "$E2E_PROJECT"
  echo 'repo: {url: "ssh://git@example.invalid:2222/small.git", known_hosts: [test-key]}' >"$E2E_PROJECT/autark8s.yaml"
  e2e_service() { echo '{"address":"example.invalid:2222","known_hosts":"test-key"}'; }
  ssh-keyscan() { :; }
  autark8s() { :; }
  echo 'HostKeyAlias user-config' >"$STUB_LOG.config"
  cat >"$stub/ssh" <<'STUB'
#!/usr/bin/env bash
set -eu
[[ ! -v SSH_AUTH_SOCK ]]
"$TEST_SSH" -G -F "$STUB_LOG.config" "$@" >>"$STUB_LOG.settings"
case ${!#} in
  git-receive-pack*) exec git receive-pack "$TEST_REMOTE" ;;
  git-upload-pack*) exec git upload-pack "$TEST_REMOTE" ;;
  *) exit 1 ;;
esac
STUB
  chmod +x "$stub/ssh"
  e2e_judge_repository
  for change in bootstrap marker; do
    touch "$E2E_PROJECT/$change"
    e2e_push "$change"
  done
  settings=$STUB_LOG.settings
  for option in 'identitiesonly yes' 'identityagent none' "identityfile $E2E_WORK/git-key" \
    "userknownhostsfile $E2E_WORK/known_hosts" 'globalknownhostsfile /dev/null'; do
    [ "$(rg --include-zero -Fxc "$option" "$settings")" -eq 4 ]
  done
  [ "$(rg -c '^identityfile ' "$settings")" -eq 4 ]
  [ "$(rg -c '^stricthostkeychecking (true|yes)$' "$settings")" -eq 4 ]
  run rg -q '^hostkeyalias user-config$' "$settings"
  [ "$status" -eq 1 ]
}

@test "cluster commands use a private runtime directory for the cluster's files" {
  source "$repo/tests/e2e/lib.sh"
  E2E_STAGE=cluster E2E_WORK=$BATS_TEST_TMPDIR/work E2E_NS=e2e-x-123456
  E2E_PROJECT=$E2E_WORK/project SOPS_AGE_KEY_FILE=$E2E_WORK/project/age.key AUTARK8S_PLATFORM=$repo/kubernetes
  mkdir -p "$E2E_PROJECT"
  e2e_host_home
  run e2e_adopter printenv XDG_RUNTIME_DIR
  [ "$status" -eq 0 ]
  [ "$output" = "$E2E_RUNS/cp-$E2E_NS" ]
  [ -d "$output" ]
}

@test "cluster DNS uses the namespace zone and encrypts the driver credentials" {
  source "$repo/tests/e2e/lib.sh"
  E2E_STAGE=cluster E2E_ROOT=$repo E2E_WORK=$BATS_TEST_TMPDIR/work E2E_NS=e2e-x-123456
  E2E_PROJECT=$E2E_WORK/project SOPS_AGE_KEY_FILE=$E2E_WORK/project/age.key AUTARK8S_PLATFORM=$repo/kubernetes
  mkdir -p "$E2E_WORK/bin"
  cp -a "$repo/fixture-projects/small" "$E2E_PROJECT"
  git -C "$E2E_PROJECT" init -q
  git -C "$E2E_PROJECT" add -A
  go build -C "$repo/cli" -o "$E2E_WORK/bin/autark8s" ./autark8s
  PATH=$E2E_WORK/bin:$PATH
  e2e_host_home
  cat >"$stub/autark8s-dev" <<'STUB'
#!/usr/bin/env bash
case "$1 $2" in
  "namespace ls") echo '{"namespaces":[{"name":"other","suffix":"wrong.test"},{"name":"e2e-x-123456","suffix":"example.test"}]}' ;;
  "service show") echo '{"address":"192.0.2.1:10053","key":{"name":"test","secret":"DNS_SENTINEL","algorithm":"hmac-sha256"}}' ;;
esac
STUB
  yq -i '.dns.default.host = {"primary":"192.0.2.1","secondary":"192.0.2.1"}' "$E2E_PROJECT/autark8s.yaml"
  run e2e_cluster_dns
  [ "$status" -eq 0 ]
  [[ "$output" != *DNS_SENTINEL* ]]
  run rg -q DNS_SENTINEL "$E2E_PROJECT/dns/main.sops.yaml"
  [ "$status" -eq 1 ]
  [ "$(e2e_adopter sops decrypt dns/main.sops.yaml | yq .tsig_secret)" = DNS_SENTINEL ]
  [ "$(yq .api_hostname "$E2E_PROJECT/topology/clusters/small.yaml")" = api.small.example.test ]
  yq -e '.dns.default.cluster.primary == "192.0.2.1" and .dns.default.cluster.secondary == "192.0.2.1" and .dns.infra.zone == "example.test" and .dns.providers.main.settings.port == 10053' "$E2E_PROJECT/autark8s.yaml"
  e2e_adopter autark8s cluster sync small --files-only
  e2e_adopter autark8s cluster sync small --check
  [ "$(yq .data.DNS_DOMAIN "$E2E_PROJECT/kubernetes/small/cluster-vars.yaml")" = example.test ]
}

@test "cluster accepts its five breaks and refuses the host and service breaks" {
  require_cluster_tools
  for step in nodes flux commit oidc bundle; do
    run env STUB_NO_CLUSTER=1 "$repo/tests/e2e/run" cluster --break "$step"
    [ "$status" -eq 1 ]
    [[ "$output" == *"cluster stage needs DNS, registry and OIDC users"* ]]
  done
  for step in trust issuer vms; do
    run "$repo/tests/e2e/run" cluster --break "$step"
    [ "$status" -eq 1 ]
    [[ "$output" == *"usage:"* ]]
  done
  run rg -q "namespace create" "$STUB_LOG"
  [ "$status" -eq 1 ]
}

@test "move accepts its eight breaks and refuses the cluster and host breaks" {
  require_cluster_tools
  for step in etcd nodes flux api disk gone settled replace; do
    run env STUB_NO_CLUSTER=1 "$repo/tests/e2e/run" move --break "$step"
    [ "$status" -eq 1 ]
    [[ "$output" == *"move stage needs DNS, registry and OIDC users"* ]]
  done
  for step in commit oidc vms; do
    run "$repo/tests/e2e/run" move --break "$step"
    [ "$status" -eq 1 ]
    [[ "$output" == *"usage:"* ]]
  done
  run rg -q "namespace create" "$STUB_LOG"
  [ "$status" -eq 1 ]
}

@test "move3 accepts its eleven breaks and refuses the cluster and host breaks" {
  require_cluster_tools
  for step in quorum etcd nodes pods flux api disk gone settled replace newhost; do
    run env STUB_NO_CLUSTER=1 "$repo/tests/e2e/run" move3 --break "$step"
    [ "$status" -eq 1 ]
    [[ "$output" == *"move3 stage needs DNS, registry and OIDC users"* ]]
  done
  for step in commit oidc vms; do
    run "$repo/tests/e2e/run" move3 --break "$step"
    [ "$status" -eq 1 ]
    [[ "$output" == *"usage:"* ]]
  done
}

@test "a plan that replaces or taints talos_cluster is refused, and an in-place change passes" {
  source "$repo/tests/e2e/lib.sh"
  source "$repo/tests/e2e/move.sh"
  plan() { printf '%s\n' "  # module.cluster.module.talos_cluster.talos_cluster.this $1" >"$BATS_TEST_TMPDIR/plan"; }
  plan "will be updated in-place"
  run e2e_move_no_replace "$BATS_TEST_TMPDIR/plan" join
  [ "$status" -eq 0 ]
  for change in "is tainted, so it must be replaced" "must be replaced" "will be replaced"; do
    plan "$change"
    run e2e_move_no_replace "$BATS_TEST_TMPDIR/plan" join
    [ "$status" -eq 1 ]
    [[ "$output" == *"the plan replaces talos_cluster"* ]]
  done
}

@test "lost3 accepts its ten breaks and refuses the cluster and host breaks" {
  require_cluster_tools
  for step in loss kubeconfig bootstrap member nodes pods flux settled gone cilium; do
    run env STUB_NO_CLUSTER=1 "$repo/tests/e2e/run" lost3 --break "$step"
    [ "$status" -eq 1 ]
    [[ "$output" == *"lost3 stage needs DNS, registry and OIDC users"* ]]
  done
  for step in commit oidc vms; do
    run "$repo/tests/e2e/run" lost3 --break "$step"
    [ "$status" -eq 1 ]
    [[ "$output" == *"usage:"* ]]
  done
}

@test "restore accepts its ten breaks and refuses the cluster and host breaks" {
  require_cluster_tools
  for step in down bootstrap recover nodes pods flux object marker secret sync; do
    run env STUB_NO_CLUSTER=1 "$repo/tests/e2e/run" restore --break "$step"
    [ "$status" -eq 1 ]
    [[ "$output" == *"restore stage needs DNS, registry and OIDC users"* ]]
  done
  for step in commit oidc vms; do
    run "$repo/tests/e2e/run" restore --break "$step"
    [ "$status" -eq 1 ]
    [[ "$output" == *"usage:"* ]]
  done
  run rg -q "namespace create" "$STUB_LOG"
  [ "$status" -eq 1 ]
}

@test "the restore reads etcd's service state from talosctl's output, and a node whose etcd runs is not Preparing" {
  source "$repo/tests/e2e/restore.sh"
  R_CP_IP=10.32.1.10
  e2e_adopter() {
    printf '%s\n' 'NODE     10.32.1.10' 'ID       etcd' "STATE    $state" 'HEALTH   ?' 'EVENTS   [Preparing]: Running pre state (3s ago)'
  }
  state=Preparing
  [ "$(e2e_restore_etcd_state)" = Preparing ]
  state=Running
  [ "$(e2e_restore_etcd_state)" = Running ]
}

@test "the move reads etcd's members and raft indexes from talosctl's tables, and a member that is a learner or behind shows" {
  source "$repo/tests/e2e/move.sh"
  e2e_adopter() {
    if [[ $5 == members ]]; then
      printf '%s\n' \
        'NODE         ID                 HOSTNAME     PEER URLS                 CLIENT URLS               LEARNER' \
        '10.32.1.10   3fb11b8a133dd306   small-cp-2   https://10.32.1.12:2380   https://10.32.1.12:2379   false' \
        '10.32.1.10   5d0d12a43b2d2c28   small-cp-1   https://10.32.1.10:2380   https://10.32.1.10:2379   true'
    else
      printf '%s\n' \
        'NODE         MEMBER             DB SIZE   IN USE           LEADER             RAFT INDEX   RAFT TERM   RAFT APPLIED INDEX   LEARNER   PROTOCOL   STORAGE   ERRORS' \
        '10.32.1.12   3fb11b8a133dd306   41 MB     17 MB (41.75%)   5d0d12a43b2d2c28   8231         2           8231                 false     3.7.4      3.7.0     ' \
        '10.32.1.10   5d0d12a43b2d2c28   41 MB   17 MB (41.76%)   5d0d12a43b2d2c28   8230   2   8230   true   3.7.4   3.7.0     '
    fi
  }
  [ "$(e2e_move_members 10.32.1.10)" = "small-cp-1 true
small-cp-2 false" ]
  [ "$(e2e_move_raft_indexes 10.32.1.10,10.32.1.12)" = "8231
8230" ]
}

@test "lost3 reads etcd's members in any order of names, and names the leader" {
  source "$repo/tests/e2e/move.sh"
  source "$repo/tests/e2e/lost3.sh"
  L_KEEP_IPS=(10.32.1.12)
  e2e_adopter() {
    if [[ $5 == members ]]; then
      printf '%s\n' \
        'NODE         ID                 HOSTNAME     PEER URLS                 CLIENT URLS               LEARNER' \
        '10.32.1.12   408acb80a68a62b4   small-cp-2   https://10.32.1.12:2380   https://10.32.1.12:2379   false' \
        '10.32.1.12   5d0d12a43b2d2c28   small-cp-1   https://10.32.1.10:2380   https://10.32.1.10:2379   false' \
        '10.32.1.12   b36f45d78382d38a   small-cp-3   https://10.32.1.13:2380   https://10.32.1.13:2379   false'
    else
      printf '%s\n' \
        'NODE         MEMBER             DB SIZE   IN USE           LEADER             RAFT INDEX   RAFT TERM   RAFT APPLIED INDEX   LEARNER   PROTOCOL   STORAGE   ERRORS' \
        '10.32.1.12   408acb80a68a62b4   40 MB     39 MB (99.35%)   5d0d12a43b2d2c28   5085         2           5085                 false     3.7.4      3.7.0     '
    fi
  }
  e2e_lost3_members_are small-cp-2 small-cp-3 small-cp-1
  run e2e_lost3_members_are small-cp-2 small-cp-3
  [ "$status" -ne 0 ]
  [ "$(e2e_lost3_leader)" = small-cp-1 ]
}

@test "lost3 refuses a silent survivor, an answering lost control plane and a domain that is still there" {
  source "$repo/tests/e2e/lib.sh"
  source "$repo/tests/e2e/lost3.sh"
  L_DEAD=small-cp-1 L_DEAD_IP=10.32.1.10 L_KEEP_IPS=(10.32.1.12 10.32.1.13) L_ADDRS=(192.0.2.1)
  e2e_adopter() {
    [[ " $silent " == *" $5 "* ]] || printf 'NODE MEMBER\n%s id\n' "$5"
  }
  e2e_runbook() {
    case $1 in
      *virsh*)
        echo "$domstate"
        [[ $domstate != *"failed to get domain"* ]]
        ;;
      *"etcd status"*) [[ " $silent " != *" $(awk '{ print $3 }' <<<"$1") "* ]] ;;
    esac
  }
  silent=10.32.1.10 domstate="error: failed to get domain 'small-cp-1'"
  e2e_lost3_only_survivors_answer
  e2e_lost3_checks
  silent="10.32.1.10 10.32.1.13"
  run e2e_lost3_only_survivors_answer
  [ "$status" -ne 0 ]
  run e2e_lost3_checks
  [[ $status -ne 0 && $output == *"10.32.1.13 does not answer"* ]]
  silent=
  run e2e_lost3_only_survivors_answer
  [ "$status" -ne 0 ]
  run e2e_lost3_checks
  [[ $status -ne 0 && $output == *"small-cp-1 answers an etcd status"* ]]
  silent=10.32.1.10 domstate=running
  run e2e_lost3_checks
  [[ $status -ne 0 && $output == *"the host still has small-cp-1"* ]]
}

@test "the move accepts two members a few raft entries apart, and refuses one that does not answer or is far behind" {
  source "$repo/tests/e2e/move.sh"
  header='NODE         MEMBER             DB SIZE   IN USE           LEADER             RAFT INDEX   RAFT TERM   RAFT APPLIED INDEX   LEARNER   PROTOCOL   STORAGE   ERRORS'
  e2e_adopter() {
    printf '%s\n' "$header"
    [[ -z $first ]] || echo "10.32.1.12   3fb11b8a133dd306   41 MB   17 MB (41.75%)   5d0d12a43b2d2c28   $first   2   $first   false   3.7.4   3.7.0     "
    [[ -z $second ]] || echo "10.32.1.10   5d0d12a43b2d2c28   41 MB   17 MB (41.76%)   5d0d12a43b2d2c28   $second   2   $second   false   3.7.4   3.7.0     "
  }
  first=8231 second=8233
  e2e_move_raft_close 10.32.1.10,10.32.1.12
  first=8231 second=
  run e2e_move_raft_close 10.32.1.10,10.32.1.12
  [ "$status" -ne 0 ]
  first=8231 second=9000
  run e2e_move_raft_close 10.32.1.10,10.32.1.12
  [ "$status" -ne 0 ]
}

@test "the two servers have different addresses and a switch in the same namespace" {
  source "$repo/tests/e2e/lib.sh"
  E2E_GATEWAY=192.0.2.17/28 E2E_NS=e2e-x-123456 E2E_WORK=$BATS_TEST_TMPDIR
  e2e_select_host small-host
  [ "$E2E_HOST_ADDRESS" = 192.0.2.21 ]
  e2e_select_host small-host-2
  [ "$E2E_HOST_ADDRESS" = 192.0.2.22 ]
  cat >"$stub/autark8s-dev" <<'STUB'
#!/usr/bin/env bash
echo "$*" >>"$STUB_LOG"
if [[ ! -f $STUB_LOG.first ]]; then
  touch "$STUB_LOG.first"
  echo "gateways overlap" >&2
  exit 1
fi
echo '{"id":"vsw-test"}'
STUB
  e2e_switch
  [ "$E2E_SWITCH" = vsw-test ]
  [ "$E2E_GATEWAY" = 192.0.2.17/28 ]
  [ "$(rg -c "vswitch create --namespace $E2E_NS --vlan 4000" "$STUB_LOG")" = 2 ]
}

@test "nodes must include both expected machines with Ready true" {
  source "$repo/tests/e2e/cluster.sh"
  kubectl() { echo "$nodes"; }
  nodes='{"items":[]}'
  run e2e_nodes_ready
  [ "$status" -ne 0 ]
  nodes=$(jq -n '{items: ["small-cp-1","small-worker-1"] | map({metadata:{name:.},status:{conditions:[{type:"Ready",status:"True"}]}})}')
  e2e_nodes_ready
  nodes=$(jq '.items[1].status.conditions[0].status = "Unknown"' <<<"$nodes")
  run e2e_nodes_ready
  [ "$status" -ne 0 ]
  nodes=$(jq 'del(.items[1])' <<<"$nodes")
  run e2e_nodes_ready
  [ "$status" -ne 0 ]
}

@test "a missing, suspended, stale or unready Flux layer cannot pass" {
  source "$repo/tests/e2e/cluster.sh"
  kubectl() { echo "$layers"; }
  ready=$(jq -n '{items:["apps","infra-configs","infra-controllers","autark8s","flux-system"] | map({metadata:{name:.,generation:2},status:{observedGeneration:2,conditions:[{type:"Ready",status:"True"}]}})}')
  layers=$ready
  e2e_layers_ready
  for change in 'del(.items[0])' '.items[0].spec.suspend=true' '.items[0].status.observedGeneration=1' '.items[0].status.conditions[0].status="False"'; do
    layers=$(jq "$change" <<<"$ready")
    run e2e_layers_ready
    [ "$status" -ne 0 ]
  done
}

@test "an installation failure on either host fails the pair" {
  source "$repo/tests/e2e/lib.sh"
  e2e_install_host() {
    echo "$1" >>"$STUB_LOG"
    [[ $1 != "$failed_host" ]]
  }
  for failed_host in small-host small-host-2; do
    run bash -ec "$(declare -f e2e_install_pair e2e_install_host); E2E_HOSTS=(small-host small-host-2); failed_host=$failed_host; e2e_install_pair"
    [ "$status" -eq 1 ]
  done
  failed_host=none
  e2e_install_pair
  rg -qx small-host "$STUB_LOG"
  rg -qx small-host-2 "$STUB_LOG"
}

@test "the API record must resolve to the control plane host" {
  source "$repo/tests/e2e/lib.sh"
  E2E_HOST_ADDRESS=192.0.2.21
  getent() { echo "$answer STREAM $2"; }
  answer=192.0.2.21
  e2e_api_resolves api.small.example.test
  answer=192.0.2.22
  run e2e_api_resolves api.small.example.test
  [ "$status" -ne 0 ]
}

@test "host refuses a server build without vSwitch support" {
  [[ $host_tools == true ]] || skip "the host stage runs on Linux with its tools installed"
  run env STUB_NO_SWITCH=1 "$repo/tests/e2e/run" host
  [ "$status" -eq 1 ]
  [[ "$output" == *"vSwitch support"* ]]
  run rg -q "namespace create" "$STUB_LOG"
  [ "$status" -eq 1 ]
}
