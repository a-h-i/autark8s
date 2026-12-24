# Findings

Run on 2026-12-24 at `29690ff3` (the interface groups at `04a9e246`) in the VMs of `tests/host-vm`: UEFI, one encrypted system drive, two data drives, all NVMe. The guest is AlmaLinux 10.3 with kernel 6.12.0-264.29.1, dracut 107-11, systemd 257-33, NetworkManager 1.58.0-4, dracut-sshd 0.7.1, grubby 8.40-83 and nftables 1.1.5. On the unchanged tree `tests/host-vm/run fresh` passes. Each case ran once unless it says otherwise.

The uplink has the MAC `52:54:00:00:53:01` and is `enp0s4` at the install. Hardware changed between two starts of one VM. "No SSH" is 40 seconds without an answer (60 in the first runs); every initramfs that did answer took 7 to 14.

## The two faults

| Hardware at the second start            | Uplink's name | Initramfs, today's line                                                |
| --------------------------------------- | ------------- | ---------------------------------------------------------------------- |
| The same                                | `enp0s4`      | SSH                                                                    |
| One more NVMe drive                     | `enp0s5`      | **No SSH:** no card has an address                                     |
| One data drive gone                     | `enp0s3`      | **No SSH**                                                             |
| A second card before the uplink         | `enp0s5`      | **No SSH: the second card is now `enp0s4` and has the host's address** |
| The uplink replaced: same slot, new MAC | `enp0s4`      | SSH, but the unlocked system has no network                            |

**The firewall,** on a host `configure` set up, after one more NVMe drive: from outside, 6443 gives no answer in 4 seconds, where it reached HAProxy before; a machine on `br-out-61` can't reach `1.1.1.1:443`, where it could before. `systemctl is-system-running` says `running`: nothing on the host shows the fault. This host had the `BOOTIF` line below, so that it could be unlocked.

**What follows the card by itself:** the `uplink` profile, `vlan4000` (now on `enp0s5`), `br-vlan4000` and the default route.

## The command line

| Line                                                      | One more NVMe drive                                                                                        |
| --------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------- |
| `ip=…:::none BOOTIF=01-<mac>`                             | SSH, then `running`                                                                                        |
| `ip=…::<mac with dashes>:none`                            | SSH, then `degraded`: `systemd-network-generator`: `Failed to parse kernel command line: Invalid argument` |
| `ifname=uplink0:<mac> ip=…::uplink0:none`                 | SSH, then `running`, and the card stays `uplink0`                                                          |
| `ip=…::uplink0:none` and a `.link` file, `hostonly` on    | The same                                                                                                   |
| The same, `hostonly="no"`                                 | **No SSH:** the file is not in the initramfs                                                               |
| The same, `hostonly="no"` and the file in `install_items` | SSH, then `running`                                                                                        |

**`BOOTIF` in the other cases:** SSH, then `running`, with two more NVMe drives and `hostonly="no"`, with a second card before the uplink, and with a data drive gone. With the uplink replaced: no SSH. With `rd.bootif=0` added and the uplink replaced: SSH, then a booted system with no network.

**`ip=…:::none` alone, with two connected cards:** four starts, three right. In the fourth (second card after the uplink, one more NVMe drive) the second card had the address: no SSH.

**The old `ip=` with `BOOTIF` added, the same hardware:** SSH, then `running`.

**`ifname=` on a host with a VLAN:** at each boot the journal has `vlan4000: Failed to rename network interface 3 from 'vlan4000' to 'uplink0': File exists`. The VLAN works. The `.link` file with `PermanentMACAddress=` doesn't do it.

### From the sources

- **NetworkManager binds a nameless `ip=` to `BOOTIF`:** the wired connection that has no interface name and no other MAC gets `mac-address`. The last `BOOTIF` counts, and `rd.bootif=0` ignores it. `src/nm-initrd-generator/nmi-cmdline-reader.c`, 1.58.0, lines 1671 and 1722 to 1768.
- **A static address goes to one card only:** "We don't want to have multiple devices up with the same static address." Same file, line 712.
- **dracut documents both arguments,** `BOOTIF=` as the card "to use routing and netroot information from", and `rd.bootif=0` as "Disable BOOTIF parsing, which is provided by PXE". `man/dracut.cmdline.7`, 107.
- **dracut copies `/etc/systemd/network/*.link` only with `hostonly`:** `modules.d/35network-manager/module-setup.sh`, 107.
- **systemd turns `ifname=` into a `.link` file with `MACAddress=`,** the current MAC, not the permanent one: `src/network/generator/network-generator.c`, v257, line 1405. It refuses an interface name that isn't valid, line 220.
- **NetworkManager compares `mac-address` with the permanent MAC.** "this connection will only apply to the Ethernet device whose permanent MAC address matches", `nm-settings-nmcli(5)`, 1.58.1. No card here had two MACs, so it was not run.

## The firewall's rules

Each set ran in network namespaces: the uplink, a second card and an interface the rules don't know, each with a peer; a way-out bridge with a machine on it; and on the uplink a VLAN in a bridge (the vSwitch) and a VLAN without one, as added by hand. With rules that accept everything, every row is open. The results were the same after the uplink's rename, but for today's rules.

| From → to                                                                | Today                 | No name, MAC, `!= "br-*"` (first draft) | The same, `rt ip nexthop` | **Group** | A set, filled at load |
| ------------------------------------------------------------------------ | --------------------- | --------------------------------------- | ------------------------- | --------- | --------------------- |
| Internet → host, 6443 and 50000                                          | open, **then closed** | open                                    | open                      | open      | open                  |
| Machine on `br-out` → internet                                           | open, **then closed** | open                                    | open                      | open      | open                  |
| Machine on `br-out` → server in the host's own subnet                    | open, **then closed** | not run                                 | **closed**                | open      | open                  |
| Second card, vSwitch bridge or `br-out` → 6443                           | closed                | closed                                  | closed                    | closed    | closed                |
| VLAN added by hand → 6443, frame to the uplink's MAC                     | closed                | **open**                                | **open**                  | closed    | closed                |
| Machine on `br-out` → address behind the second card                     | closed                | **open**                                | closed                    | closed    | closed                |
| The same, behind the VLAN, the vSwitch bridge, an unknown card           | closed                | not run                                 | closed                    | closed    | closed                |
| UDP to a public subnet the host has an address of, on the vSwitch bridge | closed                | see below                               | closed                    | closed    | closed                |
| Host → machine on `br-out`, 6443 (the API proxy)                         | open                  | open                                    | open                      | open      | open                  |

- **The input rule is the same in the first draft and with `rt ip nexthop`,** so the VLAN's row holds for both. The run was with the second.
- **With no card in the group, or an empty set:** 6443, 50000 and every way out are closed; 22 and the API proxy are open.
- **UDP to the vSwitch's public subnet, with no check of the exit:** the coordinator's test had it arrive from `10.33.1.10`, untranslated, and get an answer, under the first draft's rules. Here it was run only with rules that accept everything and always translate: it arrived. All sets with a check drop it.
- **Matching the kind of device** (`iifkind != "none"`, to refuse VLANs and bridges) closed everything, the uplink too: a physical card has no kind, and the kernel then ends the rule. `net/netfilter/nft_meta.c`, v6.12, lines 185 to 193. A physical card can't be told apart this way.

### Interface groups

- **A new interface starts in group 0:** `net/core/dev.c`, v6.12, line 11177. A VLAN and a macvlan made on a card in group 200 were in group 0. A rename keeps the group.
- **A `.link` file has no `Group=`:** not in `systemd.link(5)` or `link-config.c` of v257, nor in the manual on systemd's main branch. `systemd.network(5)` has one, for networkd.
- **NetworkManager has no setting for it:** searched "group" in `nm-settings-nmcli(5)`, 1.58.1.
- **udev can set it:** `ATTR{netdev_group}="200"`, or a script that writes `/sys/class/net/<card>/netdev_group`.
- **`/sys` has no permanent MAC,** but `addr_assign_type` is 0 while the address is the permanent one. It was 0 on the uplink with NetworkManager running, and 3 on a card whose address was set by hand.

**On the configured VM,** SELinux enforcing, with the script that was turned down, run by udev (`ACTION=="add|remove"`, physical cards only). The rules were loaded live, then the VM started again with other hardware:

| Case                                                  | Card in the group       | 6443 and the way out  |
| ----------------------------------------------------- | ----------------------- | --------------------- |
| Changed live, no reboot, a VLAN then added by hand    | `enp0s4`, not the VLANs | open                  |
| One more NVMe drive                                   | `enp0s5`                | open                  |
| Two more, and a second card after the uplink          | `enp0s6`                | open                  |
| A second card that takes the name `enp0s4`            | `enp0s5`                | open                  |
| The same, that card given the uplink's MAC by hand    | `enp0s5`                | open                  |
| A card with the uplink's MAC plugged in               | none                    | closed, SSH open      |
| That card taken out                                   | `enp0s5`                | open                  |
| The uplink's driver unbound and bound 3 seconds later | none, then `enp0s4`     | open again, no reload |

- **At boot** the initramfs had already brought the card up; `systemd-udev-trigger` replays the event after the switch to the root. The group was set at 6 to 7 seconds and `virtqemud` started at 13 to 14. All states were `running`.
- **The approved rule, one line and no script,** through udev's `add` and `change` events for every interface: the uplink joined the group. A VLAN on it (`addr_assign_type` 2), a bridge given its MAC and a second card given its MAC by hand (both 3) did not, though all have the same address. The kernel refused that address to a macvlan.
- **A second physical card with the same permanent MAC** joined the group too, in a run of the rule without `addr_assign_type`, which such a card also passes.
- **Nothing else on a host uses groups:** every interface was in group 0, `/etc/iproute2/group` names only `default`, and nothing in `/etc`, `/usr/lib/udev`, `/usr/lib/systemd` or `/usr/lib/NetworkManager` names one.
- **The script first used `ip`, and udev ran it with no result:** it found no card, and closed the ports at the next boot. udev gives it `PATH=/usr/local/bin:/usr/bin`, and `ip` is in `/usr/sbin`. From a shell it worked, so only a test through udev shows this.
- **The name looked up when the firewall loads** was not run at a boot. In the namespaces, a set filled at load is right until the card changes, and then needs a reload.

## Changing the line on a host in use

- **One `grubby --update-kernel=ALL --args="ip=… BOOTIF=…"` replaces the old `ip=`** in both boot entries, `/etc/default/grub` and `/etc/kernel/cmdline`, in 0.06 seconds. A second call changes nothing.
- **A kernel installed afterwards** (`kernel-install add`) has the new line.
- **Killed with `kill -9` after 10 to 99 ms, 60 times:** each of the four files held the whole old line or the whole new one.

| Entries | `/etc/default/grub` | `/etc/kernel/cmdline` | Times |
| ------- | ------------------- | --------------------- | ----: |
| new     | new                 | new                   |    33 |
| new     | new                 | old                   |     7 |
| mixed   | new                 | old                   |     6 |
| old     | new                 | old                   |     5 |
| old     | old                 | old                   |     9 |

- **`grubby` writes `/etc/kernel/cmdline` in place** (`echo … >`), so a stop at that moment can leave it empty. Not seen in the 60. Every change of the arguments has this today.
- **A power loss** instead of a kill was not tried.
- **`/usr/libexec/nm-initrd-generator --stdout -- rd.neednet=1 <line>`** prints the profiles a line gives, on the running host, and writes nothing.

## Ways back

- **The rescue boot entry can't be unlocked over SSH.** Started with `grub2-reboot 1`, it had the address and no SSH server: its image is made before `dracut-sshd` is installed, and `dracut --regenerate-all` doesn't rebuild it.
- **GRUB's one-time boot** started the entry it was given. It keeps `next_entry` in `/boot/grub2/grubenv`, and GRUB's manual says of that storage: "only available when installed on a plain disk (no LVM or RAID)". Not run on a mirror.

## Beyond the question

- **#1145 says the rules do need a name,** as nftables can't choose an outgoing card by its MAC. It can't, but it can match a group that is set by MAC.
- **#1144 says a `.link` file is not enough with `hostonly="no"`.** It is, when `install_items` names it.
- **`tests/host-vm` can't keep its cache outside the repository:** the tree it makes there is one `mise` doesn't trust. `MISE_TRUSTED_CONFIG_PATHS` for the run solves it.
