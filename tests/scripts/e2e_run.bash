# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.
# shellcheck shell=bash
# shellcheck disable=SC2034 # the test files read these.

# What the e2e-* tasks in mise-tasks/tests/develop-platform share: a stub autark8s-dev that records its calls, and hosts that answer from files.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../../.." && pwd -P)
  # What a tool looks for in the working folder is not looked for in the repository.
  cd "$BATS_TEST_TMPDIR" || return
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
  # Stamped with the checkout's git status, a build would read every file of it.
  export GOFLAGS=-buildvcs=false
  cat >"$stub/autark8s-dev" <<'STUB'
#!/usr/bin/env bash
echo "$*" >>"$STUB_LOG"
if [[ ${!#} == --help ]]; then
  # As a build without help for each command answers: the whole text, on stderr.
  order="--description <file>"
  [[ -z ${STUB_OLD:-} ]] || order="--memory <size>"
  echo "  server create [--namespace <name>] [--name <name>] [$order] --image <path-or-https-url> [--image-checksum <hex>] [--address <address>] [--ssh-key <public key file> ...] [--resolver <address>] [--no-wait] [--json]" >&2
  [[ -n ${STUB_NO_SWITCH:-} ]] || echo "vswitch create vswitch attach" >&2
  [[ -n ${STUB_NO_CLUSTER:-} ]] || echo "service show dns|git|acme|s3|registry|oidc user add" >&2
  exit 0
fi
case "$1 $2" in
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
  "namespace rm")
    [[ -z ${STUB_HANG_RM:-} ]] || exec sleep 10
    [[ $3 != "${STUB_FAIL_RM:-}" ]]
    ;;
  "service start")
    [[ -z ${STUB_HANG_START:-} ]] || exec sleep 10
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

require_cluster_tools() {
  [[ $host_tools == true ]] || skip "the cluster stage needs Linux and its tools"
  local tool
  for tool in flux kubectl dig nsupdate; do
    command -v "$tool" >/dev/null || skip "$tool is not installed"
  done
}

# A host for step 1 of the recovery pages: ssh runs the command in a shell of its own, and virsh prints what the host's folder holds.
step1_hosts() {
  cat >"$stub/ssh" <<'STUB'
#!/usr/bin/env bash
host=${1#root@}
shift
[[ $host != "${STUB_SILENT:-}" ]] || exit 255
cd "$BATS_TEST_TMPDIR/hosts/$host" && exec bash -c "$*"
STUB
  cat >"$stub/virsh" <<'STUB'
#!/usr/bin/env bash
[[ "${PWD##*/} $1" != "${STUB_FAIL:-}" ]] || { echo "error: failed to connect to the hypervisor" >&2; exit 1; }
case $1 in
  list) cat vms ;;
  pool-list) printf 'images\nvms\n\n' ;;
  vol-list) cat "pool-$2" ;;
  net-list) cat nets ;;
esac
STUB
  printf '#!/usr/bin/env bash\n[[ "${PWD##*/} lvs" != "${STUB_FAIL:-}" ]] && cat lvs\n' >"$stub/lvs"
  chmod +x "$stub/ssh" "$stub/virsh" "$stub/lvs"
  mkdir -p hosts/192.0.2.4 hosts/192.0.2.5
  # shellcheck disable=SC2329 # tests/e2e calls them
  e2e_host_address() { echo "192.0.2.$1"; }
  # shellcheck disable=SC2329
  e2e_adopter() { "$@"; }
}
