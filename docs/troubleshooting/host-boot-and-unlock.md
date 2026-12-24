# A host doesn't come back after a reboot, or its unlock doesn't work

## Healthy

A host with an encrypted root boots in two stages ([an encrypted root, and its unlock](../concepts/encrypted-root.md)):

1. About two minutes after the reboot, the initramfs answers on port 22 with the installed system's host key, and asks for the root's passphrase, and for no other volume.
2. `autark8s host unlock <host>` prints `<ip>: passphrase accepted`. Port 22 then refuses connections for about a minute, until the system's own SSH answers. The other encrypted volume groups open by their keyfiles.

A host whose system is on a mirror (`storage.system.on` names an array) boots the same way:

- The boot loader is on every drive of the mirror, so the firmware boots from either.
- The initramfs assembles the root's array, and only it (`rd.md.uuid=` on the command line), then asks for the root's passphrase.
- With a drive whose members were removed from the arrays first (`mdadm --fail --remove`), it doesn't wait: the root's array starts a few seconds into the boot. Only a member the arrays still expect and that is missing, such as a drive that died between a shutdown and the boot, makes it wait, up to two thirds of `rd.retry`, before it starts the root's array degraded. That wait is not measured.

## Which stage is it in

```sh
ssh root@<ip> 'test -e /etc/initrd-release && echo initramfs || systemctl is-system-running'
```

- **No answer at all:** it is rebooting, in the minute after an unlock, or the initramfs has no network. The provider's console, where it has one, shows how far the boot got. At Hetzner, `autark8s hetzner host status <host>` shows what answers SSH. An unknown or changed key, including a fresh rescue key, also gives `unreachable`. Verify the key independently before trusting it. Use `--no-ssh` to check Robot alone.
- **`initramfs`:** go on below.
- **`running`:** it booted. `degraded` or `starting`: `systemctl --failed`, then [host-storage.md](host-storage.md).

## In the initramfs

```sh
ssh root@<ip> 'grep -h "^Message=" /run/systemd/ask-password/ask.*; ls /dev/mapper; cat /proc/cmdline; systemctl list-jobs --no-pager'
```

- `Message=` names the volume that is asked for. The root's volume shows with the drive's model; its id is the `rd.luks.uuid=` value on the command line.
- `/dev/mapper` lists `luks-<id>` once a volume is open.
- The command line holds `rd.neednet=1 ip=<address>::<gateway>:<netmask>:::none BOOTIF=01-<the uplink's MAC, with dashes>` and `rd.luks.uuid=<the root's LUKS id>`.
- On a mirrored system, it also holds `rd.md.uuid=<the root's array>`, and `cat /proc/mdstat` shows that array, `[UU]`, or `[U_]` with a drive gone.

## Causes seen

- **It asks for a volume that isn't the root's, and the root is never asked for:** the command line has no `rd.luks.uuid`, and a LUKS volume on another drive is asked for first. The prompt waits forever. Stopping its unit lets the boot go on (this changes the running initramfs only): `systemctl stop "systemd-cryptsetup@luks\x2d<id with each - written as \x2d>.service"`. Then set the argument for good by running `autark8s host configure <host> --apply`.
- **A mirrored host with a drive gone asks for nothing for a few minutes:** the drive went missing without its members being removed from the arrays first, and the initramfs waits for them before it starts the root's array degraded. Wait, then check again.
- **A mirrored host assembles arrays other than the root's in the initramfs, or asks for their volumes:** the command line has no `rd.md.uuid`. `autark8s host configure <host> --apply` sets it, beside `rd.luks.uuid`.
- **`autark8s host unlock` says the host asked for no passphrase:** nothing was sent. The host is already unlocked, still rebooting, or not reachable.
- **`autark8s host unlock` says the host asked again, or is still asking:** the passphrase in `ansible/inventory/host_vars/<host>.sops.yaml` doesn't open the volume named in the message. Every real `autark8s host install` replaces the passphrase, so a host installed from another checkout, or whose install's file was never committed, may want the one before it. The error prints how to read it from an earlier commit of the file, run from the project's root: `git log --oneline -- <file>`, then `git show <commit>:./<file> | sops decrypt …`.
- **SSH refuses the host key:** after an install by hand, or a restored `known_hosts`, the address still has the old key. `ssh-keygen -F <ip>` lists what your `known_hosts` holds for it.
- **The host doesn't boot at all after a run that wrote the system drive's partition table:** GRUB's first stage sits in the same sector as the table. From a rescue system, with the root unlocked and mounted, `grub2-install --target=i386-pc /dev/disk/by-id/<system drive>` writes it again. To compare before a reboot: `dd if=/dev/disk/by-id/<system drive> bs=440 count=1 status=none | sha256sum` before and after the run. On a mirrored system, do it for every drive of the mirror: the storage role adds a partition per volume group to each.
- **The initramfs never answers, and the host's hardware changed since its last boot:** no card has the host's address in the initramfs. The command line names a card that isn't there.
  - **The uplink's card was replaced:** go to [After a replaced card](#after-a-replaced-card).
  - **A drive or another card was added, taken out or died:** the command line has the card's old name. Go to [A command line with the card's old name](#a-command-line-with-the-cards-old-name).

## A command line with the card's old name

A host that `autark8s host configure` hasn't run on since an earlier release set it up has `ip=<address>::<gateway>:<netmask>::<name>:none` on its command line, and no `BOOTIF=`. These steps need the GRUB menu at a console, or a rescue system. With neither, put the hardware back as it was.

1. **Boot without the name.** One connected card then gets the host's address, so leave only the uplink connected. Take out `<name>` and leave the colons around it: `ip=<address>::<gateway>:<netmask>:::none`.
   - At a console: press `e` on the entry in the GRUB menu, change the line that starts with `linux`, and press Ctrl+X. It counts for this boot only.
   - From a rescue system: mount the file system of `/boot`, which isn't encrypted, change the `options` line in each file in `loader/entries/`, and reboot.
2. **If the uplink's card was replaced too,** go on with step 2 of [After a replaced card](#after-a-replaced-card), not here.
3. **Unlock it:** `autark8s host unlock <host>`.
4. **Run `autark8s host configure <host> --apply`.** Every kernel's command line then names the card by its MAC.
5. **Check it before the next reboot,** as in step 7 below.

## After a replaced card

The kernel's command line, the host's network profile and the host file name the uplink's card by its permanent MAC, and a new card has another one. These steps need the GRUB menu at a console, or a rescue system. With neither, put the old card back.

The boot is held in the initramfs until step 5. Up to there the initramfs keeps answering SSH, whatever fails, and a step can be run again. When a step prints `STOP`, do what it says and don't go on to the next.

1. **Boot without the MAC.** One connected card then gets the host's address, so leave only the uplink connected. Add `rd.bootif=0` to the command line. When it has no `BOOTIF=`, change `ip=` instead, as in step 1 [above](#a-command-line-with-the-cards-old-name).
   - At a console: press `e` on the entry in the GRUB menu, add it to the end of the line that starts with `linux`, and press Ctrl+X. It counts for this boot only.
   - From a rescue system: mount the file system of `/boot`, which isn't encrypted, add it to the end of the `options` line in each file in `loader/entries/`, and reboot.
2. **Hold the boot,** once the initramfs answers:

   ```sh
   ssh root@<ip> 'd=/run/systemd/system/initrd-cleanup.service.d
   mkdir -p $d && : >/run/hold &&
   printf "[Service]\nExecStartPre=/bin/sh -c \"while [ -e /run/hold ]; do sleep 1; done\"\n" >$d/hold.conf &&
   systemctl daemon-reload && echo HELD || echo "STOP: the boot is not held. Do not unlock the host: run this step again."
   for c in /sys/class/net/*; do [ ! -e $c/device ] || echo "card ${c##*/}: MAC $(cat $c/address), $(cat $c/operstate)"; done'
   ```

   Expected: `HELD`, then a line for each card, with its name and its MAC. The one that is `up` is the new card.

3. **Unlock it:** `autark8s host unlock <host>`. The root opens, and the host stays in the initramfs.
4. **Put the new MAC in the network profile.** `<new mac>` is the one from step 2:

   ```sh
   ssh root@<ip> 'mac=<new mac>
   stop() { echo "STOP: $1 Then run this step again."; exit 1; }
   [ -e /run/hold ] || stop "The boot is not held: run step 2."
   card=; for c in /sys/class/net/*; do [ ! -e $c/device ] || [ "$(cat $c/address)" != "$mac" ] || card=${c##*/}; done
   [ -n "$card" ] || stop "No card has the MAC $mac: copy it from step 2."
   grep -q " /sysroot " /proc/mounts || stop "The root is not mounted: run step 3, and wait 10 seconds."
   mount -o remount,rw /sysroot || stop "The root can not be written: see below."
   n=0; for f in /sysroot/etc/NetworkManager/system-connections/*; do
     grep -qE "^address(es)?[0-9]*=<ip>/" "$f" && profile=$f && n=$((n + 1)); done
   [ $n = 1 ] || stop "$n profiles in /sysroot/etc/NetworkManager/system-connections have the address <ip>, not one: see below."
   sed "s/^mac-address=.*/mac-address=$mac/; s/^interface-name=.*/interface-name=$card/" "$profile" >/run/profile &&
     [ -s /run/profile ] && cat /run/profile >"$profile" || stop "$profile was not written: look at it."
   mount -o remount,ro /sysroot && echo 3 >/proc/sys/vm/drop_caches || stop "The root did not become read-only."
   names=$(grep -E "^(mac-address|interface-name)=" "$profile") || stop "$profile names no card: add mac-address=$mac below [ethernet]."
   ! echo "$names" | grep -vxE "mac-address=$mac|interface-name=$card" || stop "$profile names another card."
   echo "READY: $profile on the disk has" $names'
   ```

   Expected: `READY`, with the new MAC. When it says `see below`:
   - **The root can't be written:** the drive or its file system has a fault, and `ssh root@<ip> dmesg` says which. Put the old card back, which needs no change on the root, or repair the root from a rescue system ([the way back](#the-way-back)).
   - **More than one profile:** `ssh root@<ip> 'grep -l "=<ip>/" /sysroot/etc/NetworkManager/system-connections/*'` lists them. Remove the ones that aren't the uplink's, then run the step again.
   - **No profile:** write one, then run the step again:

     ```sh
     ssh root@<ip> 'd=/sysroot/etc/NetworkManager/system-connections
     mount -o remount,rw /sysroot && (umask 077; cat >$d/uplink.nmconnection) &&
     chroot /sysroot chcon --reference=${d#/sysroot} ${d#/sysroot}/uplink.nmconnection &&
     echo WRITTEN || echo "STOP: the profile was not written. The boot is still held: run this again."' <<'END'
     [connection]
     id=uplink
     type=ethernet

     [ethernet]
     mac-address=<new mac>

     [ipv4]
     method=manual
     address1=<ip>/<prefix length>,<gateway>
     dns=<a DNS server>;

     [ipv6]
     method=auto
     END
     ```

5. **Let the boot go on, only after `READY`.** The connection ends, and the system answers about a minute later:

   ```sh
   ssh root@<ip> 'rm /run/hold'
   ```

6. **Put the new MAC in the host file,** in `hardware.uplink.mac`, then run `autark8s host configure <host> --apply`. It changes every kernel's command line, takes out `rd.bootif=0`, and changes the firewall.
7. **Before the next reboot,** check that every line has `ip=<address>::<gateway>:<netmask>:::none` and `BOOTIF=01-<the uplink's MAC, with dashes>`, and none has `rd.bootif`:

   ```sh
   ssh root@<ip> 'grubby --info=ALL | grep ^args; grep ^GRUB_CMDLINE_LINUX= /etc/default/grub; cat /etc/kernel/cmdline'
   ```

## The way back

What you can do depends on what the provider gives besides SSH.

- **SSH to the initramfs:** a host that reaches stage 1 is reachable as root before its root is open. From there, `cryptsetup open /dev/<root partition> root` with the passphrase typed by a person (`autark8s host passphrase <host>` prints it) opens the root, `mount /dev/mapper/root /sysroot` mounts it, and the files on it can be read and fixed. On a mirrored system, `mdadm --assemble --scan` first; the root's LUKS volume is on the array of about `root_gib` that `cat /proc/mdstat` lists.
- **A power cycle:** a reset or a power-off and on, from the provider's panel or API. It is the way out of a hang, and needs nothing on the host.
- **A read-only console**, such as a serial log: it shows where the boot stops, and changes nothing. A serial port shows the kernel's messages only when the host boots with `console=` naming it ([a screen or a serial port](../concepts/consoles.md)).
- **A rescue system, or a console you can type into:** a host that never reaches stage 1, because its boot loader, its initramfs or its network there is broken, needs one of these. Boot the rescue system, open the root as above, and fix it from there. At Hetzner: `autark8s hetzner host rescue <host> --reset`, check the server number and address, then run `autark8s hetzner host rescue <host> --reset --apply`, which stops what runs on the host.
- **With none of these,** a host that doesn't reach stage 1 can't be fixed in place. What is left is the provider's own reinstall of its image, which erases the drives, then [install-a-host.md](../procedures/install-a-host.md) from that image. The data on the host is lost.
