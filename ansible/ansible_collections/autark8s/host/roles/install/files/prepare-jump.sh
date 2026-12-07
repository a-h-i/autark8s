#!/bin/sh
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Usage: prepare-jump.sh <tree> <kernel arguments>
#
# Runs on the server, in a folder in memory that holds the kickstart as ks.in.
# Installs kexec-tools with apt-get where kexec is missing.
# Makes an SSH host key for the installer and puts it in the kickstart, fetches
# the installer's kernel and initrd from the tree and checks them against the
# tree's .treeinfo, packs the kickstart into the initrd, and loads both with
# kexec. Prints the key's public half as its last line.
set -eu
tree=$1
arguments=$2
umask 077

# A rescue system can lack kexec; where it has apt-get, its package is installed.
if ! command -v kexec >/dev/null 2>&1; then
  export DEBIAN_FRONTEND=noninteractive
  { apt-get update -q && apt-get install -y -q kexec-tools; } >&2 || {
    echo "kexec isn't on the server, and apt-get could not install kexec-tools" >&2
    exit 1
  }
fi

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

# The kernel reads an uncompressed archive only at an offset that is a multiple of four; zero bytes may precede it.
echo ks.cfg | cpio --quiet -o -H newc >ks.cpio
pad=$(((4 - $(wc -c <initrd.img) % 4) % 4))
{
  cat initrd.img
  [ "$pad" -eq 0 ] || head -c "$pad" /dev/zero
  cat ks.cpio
} >initrd-ks.img
rm -f ks.cfg ks.cpio initrd.img
kexec -l vmlinuz --initrd=initrd-ks.img \
  --command-line="inst.ks=file:/ks.cfg inst.repo=$tree inst.sshd inst.nosave=all_ks inst.text inst.noninteractive $arguments"
echo "AUTARK8S-INSTALLER-HOSTKEY $(cut -d' ' -f1,2 installer_key.pub)"
