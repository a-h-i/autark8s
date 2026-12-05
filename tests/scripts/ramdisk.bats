#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for autark8s-ramdisk, with stubs of macOS's tools (macos-stubs.bash),
# so they run on Linux too.

load macos-stubs

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  macos_stubs
  export RAMDISK_VOLUMES=$BATS_TEST_TMPDIR/Volumes
  mkdir -p "$RAMDISK_VOLUMES"
  export PATH=$BATS_TEST_TMPDIR/bin:$PATH
}

# mode_of <path>: the permission bits in octal, such as 700 (GNU stat, else BSD stat).
mode_of() {
  stat -c %a "$1" 2>/dev/null || stat -f %Lp "$1"
}

@test "ramdisk makes a 64 MiB RAM disk, erases it as HFS+ autark8s-runtime, sets mode 0700, and says how to use and eject it" {
  run "$repo/autark8s-tools/bin/autark8s-ramdisk"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  grep -qx 'diskutil image attach --noMount ram://131072' "$BATS_TEST_TMPDIR/calls"
  grep -qx 'diskutil erasevolume HFS+ autark8s-runtime /dev/disk4' "$BATS_TEST_TMPDIR/calls"
  [ "$(mode_of "$RAMDISK_VOLUMES/autark8s-runtime")" = 700 ]
  [[ "$output" == *"export XDG_RUNTIME_DIR=$RAMDISK_VOLUMES/autark8s-runtime"* ]]
  [[ "$output" == *"diskutil eject $RAMDISK_VOLUMES/autark8s-runtime"* ]]
}

@test "ramdisk takes a size in MiB" {
  run "$repo/autark8s-tools/bin/autark8s-ramdisk" 256
  [ "$status" -eq 0 ]
  grep -qx 'diskutil image attach --noMount ram://524288' "$BATS_TEST_TMPDIR/calls"
}

@test "ramdisk refuses a size that isn't a whole number of MiB, or extra arguments, before any call" {
  for args in 0 -5 1.5 abc "64 65"; do
    # shellcheck disable=SC2086
    run "$repo/autark8s-tools/bin/autark8s-ramdisk" $args
    [ "$status" -eq 2 ] || {
      echo "$args: $status $output"; return 1
    }
  done
  [ ! -e "$BATS_TEST_TMPDIR/calls" ]
}

@test "ramdisk refuses when the volume already exists, naming it and how to eject it, before any call" {
  mkdir "$RAMDISK_VOLUMES/autark8s-runtime"
  run "$repo/autark8s-tools/bin/autark8s-ramdisk"
  [ "$status" -eq 1 ]
  [[ "$output" == *"$RAMDISK_VOLUMES/autark8s-runtime already exists"*"diskutil eject"* ]]
  [ ! -e "$BATS_TEST_TMPDIR/calls" ]
}

@test "ramdisk refuses on Linux, where XDG_RUNTIME_DIR is tmpfs already, before any call" {
  printf '#!/bin/sh\necho Linux\n' >"$BATS_TEST_TMPDIR/bin/uname"
  run "$repo/autark8s-tools/bin/autark8s-ramdisk"
  [ "$status" -eq 1 ]
  [[ "$output" == *"macOS only"*"tmpfs"* ]]
  [ ! -e "$BATS_TEST_TMPDIR/calls" ]
}

@test "ramdisk ejects the disk when erasing it fails, and fails" {
  STUB_ERASE_FAILS=1 run "$repo/autark8s-tools/bin/autark8s-ramdisk"
  [ "$status" -eq 1 ]
  grep -qx 'diskutil eject /dev/disk4' "$BATS_TEST_TMPDIR/calls"
  [ ! -e "$STUB_STATE/attached" ]
}

@test "ramdisk fails when diskutil can't attach, and erases nothing" {
  STUB_ATTACH_FAILS=1 run "$repo/autark8s-tools/bin/autark8s-ramdisk"
  [ "$status" -eq 1 ]
  if grep -q erasevolume "$BATS_TEST_TMPDIR/calls"; then
    echo "erased"; return 1
  fi
}

# What runtime_dir checks, end to end: the disk ramdisk makes is one it accepts.
@test "runtime_dir accepts the disk ramdisk makes" {
  export STUB_RAM_MOUNT=$RAMDISK_VOLUMES/autark8s-runtime
  run "$repo/autark8s-tools/bin/autark8s-ramdisk"
  [ "$status" -eq 0 ]
  XDG_RUNTIME_DIR=$STUB_RAM_MOUNT run bash -c 'source "$1"; runtime_dir t' _ "$repo/autark8s-tools/lib/lib.sh"
  [ "$status" -eq 0 ] || {
    echo "$output"; return 1
  }
  [ "$output" = "$STUB_RAM_MOUNT/autark8s/t" ]
}

# hdiutil attach and detach are deprecated on recent macOS, and print a warning.
@test "ramdisk calls no deprecated hdiutil command" {
  run "$repo/autark8s-tools/bin/autark8s-ramdisk"
  STUB_ERASE_FAILS=1 RAMDISK_VOLUMES=$BATS_TEST_TMPDIR/other run "$repo/autark8s-tools/bin/autark8s-ramdisk"
  if grep -E '^hdiutil (attach|detach)' "$BATS_TEST_TMPDIR/calls"; then return 1; fi
}
