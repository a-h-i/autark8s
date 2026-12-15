#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for ansible/ansible_collections/autark8s/host/roles/install/files/prepare-jump.sh: the initrd and the jump it leaves in the folder.
# curl is a stub that serves a tree with an initrd of the length a test asks for.

setup() {
  repo=$(cd "$BATS_TEST_DIRNAME/../.." && pwd -P)
  work=$BATS_TEST_TMPDIR/work
  stubs=$BATS_TEST_TMPDIR/bin
  mkdir -p "$work" "$stubs" "$BATS_TEST_TMPDIR/tree/images/pxeboot"
  cat >"$stubs/curl" <<'STUB'
#!/bin/sh
while [ $# -gt 2 ]; do
  [ "$1" = -o ] && out=$2
  shift
done
cp "$TREE_DIR/${2#http://tree/}" "$out"
STUB
  chmod +x "$stubs/curl"
}

# tree <initrd bytes>: a tree whose initrd has that many bytes, none of them zero.
tree() {
  local dir=$BATS_TEST_TMPDIR/tree
  echo kernel >"$dir/images/pxeboot/vmlinuz"
  head -c "$1" /dev/zero | tr '\0' x >"$dir/images/pxeboot/initrd.img"
  kernel_sum=$(sha256sum <"$dir/images/pxeboot/vmlinuz" | cut -d' ' -f1)
  initrd_sum=$(sha256sum <"$dir/images/pxeboot/initrd.img" | cut -d' ' -f1)
}

# prepare <initrd bytes> [kernel sum [initrd sum]]: runs the script in a folder that holds ks.cpio, against such a tree.
prepare() {
  tree "$1"
  printf 'the archive' >"$work/ks.cpio"
  cd "$work" || return
  PATH=$stubs:$PATH TREE_DIR=$BATS_TEST_TMPDIR/tree run sh "$repo/ansible/ansible_collections/autark8s/host/roles/install/files/prepare-jump.sh" \
    http://tree "${2:-$kernel_sum}" "${3:-$initrd_sum}" "console=ttyS0 inst.ip=dhcp"
}

# archive_start <file> <initrd bytes>: where the archive after the initrd starts; fails unless only zero bytes lie between.
archive_start() {
  python3 -c '
import sys
data = open(sys.argv[1], "rb").read()
size = int(sys.argv[2])
start = data.index(b"the archive", size)
sys.exit(1) if data[size:start].strip(b"\0") else print(start)' "$1" "$2"
}

@test "the kickstart's archive starts at a multiple of four, after zero bytes only, whatever the initrd's length" {
  for bytes in 8 9 10 11; do
    prepare "$bytes"
    [ "$status" -eq 0 ]
    start=$(archive_start "$work/initrd-ks.img" "$bytes")
    [ $((start % 4)) -eq 0 ]
    [ "$start" -lt $((bytes + 4)) ]
  done
}

@test "the folder keeps the initrd with the archive, the kernel, the arguments and a jump, and nothing else" {
  prepare 8
  [ "$status" -eq 0 ]
  [ -z "$output" ]
  [ "$(cd "$work" && echo *)" = "cmdline initrd-ks.img jump vmlinuz" ]
  [ "$(cat "$work/cmdline")" = "inst.ks=file:/ks.cfg inst.repo=http://tree inst.sshd inst.nosave=all_ks inst.text inst.noninteractive console=ttyS0 inst.ip=dhcp" ]
  [ "$(cat "$work/jump")" = 'exec kexec -f -i vmlinuz --initrd=initrd-ks.img --command-line="$(cat cmdline)"' ]
}

@test "a kernel that does not match its checksum stops the script before it writes the jump" {
  prepare 8 "$(printf 'a%.0s' $(seq 64))"
  [ "$status" -ne 0 ]
  [ "$output" = "install: images/pxeboot/vmlinuz does not match the checksum the workstation read from http://tree/.treeinfo" ]
  [ ! -e "$work/jump" ]
}

@test "an initrd that does not match its checksum stops the script before it writes the jump" {
  prepare 8 "" "$(printf 'b%.0s' $(seq 64))"
  [ "$status" -ne 0 ]
  [ "$output" = "install: images/pxeboot/initrd.img does not match the checksum the workstation read from http://tree/.treeinfo" ]
  [ ! -e "$work/jump" ]
  [ -e "$work/ks.cpio" ]
}
