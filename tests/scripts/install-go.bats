#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for images/install-go. A curl stub on PATH stands in for the download, with a tarball made for the
# test; the https test runs the real curl.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  mkdir -p "$BATS_TEST_TMPDIR/src/go" "$BATS_TEST_TMPDIR/prefix" "$BATS_TEST_TMPDIR/bin"
  echo go1.0.0 >"$BATS_TEST_TMPDIR/src/go/VERSION"
  tar -czf "$BATS_TEST_TMPDIR/go.tar.gz" -C "$BATS_TEST_TMPDIR/src" go
  sum=$(sha256sum <"$BATS_TEST_TMPDIR/go.tar.gz" | cut -d' ' -f1)
  echo 'go = "1.0.0"' >"$BATS_TEST_TMPDIR/mise.toml"
  url=https://go.invalid/go1.0.0.linux-amd64.tar.gz
}

stub_curl() {
  cat >"$BATS_TEST_TMPDIR/bin/curl" <<STUB
#!/usr/bin/env bash
while [[ \$1 != --output ]]; do shift; done
cp "$BATS_TEST_TMPDIR/go.tar.gz" "\$2"
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/curl"
  PATH=$BATS_TEST_TMPDIR/bin:$PATH
}

# lock SHA256: a mise.lock whose linux-x64 Go is at $url, among other platforms'.
lock() {
  cat >"$BATS_TEST_TMPDIR/mise.lock" <<LOCK
[tools.go."platforms.linux-x64"]
checksum = "sha256:$1"
url = "$url"

[tools.go."platforms.linux-x64-musl"]
checksum = "sha256:$(printf '%064d' 0)"
url = "https://go.invalid/musl"
LOCK
}

install_go() {
  run "$repo/images/install-go" "$BATS_TEST_TMPDIR/mise.toml" "$BATS_TEST_TMPDIR/mise.lock" "$BATS_TEST_TMPDIR/prefix"
}

# refused MESSAGE: the run failed saying it, and installed nothing.
refused() {
  [ "$status" -ne 0 ]
  [[ $output == *"$1"* ]]
  [ ! -e "$BATS_TEST_TMPDIR/prefix/go" ]
}

@test "installs the tarball the lock names" {
  stub_curl
  lock "$sum"
  install_go
  [ "$status" -eq 0 ]
  [ "$(cat "$BATS_TEST_TMPDIR/prefix/go/VERSION")" = go1.0.0 ]
}

@test "installs nothing when the tarball's checksum differs" {
  stub_curl
  lock "$(printf '%064d' 0)"
  install_go
  refused "does not match"
}

@test "installs nothing when the lock's Go is not the version mise.toml pins" {
  stub_curl
  lock "$sum"
  echo 'go = "1.0.1"' >"$BATS_TEST_TMPDIR/mise.toml"
  install_go
  refused "not the Go"
}

@test "installs nothing when the lock has two linux-x64 entries" {
  stub_curl
  lock "$sum"
  cp "$BATS_TEST_TMPDIR/mise.lock" "$BATS_TEST_TMPDIR/once"
  cat "$BATS_TEST_TMPDIR/once" >>"$BATS_TEST_TMPDIR/mise.lock"
  install_go
  refused "2 entries"
}

@test "downloads over https only" {
  url=file://$BATS_TEST_TMPDIR/go1.0.0.linux-amd64.tar.gz
  cp "$BATS_TEST_TMPDIR/go.tar.gz" "${url#file://}"
  lock "$sum"
  install_go
  refused 'Protocol "file"'
}
