# Design

Status: approved 2026-12-24

The problems are in [#1144](https://github.com/a-h-i/autark8s/issues/1144) and [#1145](https://github.com/a-h-i/autark8s/issues/1145). Both happen in a VM ([findings](findings.md#the-two-faults)).

## Decided (Ahmed, 2026-12-24)

- **No card gets a fixed name.** Neither place needs one.
- **A replaced card may end the remote unlock.** The way in is then the console or the rescue system.
- **A VM's traffic never leaves by a second card,** nor by any interface but the uplink. The way out and the vSwitch are separate on purpose ([firewalls.md](../../networking/firewalls.md), section 1; [cni.md](../../networking/cni.md), section 2). A host with an address of a public subnet on its vSwitch bridge, as in Hetzner's own guide, would otherwise pass a VM's packets straight onto the vSwitch, untranslated ([findings](findings.md#the-firewalls-rules)).

- **One udev rule sets the firewall's group,** with no script.

## The unlock

The kernel's command line gives the address with no card, and the card by its permanent MAC.

```text
today  ip=<address>::<gateway>:<netmask>::enp0s4:none
then   ip=<address>::<gateway>:<netmask>:::none BOOTIF=01-52-54-00-00-53-01
```

NetworkManager in the initramfs turns that into one profile bound to `mac-address`, which it compares with a card's permanent MAC. Nothing goes into the initramfs, so dracut's `hostonly` doesn't matter.

## The firewall

The uplink's card is put in an **interface group**, a number the kernel keeps on each interface, and the three rules name the group.

| Rule                  | Today              | Then           |
| --------------------- | ------------------ | -------------- |
| Accept 6443 and 50000 | `iifname "enp0s4"` | `iifgroup 200` |
| Forward the VMs' out  | `oifname "enp0s4"` | `oifgroup 200` |
| Masquerade            | `oifname "enp0s4"` | `oifgroup 200` |

- **It is a list of what is allowed.** Every interface starts in group 0, also a VLAN made on the uplink, so what nobody put in the group is refused.
- **One udev rule sets the group,** whenever a card appears. It matches a physical card whose address is its permanent one (`addr_assign_type` 0) and is the uplink's. A VLAN, a bridge, or a card given that MAC by hand doesn't match.
- **It follows the card,** and the order at boot doesn't matter: the kernel compares the group per packet, so the rules never need a reload. In the VMs the group was set 7 seconds before libvirt started.
- **An empty group closes the two ports and the way out,** never SSH, whose rule names no interface.
- **The number is written once,** in the `nftables` role.

```text
ACTION!="remove", SUBSYSTEM=="net", DEVPATH!="/devices/virtual/*", ATTR{addr_assign_type}=="0", ATTR{address}=="<the uplink's MAC>", ATTR{netdev_group}="200"
```

## Turned down

| Option                                                                                       | Why not                                                                                                                                                                                                              |
| -------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `ifname=uplink0:<mac>` with `ip=…:uplink0:none`                                              | Works. It renames the card on every host in use, and the firewall must accept two names until the reboot. systemd matches the current MAC, so at each boot udev tries to rename `vlan4000` to `uplink0` and fails    |
| A `.link` file with `PermanentMACAddress=`                                                   | Works, also with `hostonly="no"` when `install_items` names the file. The command line and every initramfs must agree: a stop between the two leaves a host that can't be unlocked. It also renames the card         |
| `ip=…:<mac>:none`                                                                            | Unlocks, but `systemd-network-generator` refuses the line and fails at every boot: the host is `degraded`                                                                                                            |
| `ip=…:::none` alone                                                                          | One card gets the address, and with two connected cards it was the wrong one in 1 of 4 boots                                                                                                                         |
| Firewall: `iifname != "br-*"` and the MAC, no check of the way out (this page's first draft) | It lists what is not allowed. A VM's traffic leaves by any interface with a route, and a VLAN added to the card by hand reaches 6443                                                                                 |
| Firewall: `rt ip nexthop <gateway>` for the way out                                          | A VM no longer reaches a server in the host's own subnet, which has no next hop. It does nothing for 6443, and the gateway is one more saved value                                                                   |
| Firewall: the name looked up by MAC when the rules load                                      | A card that comes later stays shut out until a reload. Repairing that takes the same udev rule, and a reload on top                                                                                                  |
| Firewall: a script that udev runs, which empties the group when two cards have the MAC       | Two cards with one permanent MAC practically don't occur, and `host configure` refuses them. A script that fails closes 6443 and the way out at the next boot: the first one did, as udev's `PATH` lacks `/usr/sbin` |
| Firewall: `Group=` in a `.link` file                                                         | Doesn't exist, in systemd 257 or its main branch. `.network` files have it, for networkd, which our hosts don't run                                                                                                  |

**What would change this:** a tool that can only take a saved name. Then the `.link` file is the one to use.

## A host in use

One `autark8s host configure <host>` does it. The person does nothing else, and needn't reboot: the firewall works at once, the command line at the next boot, whenever that is.

| After                                                                                                                                                                             | If the run stops here and the host reboots                                                                                      |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| 1. The checks: one physical card has the host file's MAC, the default route and the address; the host's own `nm-initrd-generator` turns the new line into a profile with that MAC | As today: neither the line nor the rules changed. If a check fails, the run stops here                                          |
| 2. `grubby --update-kernel=ALL --args="ip=… BOOTIF=…"`, one call                                                                                                                  | It unlocks. Killed part-way (60 tries), each boot entry held the whole old line or the whole new one: an old one works as today |
| 3. The udev rule, then udev applies it to the uplink, and the group must hold that card alone                                                                                     | The old rules load, and still name the right card. If the group is not right, the run stops here                                |
| 4. The firewall's file, checked by `nft -c`                                                                                                                                       | The new rules load, and the group is set at boot                                                                                |
| 5. The firewall's reload, one transaction                                                                                                                                         | The same                                                                                                                        |

- **The group comes before the rules.** The other way round closes 6443 and the way out until the group is set.
- **Step 2 belongs in the `network` role,** after its preflight, which already finds the card. It runs only where the command line has an `ip=`.
- **It must compare `/etc/kernel/cmdline` too,** not only the boot entries: in 7 of the 60 tries only that file was still old, and the next kernel takes its line from there.
- **A new install** writes the new line in the kickstart, and `kickstart-uplink.sh`, which guesses the name, goes.

**The way back, if the new line fails at a boot:** nothing automatic. All need a console or a rescue system.

- **At the GRUB menu,** `e`, then add `rd.bootif=0`: one connected card gets the address. This is also the way in after a replaced card.
- **From a rescue system,** edit the line in `/boot/loader/entries/`, which is not encrypted.
- **An older boot entry is not one.** All entries get the same line, GRUB changes entry only when a kernel doesn't load, and the rescue entry has no SSH server. GRUB's one-time boot keeps its state in `/boot`, which its manual rules out on RAID.

That is why step 1 asks the host's own generator before anything is written.

## What stays risky

- **A replaced card has a new MAC, and the host can't be unlocked.** Today it can when the new card gets the old name, but the unlocked system then has no network, as its profile names the old MAC. The way in is the one above; then the MAC changes in the profile, on the command line and in the host file.
- **A host that nobody ran `configure` on stays exposed.** The release note says to run it before the next hardware change.
- **`BOOTIF` for a static address rests on NetworkManager's behaviour,** not on dracut's manual, which describes it for network boot. A later release could change it; the VM test is what would show it.
- **Two cards with the uplink's permanent MAC:** `host configure` refuses them. If the second is plugged in later, both are in the group, and the second lets in and out what the uplink does.
- **A card whose MAC someone changed by hand** doesn't match at the next boot, and the firewall closes. Not run on a real card's driver.
- **Not run:** real hardware, a mirrored system drive, a host installed by Hetzner's `installimage`, a running cluster behind the rules.

## Iterations

1. **The firewall (#1145), alone and first.** The udev rule, the template and the tests. `design/networking/firewalls.md`, section 3, gets "by the uplink only" and why. It takes effect without a reboot, and helps hosts without encryption too.
2. **The unlock (#1144):** the step in `network`, the kickstart, the troubleshooting page (the command line, `rd.bootif=0`, a replaced card) and the release note.

## What the tests hold

**The script tests,** by sending packets in network namespaces, skipped where there are none (macOS), as the `nft -c` tests are today. Before and after the uplink's rename:

| Traffic                                                                                 | One card in the group | None   |
| --------------------------------------------------------------------------------------- | --------------------- | ------ |
| Internet to the host, 6443 and 50000                                                    | open                  | closed |
| Internet to the host, 22                                                                | open                  | open   |
| Second card, unknown interface, VLAN added by hand, vSwitch bridge, `br-out-*`, to 6443 | closed                | closed |
| VM to a public address, no other route                                                  | open, by the uplink   | closed |
| VM to a server in the host's own subnet                                                 | open                  | closed |
| VM to a public subnet the host has an address of, on the vSwitch bridge                 | closed                | closed |
| VM to an address routed by a second card, a VLAN or an unknown interface                | closed                | closed |
| Host to a VM on `br-out-*`, 6443 (the API proxy)                                        | open                  | open   |

Each "closed" is also sent with rules that accept everything, and must then be open. A run on a host whose `/etc/kernel/cmdline` alone is old changes it.

**The VM test,** `tests/host-vm/run`, with one more boot:

- After the last `configure` the VM starts with one more NVMe drive and a second connected card, both before the uplink. The test fails if the uplink's name did not change.
- It unlocks over SSH and is `running`; 6443 answers and a VM on `br-out-*` reaches out. Until iteration 2 the test sets the new line itself, or this boot can't be unlocked.
- `upgrade --base` covers a host in use: an old host, `configure`, then the same boot.
