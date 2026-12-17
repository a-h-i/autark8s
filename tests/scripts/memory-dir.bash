# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Loaded by the tests whose scripts keep decrypted files in memory (`load memory-dir`).

# memory_dir: makes a fresh folder in memory and puts its path in shm_dir, which the test's
# teardown removes. It is on /dev/shm on Linux, and on the disk autark8s-ramdisk makes on macOS;
# without it, the test is skipped.
memory_dir() {
  local memory=/dev/shm
  if [ "$(uname -s)" = Darwin ]; then
    memory=/Volumes/autark8s-runtime
    [ -d "$memory" ] || skip "no RAM disk at $memory: make it with autark8s-ramdisk"
  else
    [[ $(findmnt -no FSTYPE --target "$memory" 2>/dev/null) == tmpfs ]] || skip "$memory is not tmpfs"
  fi
  # shellcheck disable=SC2034  # the test reads it
  shm_dir=$(mktemp -d "$memory/autark8s-test.XXXXXX")
}
