#!/bin/sh
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Usage: prepare-jump.sh <tree> <kernel arguments>
#
# Runs on the server, in a folder in memory that holds the kickstart as ks.in.
# Needs kexec, curl, cpio, sha256sum and ssh-keygen on the server; it installs nothing.
# Makes an SSH host key for the installer and puts it in the kickstart, fetches
# the installer's kernel and initrd from the tree and checks them against the
# tree's .treeinfo, packs the kickstart into the initrd, with a hook that removes the
# installer's rules for a drive labelled OEMDRV, and loads both with kexec.
# Prints the key's public half as its last line.
set -eu
tree=$1
arguments=$2
umask 077

ssh-keygen -q -t ed25519 -N '' -C installer -f installer_key
while IFS= read -r line; do
  if [ "$line" = "@INSTALLER_HOST_KEY@" ]; then
    cat installer_key
  else
    printf '%s\n' "$line"
  fi
done <ks.in >ks.cfg
rm -f ks.in installer_key

curl -fsS --retry 3 -o treeinfo "$tree/.treeinfo"
for file in vmlinuz initrd.img; do
  curl -fsS --retry 3 -o "$file" "$tree/images/pxeboot/$file"
  sum=$(sed -n "s|^images/pxeboot/$file = sha256:||p" treeinfo)
  [ -n "$sum" ] || {
    echo "install: $tree/.treeinfo has no sha256 for images/pxeboot/$file" >&2; exit 1
  }
  echo "$sum  $file" | sha256sum -c - >/dev/null \
    || {
      echo "install: images/pxeboot/$file does not match its checksum in $tree/.treeinfo" >&2; exit 1
    }
done

# Sorts after the installer's own pre-trigger hooks, which write the rules, and runs before udev is told of the drives.
hook=usr/lib/dracut/hooks/pre-trigger/99-autark8s-no-oemdrv.sh
mkdir -p "${hook%/*}"
cat >"$hook" <<'HOOK'
#!/usr/bin/bash
command -v die >/dev/null || . /lib/dracut-lib.sh
for autark8s_file in /etc/udev/rules.d/*.rules; do
    [ -f "$autark8s_file" ] && sed -i '/OEMDRV/d' "$autark8s_file"
done
unset autark8s_file
if grep -rqs OEMDRV /etc/udev/rules.d /run/udev/rules.d; then
    die "autark8s: a udev rule still reads a drive labelled OEMDRV, which the install never does"
fi
HOOK
chmod 755 "$hook"

# The kernel reads an uncompressed archive only at an offset that is a multiple of four; zero bytes may precede it.
echo ks.cfg | cpio --quiet -o -H newc >ks.cpio
# An archive of its own, at a multiple of four too: cpio fills ks.cpio up to a multiple of 512.
# It names no folder: one would give the initrd's own folder this umask's mode.
echo "$hook" | cpio --quiet -o -H newc >hook.cpio
pad=$(((4 - $(wc -c <initrd.img) % 4) % 4))
{
  cat initrd.img
  [ "$pad" -eq 0 ] || head -c "$pad" /dev/zero
  cat ks.cpio hook.cpio
} >initrd-ks.img
rm -rf ks.cfg ks.cpio hook.cpio initrd.img usr
kexec -l vmlinuz --initrd=initrd-ks.img \
  --command-line="inst.ks=file:/ks.cfg inst.repo=$tree inst.sshd inst.nosave=all_ks inst.text inst.noninteractive $arguments"
echo "AUTARK8S-INSTALLER-HOSTKEY $(cut -d' ' -f1,2 installer_key.pub)"
