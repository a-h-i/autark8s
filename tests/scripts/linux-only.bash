# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Loaded by the tests that run server code here (`load linux-only`).

# linux_only <why>: skips the test unless this machine has Linux and the GNU tools, as a server
# and the rescue system do. `uname` alone isn't enough: Chimera Linux, which the BSD-userland job
# runs on, reports Linux and has BSD tools. GNU sed answers --version; BSD sed doesn't.
linux_only() {
  [ "$(uname -s)" = Linux ] && sed --version >/dev/null 2>&1 || skip "$1"
}
