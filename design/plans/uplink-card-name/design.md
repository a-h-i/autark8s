# Design

Status: approved 2026-12-24

The problem is in [#1144](https://github.com/a-h-i/autark8s/issues/1144). It happens in a VM ([findings](findings.md#the-fault)). The firewall's half, #1145, is built: [firewalls.md](../../networking/firewalls.md#3-the-host).

## Decided (Ahmed, 2026-12-24)

- **The card gets no fixed name.** The unlock doesn't need one.
- **A replaced card may end the remote unlock.** The way in is then the console or the rescue system.

## The unlock

The kernel's command line gives the address with no card, and the card by its permanent MAC.

```text
today  ip=<address>::<gateway>:<netmask>::enp0s4:none
then   ip=<address>::<gateway>:<netmask>:::none BOOTIF=01-52-54-00-00-53-01
```

NetworkManager in the initramfs turns that into one profile bound to `mac-address`, which it compares with a card's permanent MAC. Nothing goes into the initramfs, so dracut's `hostonly` doesn't matter.

## Turned down

| Option                                          | Why not                                                                                                                                                                                                      |
| ----------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `ifname=uplink0:<mac>` with `ip=…:uplink0:none` | Works. It renames the card on every host in use. systemd matches the current MAC, so at each boot udev tries to rename `vlan4000` to `uplink0` and fails                                                     |
| A `.link` file with `PermanentMACAddress=`      | Works, also with `hostonly="no"` when `install_items` names the file. The command line and every initramfs must agree: a stop between the two leaves a host that can't be unlocked. It also renames the card |
| `ip=…:<mac>:none`                               | Unlocks, but `systemd-network-generator` refuses the line and fails at every boot: the host is `degraded`                                                                                                    |
| `ip=…:::none` alone                             | One card gets the address, and with two connected cards it was the wrong one in 1 of 4 boots                                                                                                                 |

**What would change this:** a tool that can only take a saved name. Then the `.link` file is the one to use.

## A host in use

One `autark8s host configure <host>` does it. The person does nothing else, and needn't reboot: the new line counts from the next boot, whenever that is.

| After                                                                                                                                                                             | If the run stops here and the host reboots                                                                                      |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| 1. The checks: one physical card has the host file's MAC, the default route and the address; the host's own `nm-initrd-generator` turns the new line into a profile with that MAC | As today: the line did not change. If a check fails, the run stops here                                                         |
| 2. `grubby --update-kernel=ALL --args="ip=… BOOTIF=…"`, one call                                                                                                                  | It unlocks. Killed part-way (60 tries), each boot entry held the whole old line or the whole new one: an old one works as today |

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
- **Not run:** real hardware, a mirrored system drive, a host installed by Hetzner's `installimage`.

## The iteration

The step in `network`, the kickstart, the troubleshooting page (the command line, `rd.bootif=0`, a replaced card) and the release note.

**The tests that hold it:**

- `tests/host-vm/run` already starts the host once with one more drive and a second card, which rename the uplink's, and sets the new line itself first. It stops doing that, so the boot shows the line the install and `configure` wrote.
- `upgrade --base` then covers a host in use.
- A script test: a run on a host whose `/etc/kernel/cmdline` alone is old changes it.
