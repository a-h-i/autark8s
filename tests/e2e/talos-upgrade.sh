#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# shellcheck source=tests/live-logs.sh
source "$E2E_ROOT/tests/live-logs.sh"
# shellcheck source=dev-platform/tests/lib/live-lock.sh
source "$E2E_ROOT/dev-platform/tests/lib/live-lock.sh"

die() { e2e_die "$@"; }

e2e_talos_preflight() {
  local mask
  [[ -f $live_lock ]] || e2e_die "missing installed live lock $live_lock"
  take_live_lock
  "$E2E_ROOT/scripts/test-slice" --run true || e2e_die "a fresh scope is required"
  e2e_host_preflight
  trap 'exit 130' INT TERM
  mask=$(umask)
  live_logs talos-upgrade || e2e_die "could not open private logs"
  umask "$mask"
}

e2e_talos_from() {
  local cluster=$E2E_PROJECT/topology/clusters/small.yaml
  go build -C "$E2E_ROOT/tests" -o "$E2E_WORK/talos-upgrade" ./talos-upgrade
  yq -o=json '.' "$cluster" >"$E2E_WORK/layout.json"
  yq -i '.talos_version = strenv(TALOS_FROM)' "$cluster"
  git -C "$E2E_PROJECT" add -A
}

e2e_talos_target() {
  local cluster=$E2E_PROJECT/topology/clusters/small.yaml
  local target
  target=$(yq -er .talos_version "$E2E_WORK/layout.json")
  TARGET=$target yq -i '.talos_version = strenv(TARGET)' "$cluster"
  e2e_push "Upgrade Talos to $target"
}

e2e_talos_stage() {
  e2e_step talos-target "$E2E_WORK/talos-target.log" e2e_talos_target
  e2e_select_host small-host-2
  export E2E_ROOT E2E_ADOPTER E2E_HOST_ADDRESS E2E_WORK E2E_PROJECT KUBECONFIG TALOSCONFIG
  TALOSCONFIG=$(e2e_adopter autark8s cluster talosconfig small)
  run_reported "$E2E_ROOT/scripts/test-slice" --run "$E2E_WORK/talos-upgrade" observe "$E2E_ROOT/tests/e2e/talos-page"
}

e2e_talos_stop() {
  if [[ -n ${watcher:-} ]]; then
    kill -TERM "$watcher" 2>/dev/null || true
    wait "$watcher" || true
  fi
  if [[ -n ${stream:-} ]]; then exec {stream}>&-; fi
  if [[ -n ${writer:-} ]]; then wait "$writer" || true; fi
}
