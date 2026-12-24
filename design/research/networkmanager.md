# NetworkManager: bridges, VLANs and checkpoints

What NetworkManager's keyfiles, bridges, VLANs and checkpoints do, for the `network` role that sets up the host bridges and their VLANs. Checked 2026-11-20, against the NetworkManager 1.56.1 man pages and `nmcli` on a workstation, and the API docs at https://networkmanager.dev/docs/api/latest/. The hosts run NetworkManager 1.56 ([hetzner.md](hetzner.md#os-install)).

## Profiles and keyfiles

- **A keyfile is one profile:** an INI file in `/etc/NetworkManager/system-connections/`, mode 0600, with a `[connection]` group and one group per setting. `ethernet` is the keyfile alias of the setting `802-3-ethernet`. V: https://networkmanager.dev/docs/api/latest/nm-settings-keyfile.html
- **`nmcli connection load <file>`** loads or reloads the named files. **`nmcli connection reload`** re-reads every file on disk. NetworkManager doesn't watch the folder, so a written file changes nothing until one of the two runs. V: https://networkmanager.dev/docs/api/latest/nmcli.html (`load`, `reload`)
- **`nmcli device reapply <ifname>`** updates a device with the changes to its active profile since it was last applied, without taking the device down. V: same page (`reapply`). Some settings can't be reapplied, and the command then fails. I (memory, not checked per property).
- **`nmcli --wait <seconds>`** bounds how long nmcli waits for an operation such as an activation. V: same page (`--wait`)
- **`nmcli --offline`** works without a daemon: `connection add` and `connection modify` read and print keyfiles on stdin and stdout. V: same page (`--offline`)
  - `nmcli --offline connection modify connection.autoconnect yes < <file>` validates a keyfile and prints it back. It printed a bridge keyfile with `[ethernet] mtu=1400` and `cloned-mac-address=stable` unchanged. V (as built: nmcli 1.56.1).
  - It rejects a VLAN keyfile with neither `parent` nor `[ethernet] mac-address`: "vlan.parent: property is not specified and neither is '802-3-ethernet:mac-address'". V (as built: same).

## Bridges

- **`bridge.stp` defaults to true.** V: https://networkmanager.dev/docs/api/latest/nm-settings-dbus.html (`bridge`)
- **A bridge's MAC:** `ethernet.cloned-mac-address` overwrites the bridge's MAC while it activates. `bridge.mac-address` is deprecated since 1.12. V: https://networkmanager.dev/docs/api/latest/nm-settings-nmcli.html (`bridge.mac-address`)
  - `stable` "creates a hashed MAC address based on connection.stable-id and a machine dependent key". The default is `preserve`. V: same page (`802-3-ethernet.cloned-mac-address`)
  - Without it, a Linux bridge takes the MAC of its lowest port, so a bridge whose port is a VLAN on the uplink carries the uplink's MAC. I (memory).
- **A bridge's MTU** goes in `[ethernet] mtu=`: the setting `802-3-ethernet.mtu` applies to bridge profiles too. `nmcli --offline` accepts it on a bridge. V: same page (`802-3-ethernet.mtu`); V (as built: nmcli 1.56.1). On a host the bridge device has it: a `br-vlan<id>` bridge shows `mtu 1400`. V: observed on two hosts (NetworkManager 1.56.0), 2026-11-21
- **A bridge comes up without carrier:** "Master types like bond, bridge and team ignore carrier by default". A device with carrier ignored activates without carrier "provided that the connection uses only statically-configured IP addresses". V: https://networkmanager.dev/docs/api/latest/NetworkManager.conf.html (`ignore-carrier`). The text doesn't mention a bridge with no port at all, and that case is not checked. On a host, a bridge with no address whose VLAN port is up (carrier from the uplink) is `connected` after boot, before any VM attaches. V: observed on two hosts (NetworkManager 1.56.0), 2026-11-21
- **Boot:** a profile with only static addresses can autoconnect without carrier, and once it is fully activated, `startup-complete` counts as reached, which `NetworkManager-wait-online` waits for. V: same page (`carrier-wait-timeout`)
- **Restart:** NetworkManager saves the UUID of each active profile in `/run/NetworkManager` and activates it again after a restart, so `keep-configuration` has no effect on a restart. V: same page (`keep-configuration`)
- **A bridge made by libvirt is left alone.** With `[device-autark8s]` (`match-device=*`, `keep-configuration=no`) in `/etc/NetworkManager/conf.d/90-autark8s.conf`, `nmcli device` lists libvirt's `br-out-<id>` bridge and the VMs' taps as `disconnected`, with no profile. The bridge keeps its address and its ports across `systemctl restart NetworkManager` and across a reboot. V: observed on two hosts (NetworkManager 1.56.0), 2026-11-21

## VLANs

- **`vlan.parent`** is "the parent interface name or parent connection UUID". Without it, the profile needs `[ethernet] mac-address`. V: https://networkmanager.dev/docs/api/latest/nm-settings-nmcli.html (`vlan.parent`)
  - The network role uses the UUID of the uplink's active profile, read at run time: no interface name in the file, and no MAC match that could pick a device sharing the uplink's MAC (a VLAN takes its parent's MAC). I.
- **A VLAN as a bridge port:** `controller=<bridge>` and `port-type=bridge` in `[connection]`. `nmcli --offline` accepts it. V (as built: nmcli 1.56.1).

## Checkpoints

The D-Bus interface `org.freedesktop.NetworkManager` on `/org/freedesktop/NetworkManager`. V: https://networkmanager.dev/docs/api/latest/gdbus-org.freedesktop.NetworkManager.html

- **`CheckpointCreate (IN ao devices, IN u rollback_timeout, IN u flags, OUT o checkpoint)`:** checkpoints "the current networking configuration for given interfaces". An empty `devices` means all devices. After `rollback_timeout` seconds it rolls back on its own; zero means never. V: same page.
  - With busctl: `busctl call org.freedesktop.NetworkManager /org/freedesktop/NetworkManager org.freedesktop.NetworkManager CheckpointCreate aouu 0 60 6`.
- **`CheckpointDestroy (IN o checkpoint)`** destroys it, which keeps the current state. An empty path "cancel[s] all pending checkpoints". V: same page.
- **`CheckpointRollback (IN o checkpoint, OUT a{su} result)`** rolls back before the timeout. The result maps each device's path to `0` (ok), `1` (no device), `2` (unmanaged) or `3` (failed). V: same page; https://networkmanager.dev/docs/api/latest/nm-dbus-types.html (`NMRollbackResult`)
- **`CheckpointAdjustRollbackTimeout (IN o checkpoint, IN u add_timeout)`** resets the timeout to `add_timeout` seconds from now. V: same page.
- **The `Checkpoints` property** (`ao`) lists the active checkpoints. V: same page.
- **Flags** (`NMCheckpointCreateFlags`). V: https://networkmanager.dev/docs/api/latest/nm-dbus-types.html
  - `0x01` `DESTROY_ALL`: destroy every existing checkpoint first.
  - `0x02` `DELETE_NEW_CONNECTIONS`: on rollback, delete every profile added after the checkpoint. Since 1.6.
  - `0x04` `DISCONNECT_NEW_DEVICES`: on rollback, disconnect every device that appeared after it. Since 1.6.
  - `0x08` `ALLOW_OVERLAPPING`: without it, creating a checkpoint fails while another references the same devices. Since 1.12.
  - `0x10` `NO_PRESERVE_EXTERNAL_PORTS`: by default a rollback keeps ports added to bridges from outside NetworkManager, such as libvirt's taps; this flag detaches them. Since 1.38.
  - `0x20` `TRACK_INTERNAL_GLOBAL_DNS`: on rollback, also revert global DNS set over D-Bus. Since 1.48.
- **Checkpoints live in memory:** a restart of NetworkManager or a reboot loses them. I (memory).

## In the initramfs

What `nm-initrd-generator` makes of the kernel's command line. Checked 2026-12-24 on AlmaLinux 10.3 VMs: kernel 6.12.0-264.29.1, dracut 107, systemd 257, NetworkManager 1.58.0.

- **An `ip=` without an interface is bound to `BOOTIF`:** the wired connection that has no interface name and no other MAC gets `mac-address`. The last `BOOTIF` counts, and `rd.bootif=0` ignores it. V: `src/nm-initrd-generator/nmi-cmdline-reader.c`, 1.58.0, lines 1671 and 1722 to 1768; V (as built).
- **`mac-address` is compared with the card's permanent MAC:** "this connection will only apply to the Ethernet device whose permanent MAC address matches". V: `nm-settings-nmcli(5)`, 1.58.1. No card with two MACs was tried.
- **A static address goes to one card only:** "We don't want to have multiple devices up with the same static address." V: the same source file, line 712. With `ip=…:::none` alone and two connected cards, the wrong card had the address in one start of four. V (as built).
- **dracut documents `BOOTIF=`** as the card "to use routing and netroot information from", and `rd.bootif=0` as "Disable BOOTIF parsing, which is provided by PXE". V: `dracut.cmdline(7)`, 107.
- **`/usr/libexec/nm-initrd-generator --stdout -- <arguments>` prints the profiles a line gives,** on a running system, and writes nothing. V (as built).
- **A MAC in the place of the interface (`ip=…::<mac with dashes>:none`) works for NetworkManager,** but `systemd-network-generator` takes only a valid interface name there. It fails with `Failed to parse kernel command line: Invalid argument`, and the system is `degraded`. V: systemd v257, `src/network/generator/network-generator.c`, line 220; V (as built).
- **systemd turns `ifname=<name>:<mac>` into a `.link` file with `MACAddress=`,** the current MAC and not the permanent one. A VLAN has its card's MAC, so at each boot udev logs `vlan4000: Failed to rename network interface 3 from 'vlan4000' to 'uplink0': File exists`. V: the same source file, line 1405; V (as built).
- **dracut copies `/etc/systemd/network/*.link` only with `hostonly`,** or when `install_items` names the file. V: `modules.d/35network-manager/module-setup.sh`, 107; V (as built).

## Interface groups

A number the kernel keeps on each interface, which nftables matches as `iifgroup` and `oifgroup`. Checked 2026-12-24 on an AlmaLinux 10.3 VM: kernel 6.12, systemd 257, NetworkManager 1.58.0.

- **An interface starts in group 0.** V: `net/core/dev.c`, v6.12, line 11177. A VLAN and a macvlan made on a card in group 200 were in group 0, and a rename kept the card's group. V (as built).
- **udev can set it:** `ATTR{netdev_group}="<number>"`. V (as built).
- **A systemd `.link` file can't:** it has no `Group=`, in 257 or on the main branch. A `.network` file has one, for networkd. V: `systemd.link(5)`, `systemd.network(5)`.
- **NetworkManager has no setting for it.** V: `nm-settings-nmcli(5)`, 1.58.1, searched for "group".
- **`addr_assign_type` in `/sys/class/net/<name>/` says where an address is from:** 0 for a card's permanent one, 2 for a VLAN's, which it takes from its card, 3 for one set by hand. V (as built).
- **`iifkind` and `oifkind` can't pick a physical card:** it has no kind, and the kernel then ends the rule. V: `net/netfilter/nft_meta.c`, v6.12, lines 185 to 193; V (as built).
- **A program that udev runs has `PATH=/usr/local/bin:/usr/bin`,** so `ip`, in `/usr/sbin`, isn't found. V (as built).
- **At boot the group is set again:** `systemd-udev-trigger` replays the events after the switch to the root, for a card the initramfs already brought up. It was set about 7 seconds before `virtqemud` started. V (as built).
- **The host metrics have it:** node_exporter's `netclass` collector exports `node_network_net_dev_group`. I (memory).
