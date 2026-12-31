#!/usr/bin/env bats
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Tests for ansible/ansible_collections/autark8s/host/roles/install/files/prepare-jump.sh: the initrd it hands to kexec.
# curl and kexec are stubs: curl serves a tree with an initrd of the length a test asks for,
# and kexec keeps the initrd it was given.

load linux-only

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
  cat >"$stubs/kexec" <<'STUB'
#!/bin/sh
for a in "$@"; do
  case $a in --initrd=*) cp "${a#--initrd=}" "$KEPT" ;; esac
done
STUB
  chmod +x "$stubs/curl" "$stubs/kexec"
  printf 'text\n@INSTALLER_HOST_KEY@\n' >"$work/ks.in"
}

# tree <initrd bytes>: a tree whose initrd has that many bytes, none of them zero.
tree() {
  local dir=$BATS_TEST_TMPDIR/tree
  echo kernel >"$dir/images/pxeboot/vmlinuz"
  head -c "$1" /dev/zero | tr '\0' x >"$dir/images/pxeboot/initrd.img"
  {
    echo "images/pxeboot/vmlinuz = sha256:$(sha256sum <"$dir/images/pxeboot/vmlinuz" | cut -d' ' -f1)"
    echo "images/pxeboot/initrd.img = sha256:$(sha256sum <"$dir/images/pxeboot/initrd.img" | cut -d' ' -f1)"
  } >"$dir/.treeinfo"
}

# prepare <initrd bytes>: runs the script against such a tree; the initrd kexec got is $kept.
prepare() {
  tree "$1"
  kept=$BATS_TEST_TMPDIR/kept.img
  cd "$work" || return
  PATH=$stubs:$PATH TREE_DIR=$BATS_TEST_TMPDIR/tree KEPT=$kept run sh "$repo/ansible/ansible_collections/autark8s/host/roles/install/files/prepare-jump.sh" http://tree ""
}

# archive_start <file> <initrd bytes>: where the cpio archive after the initrd starts; fails unless only zero bytes lie between.
archive_start() {
  python3 -c '
import sys
data = open(sys.argv[1], "rb").read()
size = int(sys.argv[2])
start = data.index(b"070701", size)
sys.exit(1) if data[size:start].strip(b"\0") else print(start)' "$1" "$2"
}

@test "the kickstart's archive starts at a multiple of four, after zero bytes only, whatever the initrd's length" {
  for bytes in 8 9 10 11; do
    printf 'text\n@INSTALLER_HOST_KEY@\n' >"$work/ks.in"
    prepare "$bytes"
    [ "$status" -eq 0 ]
    start=$(archive_start "$kept" "$bytes")
    [ $((start % 4)) -eq 0 ]
    [ "$start" -lt $((bytes + 4)) ]
  done
}

@test "the kickstart in the initrd holds the installer's host key, and the script prints its public half last" {
  prepare 8
  [ "$status" -eq 0 ]
  [[ "${lines[-1]}" == "AUTARK8S-INSTALLER-HOSTKEY ssh-ed25519 "* ]]
  mkdir "$BATS_TEST_TMPDIR/out"
  (cd "$BATS_TEST_TMPDIR/out" && tail -c +9 "$kept" | cpio --quiet -i)
  grep -q 'BEGIN OPENSSH PRIVATE KEY' "$BATS_TEST_TMPDIR/out/ks.cfg"
}

hook=usr/lib/dracut/hooks/pre-trigger/99-autark8s-no-oemdrv.sh

# unpack: the archive that follows the kickstart's in the initrd, unpacked in $out, with $archive the archive.
unpack() {
  prepare 8
  [ "$status" -eq 0 ]
  out=$BATS_TEST_TMPDIR/out archive=$BATS_TEST_TMPDIR/hook.cpio
  mkdir "$out"
  python3 -I -c '
import sys
data = open(sys.argv[1], "rb").read()
start = data.index(b"070701", data.index(b"TRAILER!!!"))
assert start % 4 == 0
sys.stdout.buffer.write(data[start:])' "$kept" >"$archive"
  (cd "$out" && cpio --quiet -id <"$archive")
}

# run_hook: runs that hook as dracut does, with its `die`, on the rules in $rules in place of udev's.
run_hook() {
  grep -q /etc/udev/rules.d "$out/$hook"
  sed "s|/etc/udev/rules.d|$rules|g" "$out/$hook" >"$BATS_TEST_TMPDIR/hook.sh"
  run bash -c 'die() { echo "$*"; exit 7; }; . "$1"' hook "$BATS_TEST_TMPDIR/hook.sh"
}

# udev_rules: a folder of rules with two for the label OEMDRV and one for a drive the arguments name.
udev_rules() {
  rules=$BATS_TEST_TMPDIR/rules
  named='SUBSYSTEM=="block", KERNEL=="sdb1", RUN+="/sbin/initqueue --settled --onetime --name y y"'
  mkdir "$rules"
  cat >"$rules/90-anaconda.rules" <<RULES
SUBSYSTEM=="block", KERNEL=="disk/by-label/OEMDRV", RUN+="/sbin/initqueue --settled --onetime --name x x"
SUBSYSTEM=="block", SYMLINK=="disk/by-label/OEMDRV", RUN+="/sbin/initqueue --settled --onetime --name x x"
$named
RULES
}

@test "the initrd gets the hook that reads no drive by its label, after the kickstart, and no folder" {
  unpack
  [ "$(cpio --quiet -t <"$archive")" = "$hook" ]
  [[ "$(ls -l "$out/$hook")" == "-rwxr-xr-x"* ]]
}

@test "the hook removes the rules for a drive labelled OEMDRV and keeps the others" {
  linux_only "the hook runs in AlmaLinux's initrd, with GNU sed, and this test runs it here"
  unpack
  udev_rules
  run_hook
  [ "$status" -eq 0 ]
  [ -z "$output" ]
  [ "$(cat "$rules/90-anaconda.rules")" = "$named" ]
}

@test "the hook stops an install whose rule for the label it could not remove" {
  linux_only "the hook runs in AlmaLinux's initrd, with GNU sed, and this test runs it here"
  [ "$(id -u)" -ne 0 ] || skip "root writes to a read-only folder"
  unpack
  udev_rules
  chmod 555 "$rules"
  run_hook
  chmod 755 "$rules"
  [ "$status" -eq 7 ]
  [[ "$output" == *"a udev rule still reads a drive labelled OEMDRV"* ]]
}
