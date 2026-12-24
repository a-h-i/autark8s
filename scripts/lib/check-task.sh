# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Sourced by the tasks of mise-tasks/check/, each of which defines check_<name> and ends with `run_check <name> "$@"`.

check_repo=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd -P)
# shellcheck source=cli/internal/check/home/lib/lib.sh
source "$check_repo/cli/internal/check/home/lib/lib.sh"

# What the checks' tools take from the environment, which no cache key holds.
check_environment='^(HADOLINT_|ANSIBLE_|YAMLLINT_|BUF_|TF_|TOFU_|TALOS|AUTARK8S_|SOPS_)|^(GOFLAGS|GOTOOLCHAIN|GOOS|GOARCH|CGO_ENABLED|GOEXPERIMENT|GOWORK|GODEBUG|GOFIPS140|GOAMD64|GOARM64)$'

# clear_environment <name>: unsets it for check_<name>, but for what our own scripts set.
clear_environment() {
  local variable
  for variable in $(compgen -e); do
    [[ $variable =~ $check_environment ]] || continue
    case $variable in
      TF_PLUGIN_CACHE_DIR) continue ;;
      # Only where no pass is stored: the format check has none, and mise stores none with a cached dependency skipped.
      ANSIBLE_COLLECTIONS_PATH) [[ $1 != format && ,${MISE_TASK_SKIP:-}, != *,ansible-deps,* ]] || continue ;;
    esac
    unset "$variable"
  done
  # Go reads its `go env -w` file unless told not to.
  export GOENV=off
}

# run_check [--away] <name> [<tree>]: runs check_<name> on the tree, the repository by default, in the tree, or with
# --away in an empty folder. The pass of the repository is written to .cache/check/<name>.
run_check() {
  local away='' status=0
  if [[ $1 == --away ]]; then
    away=$(mktemp -d) || exit 1
    shift
  fi
  REPO_ROOT=${2:-$check_repo}
  export REPO_ROOT
  # A cached task checks the files mise keys it on, so it lists no folder itself.
  if [[ -z ${2:-} && -n ${TRACED_SOURCE_FILES:-} ]]; then
    # shellcheck disable=SC2329
    check_files() { cat -- "$TRACED_SOURCE_FILES"; }
  fi
  clear_environment "$1"
  cd -- "${away:-$REPO_ROOT}" || exit 1
  "check_${1//-/_}" || status=1
  [[ -z $away ]] || rm -rf -- "$away"
  ((status == 0)) || exit 1
  [[ -n ${2:-} ]] || { mkdir -p "$REPO_ROOT/.cache/check" && echo passed >"$REPO_ROOT/.cache/check/$1"; }
}
