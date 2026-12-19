#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for scripts/build-adi-archives, which builds the RFC 2136 driver with the real go.

load linux-only

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  out=$BATS_TEST_TMPDIR/out
}

@test "writes a driver's archive per os and arch, whose binary tells the version, and the checksums" {
  linux_only "it runs the linux/amd64 binary and GNU sha256sum"
  run "$repo/scripts/build-adi-archives" adi/drivers/rfc2136/v0.0.1 "$out"
  [ "$status" -eq 0 ]
  for t in linux-amd64 linux-arm64 darwin-amd64 darwin-arm64; do
    [ "$(tar -tzf "$out/autark8s-dns-rfc2136-0.0.1-$t.tar.gz" | sed 's|/$||')" = "bin
bin/autark8s-dns-rfc2136" ]
  done
  [ "$(cut -d' ' -f3 "$out/SHA256SUMS")" = "autark8s-dns-rfc2136-0.0.1-darwin-amd64.tar.gz
autark8s-dns-rfc2136-0.0.1-darwin-arm64.tar.gz
autark8s-dns-rfc2136-0.0.1-linux-amd64.tar.gz
autark8s-dns-rfc2136-0.0.1-linux-arm64.tar.gz" ]
  (cd "$out" && sha256sum --quiet -c SHA256SUMS)
  tar -xzf "$out/autark8s-dns-rfc2136-0.0.1-linux-amd64.tar.gz" -C "$BATS_TEST_TMPDIR"
  [[ $("$BATS_TEST_TMPDIR/bin/autark8s-dns-rfc2136" version </dev/null) == *'"driverVersion":'*'"0.0.1"'* ]]
}

@test "two builds of one tag give the same archives" {
  "$repo/scripts/build-adi-archives" adi/drivers/rfc2136/v0.0.1 "$out/first"
  "$repo/scripts/build-adi-archives" adi/drivers/rfc2136/v0.0.1 "$out/second"
  diff "$out/first/SHA256SUMS" "$out/second/SHA256SUMS"
}

@test "refuses a tag that is not a driver's, and a driver that is not there" {
  for tag in adi/bridge/v0.1.0 adi/drivers/rfc2136/v0.1 v0.1.0; do
    run "$repo/scripts/build-adi-archives" "$tag" "$out"
    [ "$status" -eq 1 ]
    [[ $output == *"$tag is not adi/drivers/<driver>/vX.Y.Z"* ]]
  done
  run "$repo/scripts/build-adi-archives" adi/drivers/nope/v0.1.0 "$out"
  [ "$status" -eq 1 ]
  [[ $output == *"there is no driver adi/drivers/nope"* ]]
  [ ! -e "$out" ]
}
