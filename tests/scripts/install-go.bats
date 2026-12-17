#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for images/install-go, with a tarball made for the test behind a file:// URL.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  mkdir -p "$BATS_TEST_TMPDIR/src/go" "$BATS_TEST_TMPDIR/prefix"
  echo go1.0.0 >"$BATS_TEST_TMPDIR/src/go/VERSION"
  tar -czf "$BATS_TEST_TMPDIR/go.tar.gz" -C "$BATS_TEST_TMPDIR/src" go
  sum=$(sha256sum <"$BATS_TEST_TMPDIR/go.tar.gz" | cut -d' ' -f1)
}

# lock SHA256: a mise.lock whose linux-x64 Go is the tarball, among other platforms'.
lock() {
  cat >"$BATS_TEST_TMPDIR/mise.lock" <<LOCK
[tools.go."platforms.linux-x64"]
checksum = "sha256:$1"
url = "file://$BATS_TEST_TMPDIR/go.tar.gz"

[tools.go."platforms.linux-x64-musl"]
checksum = "sha256:$(printf '%064d' 0)"
url = "file:///nowhere"
LOCK
}

@test "installs the tarball the lock names" {
  lock "$sum"
  run "$repo/images/install-go" "$BATS_TEST_TMPDIR/mise.lock" "$BATS_TEST_TMPDIR/prefix"
  [ "$status" -eq 0 ]
  [ "$(cat "$BATS_TEST_TMPDIR/prefix/go/VERSION")" = go1.0.0 ]
}

@test "installs nothing when the tarball's checksum differs" {
  lock "$(printf '%064d' 0)"
  run "$repo/images/install-go" "$BATS_TEST_TMPDIR/mise.lock" "$BATS_TEST_TMPDIR/prefix"
  [ "$status" -eq 1 ]
  [[ $output == *"does not match"* ]]
  [ ! -e "$BATS_TEST_TMPDIR/prefix/go" ]
}
