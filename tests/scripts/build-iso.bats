#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for tofu/modules/talos-vm/build-iso.sh, the config ISO builder.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  command -v xorriso >/dev/null || skip "xorriso is not installed"
  script=${BUILD_ISO:-$repo/tofu/modules/talos-vm/build-iso.sh}
  out=$BATS_TEST_TMPDIR/build/t-w-1
}

@test "build-iso.sh writes an ISO labelled metal-iso holding config.yaml" {
  TALOS_CONFIG=$'version: v1alpha1\nmachine:\n  type: worker\n' run "$script" "$out"
  [ "$status" -eq 0 ]
  run xorriso -indev "$out/config.iso" -pvd_info
  [[ "$output" == *"Volume Id    : metal-iso"* ]]
  xorriso -osirrox on -indev "$out/config.iso" -extract /config.yaml "$BATS_TEST_TMPDIR/config.yaml" 2>/dev/null
  [ "$(cat "$BATS_TEST_TMPDIR/config.yaml")" = $'version: v1alpha1\nmachine:\n  type: worker' ]
}

@test "build-iso.sh leaves only the ISO behind" {
  TALOS_CONFIG='version: v1alpha1' run "$script" "$out"
  [ "$status" -eq 0 ]
  [ "$(ls -A "$out")" = "config.iso" ]
}

@test "build-iso.sh refuses an empty config" {
  TALOS_CONFIG='' run "$script" "$out"
  [ "$status" -ne 0 ]
  [ ! -e "$out/config.iso" ]
}
