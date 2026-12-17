# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Loaded by the tests that run host code here (`load linux-only`).

# linux_only <why>: skips the test unless this machine has Linux, as a host and the rescue system do.
linux_only() {
  [ "$(uname -s)" = Linux ] || skip "$1"
}
