#!/usr/bin/env bash
# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# installimage's post-install step, run in a chroot: an SSH server in the initramfs to unlock an encrypted root.
set -euo pipefail

ifname=$(sed -n 's/^interface-name=//p' /etc/NetworkManager/system-connections/*.nmconnection | head -1)
read -r cidr < <(ip -4 -o addr show dev eth0 | awk '{print $4}')
read -r gateway < <(ip -4 route show default | awk '{print $3}')
[[ -n $ifname && -n $cidr && -n $gateway ]] || { echo "post-install: no interface, address or gateway" >&2; exit 1; }
prefix=${cidr#*/}
mask=$(( 0xffffffff << (32 - prefix) & 0xffffffff ))
netmask=$(( mask >> 24 & 255 )).$(( mask >> 16 & 255 )).$(( mask >> 8 & 255 )).$(( mask & 255 ))
# The initramfs asks for the root's volume only, whatever other LUKS volumes the drives hold.
mapfile -t luks < <(awk '$2 ~ /^UUID=/ { sub(/^UUID=/, "", $2); print $2 }' /etc/crypttab)
[[ ${#luks[@]} -eq 1 ]] || { echo "post-install: /etc/crypttab names ${#luks[@]} LUKS volumes, not the root's one" >&2; exit 1; }
args="rd.neednet=1 ip=${cidr%/*}::${gateway}:${netmask}::${ifname}:none rd.luks.uuid=${luks[0]}"

dnf install -y epel-release
dnf install -y dracut-sshd

printf 'add_dracutmodules+=" crypt lvm network sshd "\n' > /etc/dracut.conf.d/90-autark8s-unlock.conf

# The initramfs's profile stays in /run after boot; the system uses installimage's.
# dracut doesn't copy this file into the initramfs.
cat > /etc/NetworkManager/conf.d/90-autark8s.conf <<'EOF'
[main]
no-auto-default=*

[device-autark8s]
match-device=*
keep-configuration=no
allowed-connections=except:origin:nm-initrd-generator
EOF

# kdump can't open a LUKS volume unlocked by hand.
systemctl disable kdump.service
sed -i -E 's/ ?crashkernel=[^ "]*//' /etc/default/grub
grubby --update-kernel=ALL --remove-args=crashkernel

sed -i "s|^GRUB_CMDLINE_LINUX=\"\(.*\)\"|GRUB_CMDLINE_LINUX=\"\1 ${args}\"|" /etc/default/grub
grubby --update-kernel=ALL --args="$args"
dracut -f --regenerate-all
grub2-mkconfig -o /boot/grub2/grub.cfg

# The install playbook's proof that this script finished, and of the key the installed system answers with.
key=/etc/ssh/ssh_host_ed25519_key.pub
[[ ! -f $key ]] || echo "AUTARK8S-HOSTKEY $(cut -d' ' -f1,2 "$key")"
