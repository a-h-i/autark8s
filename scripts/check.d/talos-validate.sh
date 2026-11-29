# shellcheck shell=bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Every cluster's rendered machine configs pass `talosctl validate --strict`,
# and the secrets mapping matches talosctl's own (tests/talos/validate.sh).
# Passes when the tree has no such test.
check_talos_validate() {
  [[ -x tests/talos/validate.sh ]] || return 0
  tests/talos/validate.sh
}
