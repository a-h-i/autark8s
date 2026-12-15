#!/bin/sh
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Usage: prepare-jump.sh <tree> <sha256 of vmlinuz> <sha256 of initrd.img> <kernel arguments>
#
# Runs on the server, in a folder in memory that holds the kickstart's archive as ks.cpio.
# Needs curl and sha256sum on the server, and kexec for the jump it writes; it installs nothing.
# Fetches the installer's kernel and initrd from the tree, checks them against the sums
# the workstation read from the tree's .treeinfo, appends the archive to the initrd, and
# writes the kernel arguments to cmdline and the call that jumps to the file jump.
set -eu
tree=$1
kernel_sum=$2
initrd_sum=$3
arguments=$4
umask 077

for file in vmlinuz initrd.img; do
  curl -fsS --retry 3 -o "$file" "$tree/images/pxeboot/$file"
done
echo "$kernel_sum  vmlinuz" | sha256sum -c - >/dev/null 2>&1 || {
  echo "install: images/pxeboot/vmlinuz does not match the checksum the workstation read from $tree/.treeinfo" >&2
  exit 1
}
echo "$initrd_sum  initrd.img" | sha256sum -c - >/dev/null 2>&1 || {
  echo "install: images/pxeboot/initrd.img does not match the checksum the workstation read from $tree/.treeinfo" >&2
  exit 1
}

# The kernel reads an uncompressed archive only at an offset that is a multiple of four; zero bytes may precede it.
pad=$(((4 - $(wc -c <initrd.img) % 4) % 4))
{
  cat initrd.img
  [ "$pad" -eq 0 ] || head -c "$pad" /dev/zero
  cat ks.cpio
} >initrd-ks.img
rm -f ks.cpio initrd.img
printf '%s\n' "inst.ks=file:/ks.cfg inst.repo=$tree inst.sshd inst.nosave=all_ks inst.text inst.noninteractive $arguments" >cmdline
cat >jump <<'JUMP'
exec kexec -f -i vmlinuz --initrd=initrd-ks.img --command-line="$(cat cmdline)"
JUMP
