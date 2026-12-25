# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Loaded by the tests that wait for what another process does (`load wait_for`).

# wait_for <command...>: true once the command is, within 20 seconds.
wait_for() {
  local _
  for _ in $(seq 200); do
    "$@" && return
    sleep 0.1
  done
  return 1
}
