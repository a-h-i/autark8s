# Design

Status: draft

The problems are in [#1144](https://github.com/a-h-i/autark8s/issues/1144) and [#1145](https://github.com/a-h-i/autark8s/issues/1145). Both happen in a VM ([findings](findings.md#the-two-faults)).

## Recommendation: no fixed name

Neither place needs the card's name, so none is given and no card is renamed.

**The unlock:** the kernel's command line gives the address with no card, and the card by its permanent MAC.

```text
today  ip=<address>::<gateway>:<netmask>::enp0s4:none
then   ip=<address>::<gateway>:<netmask>:::none BOOTIF=01-52-54-00-00-53-01
```

NetworkManager in the initramfs turns that into one profile bound to `mac-address`, which it compares with a card's permanent MAC. Nothing goes into the initramfs, so dracut's `hostonly` doesn't matter.

**The firewall:** the three rules drop the name.

| Rule                  | Today              | Then                                                 |
| --------------------- | ------------------ | ---------------------------------------------------- |
| Accept 6443 and 50000 | `iifname "enp0s4"` | `iifname != "br-*" ether daddr <the uplink's MAC>`   |
| Forward the VMs' out  | `oifname "enp0s4"` | nothing: the public destination and the route decide |
| Masquerade            | `oifname "enp0s4"` | `oifname != "br-*"`                                  |

- The `br-*` part is needed: without it, a machine on the vSwitch reaches the two ports with a frame to the uplink's MAC.
- **One difference:** a VM's traffic to a public address also leaves by a second card, when someone adds a route there by hand. Today it is dropped.
- NetworkManager's `uplink` profile already matches the MAC, and the VLANs name that profile's UUID, so both follow the card today.

## Turned down

| Option                                                  | Why not                                                                                                                                                                                                           |
| ------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `ifname=uplink0:<mac>` with `ip=…:uplink0:none`         | Works. It renames the card on every host in use, and the firewall must accept two names until the reboot. systemd matches the current MAC, so at each boot udev tries to rename `vlan4000` to `uplink0` and fails |
| A `.link` file with `PermanentMACAddress=`              | Works, also with `hostonly="no"` when `install_items` names the file. The command line and every initramfs must agree: a stop between the two leaves a host that can't be unlocked. It also renames the card      |
| `ip=…:<mac>:none`                                       | Unlocks, but `systemd-network-generator` refuses the line and fails at every boot: the host is `degraded`                                                                                                         |
| `ip=…:::none` alone                                     | One card gets the address, and with two connected cards it was the wrong one in 1 of 4 boots                                                                                                                      |
| The firewall finds the name at boot, or `rt ip nexthop` | The first adds a script that must run before the firewall. The second needs the gateway in the rules and should drop traffic to servers on the host's own subnet (not run)                                        |

**What would change this:** a tool that can only take a saved name. Then the `.link` file is the one to use.

## A host in use

One `autark8s host configure <host>` does it. The person does nothing else, and needn't reboot: the firewall works at once, the command line at the next boot, whenever that is.

| After                                                                                                                                                                             | If the run stops here and the host reboots                                                                                      |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| 1. The checks: one physical card has the host file's MAC, the default route and the address; the host's own `nm-initrd-generator` turns the new line into a profile with that MAC | As today: neither the line nor the rules changed. If a check fails, the run stops here                                          |
| 2. `grubby --update-kernel=ALL --args="ip=… BOOTIF=…"`, one call                                                                                                                  | It unlocks. Killed part-way (60 tries), each boot entry held the whole old line or the whole new one: an old one works as today |
| 3. The firewall's file, checked by `nft -c`                                                                                                                                       | The new rules load. Until then the old ones run, and still name the right card                                                  |
| 4. The firewall's reload, one transaction                                                                                                                                         | The new rules load                                                                                                              |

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
- **The firewall compares the MAC the card uses now,** not the permanent one. They are the same unless someone changes it by hand.
- **Not run:** real hardware, a mirrored system drive, a host installed by Hetzner's `installimage`, a running cluster behind the rules.

## Iterations

1. **The firewall (#1145), alone and first.** One template and its tests. It takes effect without a reboot, and helps hosts without encryption too.
2. **The unlock (#1144):** the step in `network`, the kickstart, the troubleshooting page (the command line, `rd.bootif=0`, a replaced card) and the release note.

**The VM tests that keep it true,** in `tests/host-vm/run`, about a minute more for one extra boot:

- After the last `configure`, the VM starts again with one more NVMe drive and a second connected card, both before the uplink. The test fails if the uplink's name did not change.
- It unlocks over SSH, its state is `running`, 6443 answers from outside and a VM on `br-out-*` reaches out. Iteration 1 adds the last two, iteration 2 the unlock. Until then the test sets the new line itself, or the extra boot can't be unlocked.
- `upgrade --base` covers a host in use: an old host, `configure`, then the same extra boot.
- In the script tests: no rule names a card, and a run on a host whose `/etc/kernel/cmdline` alone is old changes it.

## Questions for Ahmed

1. **No fixed name at all: agreed?** It meets the rule in `design/hosts.md` without its last resort, "the device gets a fixed one".
2. **Is a replaced card allowed to end the remote unlock,** with the console or the rescue system as the way in? My pick is yes: the alternative, any connected card, can pick the wrong one.
3. **May a VM's public traffic leave by a second card when someone routes it there?** My pick is yes.
