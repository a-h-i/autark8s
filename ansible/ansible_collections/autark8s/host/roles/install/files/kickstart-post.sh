# The kickstart's %post, in the new system: SSH host keys, the uplink's profile, every package a host needs, and an SSH server in the initramfs to unlock an encrypted root.
ssh-keygen -A

rm -f /etc/NetworkManager/system-connections/*.nmconnection
# Anaconda keeps the installer's name for the card, from its ifname= argument.
rm -f /etc/systemd/network/10-anaconda-ifname-*.link
cat >/etc/NetworkManager/system-connections/uplink.nmconnection <<PROFILE
[connection]
id=uplink
type=ethernet

[ethernet]
mac-address=$uplink_mac

[ipv4]
method=manual
address1=$address/$prefix,$gateway
dns=$resolvers;

[ipv6]
method=auto
PROFILE
chmod 600 /etc/NetworkManager/system-connections/uplink.nmconnection

ifname=$(</root/.autark8s-uplink)
rm -f /root/.autark8s-uplink

# The key and the repository are the autark8s_repo role's files, which the host playbook keeps; dnf checks every signature.
printf '%s\n' "$autark8s_key" >/etc/pki/rpm-gpg/RPM-GPG-KEY-autark8s
printf '%s\n' "$autark8s_repo" >/etc/yum.repos.d/autark8s.repo
dnf install -y epel-release
dnf install -y --setopt=install_weak_deps=False autark8s-host

if [[ $encrypted == yes ]]; then
  sed -i -E 's/^(luks-[^[:space:]]+)[[:space:]]+(UUID=[^[:space:]]+)[[:space:]]+none.*$/\1 \2 none luks/' /etc/crypttab
  # The initramfs asks for the root's volume only, whatever other LUKS volumes the drives come to hold.
  mapfile -t luks < <(awk '$2 ~ /^UUID=/ { sub(/^UUID=/, "", $2); print $2 }' /etc/crypttab)
  [[ ${#luks[@]} -eq 1 ]] || {
    echo "install: /etc/crypttab names ${#luks[@]} LUKS volumes, not the root's one" >&2; exit 1
  }
  args="rd.neednet=1 ip=${address}::${gateway}:${netmask}::${ifname}:none rd.luks.uuid=${luks[0]}"

  dnf install -y dracut-sshd

  # Both are the storage role's files, which the host playbook keeps.
  printf '%s\n' "$dracut_unlock" >/etc/dracut.conf.d/90-autark8s-unlock.conf
  # The initramfs's profile stays in /run after boot; the system uses its own.
  # dracut doesn't copy this file into the initramfs.
  printf '%s\n' "$networkmanager_unlock" >/etc/NetworkManager/conf.d/90-autark8s.conf

  # kdump can't open a LUKS volume unlocked by hand.
  systemctl disable kdump.service
  sed -i -E 's/ ?crashkernel=[^ "]*//' /etc/default/grub
  grubby --update-kernel=ALL --remove-args=crashkernel

  sed -i "s|^GRUB_CMDLINE_LINUX=\"\(.*\)\"|GRUB_CMDLINE_LINUX=\"\1 ${args}\"|" /etc/default/grub
  grubby --update-kernel=ALL --args="$args"
  grub2-mkconfig -o /boot/grub2/grub.cfg
fi
# The installer's own initramfs was built with its name for the card.
dracut -f --regenerate-all
