# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Checks that generated init dashboards match the canonical dashboard tree.
check_dashboard_assets() {
  local gen=$REPO_ROOT/scripts/dashboard-assets out
  [[ -f $gen ]] || return 0
  if ! out=$("$gen" --check 2>&1); then
    echo "dashboard assets: not what scripts/dashboard-assets generates; run 'scripts/dashboard-assets'"
    sed 's/^/  /' <<<"$out"
    return 1
  fi
}
