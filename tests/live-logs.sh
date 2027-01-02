# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Source this file and call live_logs <proof name> before setup. A later exit trap calls finish_logs <status> last.
# shellcheck shell=bash

live_logs() {
  local parent=${XDG_STATE_HOME:-$HOME/.local/state}/autark8s/tests/$1
  umask 077
  mkdir -p "$parent" || return 1
  logs=$(mktemp -d "$parent/running-XXXXXXXX") || return 1
  export logs
  exec {report}>&1 >>"$logs/run.log" 2>&1
  trap 'finish_logs $?' EXIT
}

finish_logs() {
  local status=$1 parent=${logs%/*} failed old
  trap - EXIT
  if ((status == 0)) && rm -rf -- "$logs"; then exit 0; fi
  failed=$parent/failed-$(date +%s%N)-${logs##*-}
  if mv -- "$logs" "$failed"; then
    logs=$failed
    local -a completed=("$parent"/failed-*)
    while ((${#completed[@]} > 3)); do
      old=${completed[0]}
      [[ $old == "$logs" ]] || rm -rf -- "$old"
      completed=("${completed[@]:1}")
    done
  fi
  echo "private logs: $logs" >&"$report"
  ((status != 0)) || status=1
  exit "$status"
}

run_reported() {
  local stream status=0
  exec {stream}> >(tee -a "$logs/report" >&"$report") || return 1
  writer=$!
  "$@" >&"$stream" &
  watcher=$!
  exec {stream}>&-
  stream=
  wait "$watcher" || status=$?
  watcher=
  wait "$writer" || status=1
  writer=
  return "$status"
}
