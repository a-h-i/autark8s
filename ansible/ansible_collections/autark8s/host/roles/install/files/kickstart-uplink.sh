# shellcheck shell=bash disable=SC2154 # a kickstart fragment: its variables are set where the template includes it
# The kickstart's %post, in the installer: the name the installed system's udev gives the uplink, for its initramfs.
card=
for n in /sys/class/net/*; do
  [[ -e $n/device && $(<"$n/address") == "$uplink_mac" ]] || continue
  card=${n##*/}
  break
done
[[ -n $card ]] || {
  echo "install: no card has the MAC $uplink_mac" >&2; exit 1
}
properties=$(udevadm info --query=property "/sys/class/net/$card")
name=
for key in ID_NET_NAME_FROM_DATABASE ID_NET_NAME_ONBOARD ID_NET_NAME_SLOT ID_NET_NAME_PATH; do
  name=$(sed -n "s/^$key=//p" <<<"$properties")
  [[ -z $name ]] || break
done
[[ -n $name ]] || {
  echo "install: udev has no predictable name for $card" >&2; exit 1
}
echo "$name" >/mnt/sysroot/root/.autark8s-uplink
