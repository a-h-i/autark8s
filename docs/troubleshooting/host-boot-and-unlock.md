# A host doesn't come back after a reboot, or its unlock doesn't work

**Only if someone has begun to recover a cluster that had a VM on this host since the host went down, or may have:** keep the host off, and don't unlock it. Its VMs start with it and can bring the old cluster back beside the new one: see [the host doesn't answer](control-plane-failed.md#the-host-doesnt-answer).

## Healthy

A host with an encrypted root boots in two stages ([an encrypted root, and its unlock](../concepts/encrypted-root.md)):

1. About two minutes after the reboot, the initramfs answers on port 22 with the installed system's host key, and asks for the root's passphrase, and for no other volume.
2. `autark8s host unlock <host>` prints `<ip>: passphrase accepted`. Port 22 then refuses connections for about a minute, until the system's own SSH answers. The command waits for that, and prints `<ip>: the system answers over SSH`. The other encrypted volume groups open by their keyfiles.

A host whose system is on a mirror (`storage.system.on` names an array) boots the same way:

- The boot loaders are on every drive of the mirror, so the firmware boots from either.
- The initramfs assembles the arrays the command line names with `rd.md.uuid=`, then asks for the root's passphrase.
- With a drive whose members were removed from the arrays first (`mdadm --fail --remove`), it doesn't wait: the root's array starts a few seconds into the boot. Only a member the arrays still expect and that is missing, such as a drive that died between a shutdown and the boot, makes it wait, up to two thirds of `rd.retry`, before it starts the root's array degraded. In a VM the passphrase prompt came 131 seconds into such a boot.

**BIOS or UEFI:** a host that `autark8s host install` set up with v0.3 or later starts with either, from each system drive. A firmware switched from one to the other, or the drives moved to another server, still start it. A host from an earlier release, or from Hetzner's `installimage`, has one boot loader and starts only in the mode it was installed in. Nothing converts it but a new install.

### What `prove mirror` says of the boot loaders

`autark8s host prove mirror <host>` looks at the boot loader of the mode the host runs in, and on a host with both at the other one too:

- **It fails when one is missing,** and names the drive and the boot loader. [Write the BIOS boot loader or the boot entry again](../procedures/replace-a-mirrored-drive-by-hand.md#the-boot-loader-on-the-drive-that-stays).
- **It fails when a file is missing from the EFI partition,** and names the file. `dnf reinstall shim-x64 grub2-efi-x64` on the host puts them all back, `EFI/BOOT/BOOTX64.EFI` too.
- **It fails when the drives have different BIOS boot loaders.** One that is older than GRUB's files in `/boot` may not start.
- **It warns when the BIOS boot loader is the same on every drive and older than the installed package.** The host still starts with it, without the package's fixes. Bring it up to date with the service below.
- **On a host that runs with BIOS it says nothing of boot entries,** which can't be read there. It checks that `EFI/BOOT/BOOTX64.EFI` is on the EFI partition, the file UEFI falls back to.
- **After a host installed with BIOS has started with UEFI,** it fails for a drive without a boot entry. The host starts, and [the entry is made by hand](../procedures/replace-a-mirrored-drive-by-hand.md#the-boot-loader-on-the-drive-that-stays).

### `autark8s-boot-loaders.service` has failed

On a host with both boot loaders, the service compares them with the installed packages at each boot and in `autark8s host update`. It writes the one for BIOS on the drives where it is old or missing. When something is still wrong after that, the unit is a failed one, and `host update` ends with an error.

```sh
ssh root@<ip> '/usr/local/libexec/autark8s-boot-loaders-check'      # the state of every part, on each drive; changes nothing
ssh root@<ip> 'journalctl -u autark8s-boot-loaders.service'         # what was written, and GRUB's own error
ssh root@<ip> 'systemctl start autark8s-boot-loaders.service'       # tries again
```

- **`uefi` is `old` or `missing`:** `autark8s host configure <host> --apply` puts the files back from their packages. The service only reports them, as that needs the network.
- **`bios-boot-code` or `bios-core-image` is `old` or `missing`:** with BIOS, the server may not start from the drive that is named. It starts from the other one when that one's parts are `current`. UEFI is not affected.
- **`bios-boot-partition` is `missing`:** the drive has no room for the BIOS boot loader. [Partition it again](../procedures/replace-a-mirrored-drive-by-hand.md) as the other drive is.
- **A part is `unreadable`:** its `reason` holds the error. For a drive, the other one is still checked and written.
- **When it fails again,** look at the drive's health ([a drive that fails](host-storage.md)). Replace a drive that can't be written with [`host replace-drive`](../procedures/replace-a-mirrored-drive.md), which writes both boot loaders on the new one.

## Which stage is it in

```sh
ssh root@<ip> 'test -e /etc/initrd-release && echo initramfs || systemctl is-system-running'
```

- **No answer at all:** it is rebooting, in the minute after an unlock, or the initramfs has no network. The provider's console, where it has one, shows how far the boot got. At Hetzner, `autark8s hetzner host status <host>` shows what answers SSH. An unknown or changed key, including a fresh rescue key, also gives `unreachable`. Verify the key independently before trusting it. Use `--no-ssh` to check Robot alone.
- **No answer, because the server broke or was cancelled and never starts again with its disks:** [remove it](../runbooks/remove-a-host-that-is-gone-for-good.md).
- **`initramfs`:** go on below.
- **`running`:** it booted. `degraded` or `starting`: `systemctl --failed`, then [host-storage.md](host-storage.md).

## In the initramfs

```sh
ssh root@<ip> 'grep -h "^Message=" /run/systemd/ask-password/ask.*; ls /dev/mapper; cat /proc/cmdline; systemctl list-jobs --no-pager'
```

- `Message=` names the volume that is asked for. The root's volume shows with the drive's model; its id is the `rd.luks.uuid=` value on the command line.
- `/dev/mapper` lists `luks-<id>` once a volume is open.
- The command line holds `rd.neednet=1 ip=<address>::<gateway>:<netmask>:::none BOOTIF=01-<the uplink's MAC, with dashes>` and `rd.luks.uuid=<the root's LUKS id>`.
- On a mirrored system, it also holds `rd.md.uuid=<the root's array>`, on a host of our own install one for `/boot`'s array too, and `cat /proc/mdstat` shows the arrays it names, `[UU]`, or `[U_]` with a drive gone.

## Causes seen

- **It asks for a volume that isn't the root's, and the root is never asked for:** the command line has no `rd.luks.uuid`, and a LUKS volume on another drive is asked for first. The prompt waits forever. Stopping its unit lets the boot go on (this changes the running initramfs only): `systemctl stop "systemd-cryptsetup@luks\x2d<id with each - written as \x2d>.service"`. Then set the argument for good by running `autark8s host configure <host> --apply`.
- **A mirrored host with a drive gone asks for nothing for about two minutes:** the drive went missing without its members being removed from the arrays first, and the initramfs waits for them before it starts the root's array degraded. `autark8s host unlock` waits up to four minutes for the prompt.
- **A mirrored host assembles arrays other than the root's and `/boot`'s in the initramfs, or asks for their volumes:** the command line has no `rd.md.uuid`. `autark8s host configure <host> --apply` sets it, beside `rd.luks.uuid`.
- **`autark8s host unlock` says the host asked for no passphrase:** nothing was sent. The host is already unlocked, still rebooting, or not reachable. Or it stayed in the initramfs for four minutes and never asked (not seen live): check it as in [In the initramfs](#in-the-initramfs).
- **`autark8s host unlock` says the host asked again, or is still asking:** the passphrase in `ansible/inventory/host_vars/<host>.sops.yaml` doesn't open the volume named in the message. Every real `autark8s host install` replaces the passphrase, so a host installed from another checkout, or whose install's file was never committed, may want the one before it. The error prints how to read it from an earlier commit of the file, run from the project's root: `git log --oneline -- <file>`, then `git show <commit>:./<file> | sops decrypt --input-type yaml --output-type yaml --extract '["luks_passphrase"]' /dev/stdin`.
- **`autark8s host unlock` says the host's system did not answer over SSH:** the passphrase was accepted, and for ten minutes the installed system did not answer. The error's `the last try` is what the last connection ended on. `the initramfs still answers` means that the boot stopped after the root was opened. A refused or timed-out connection means that the system is still starting, hangs, or has no network: look at the provider's console, then [Which stage is it in](#which-stage-is-it-in). A refused login or host key means that the system answers, but not to this `ssh`: try `ssh root@<ip>` with the same options.
- **SSH refuses the host key:** after an install by hand, or a restored `known_hosts`, the address still has the old key. `ssh-keygen -F <ip>` lists what your `known_hosts` holds for it.
- **The host doesn't boot at all after a run that wrote the system drive's partition table:** GRUB's first stage sits in the same sector as the table. [Write it again from a rescue system](#write-the-boot-loader-from-a-rescue-system). To compare before a reboot: `dd if=/dev/disk/by-id/<system drive> bs=440 count=1 status=none | sha256sum` before and after the run. On a mirrored system, do it for every drive of the mirror: the storage role adds a partition per volume group to each.
- **The initramfs never answers, and the host's hardware changed since its last boot:** no card has the host's address in the initramfs. The command line names a card that isn't there.
  - **The uplink's card was replaced:** go to [After a replaced card](#after-a-replaced-card).
  - **A drive or another card was added, taken out or died:** the command line has the card's old name. Go to [A command line with the card's old name](#a-command-line-with-the-cards-old-name).

## A command line with the card's old name

A host whose kernel command line has `ip=<address>::<gateway>:<netmask>::<name>:none` and no `BOOTIF=` names the uplink by its old name. These steps need the GRUB menu at a console, or a rescue system. With neither, put the hardware back as it was.

1. **Boot without the name.** One connected card then gets the host's address, so leave only the uplink connected. Take out `<name>` and leave the colons around it: `ip=<address>::<gateway>:<netmask>:::none`. If the uplink's card was replaced too, also add `rd.bootif=0` to the end of the line.
   - At a console: press `e` on the entry in the GRUB menu, change the line that starts with `linux`, and press Ctrl+X. It counts for this boot only.
   - From a rescue system: mount the file system of `/boot`, which isn't encrypted, change the `options` line in each file in `loader/entries/`, and reboot.
2. **If the uplink's card was replaced too,** go on with step 2 of [After a replaced card](#after-a-replaced-card), not here.
3. **Unlock it:** `autark8s host unlock <host>`.
4. **Run `autark8s host configure <host> --apply`.** Every kernel's command line then names the card by its MAC.
5. **Check it before the next reboot,** as in step 6 below.

## After a replaced card

The kernel's command line, the host's network profile, the firewall and the host file name the uplink's card by its permanent MAC, and a new card has another one. These steps need the GRUB menu at a console, or a rescue system. With neither, put the old card back.

1. **Boot without the MAC.** One connected card then gets the host's address, so leave only the uplink connected. Add `rd.bootif=0` to the command line. When it has no `BOOTIF=`, change `ip=` as well, as in step 1 [above](#a-command-line-with-the-cards-old-name).
   - At a console: press `e` on the entry in the GRUB menu, add it to the end of the line that starts with `linux`, and press Ctrl+X. It counts for this boot only.
   - From a rescue system: mount the file system of `/boot`, which isn't encrypted, add it to the end of the `options` line in each file in `loader/entries/`, and reboot.
2. **Only if the host was last configured with a release before v0.3, or you don't know:** have the system keep the initramfs's network, once the initramfs answers and before the unlock. On a later release the host does it by itself, and the command changes nothing more:

   ```sh
   ssh root@<ip> 'sed -i "/^org.freedesktop.NetworkManager.origin=nm-initrd-generator$/d" /run/NetworkManager/system-connections/*.nmconnection && echo KEPT'
   ```

   Expected: `KEPT`.

3. **Unlock it:** `autark8s host unlock <host>`. It ends once the system answers SSH, about a minute later. When it fails, read [its last try](#causes-seen) first. Only with the network confirmed lost, power cycle the host, and start at step 1 with step 2.
4. **Put the new card in the host file:** `autark8s host pull <host>`. It prints the new `mac`.
5. **Repair the host:** look at `autark8s host configure <host>`, which says which profile gets the new MAC, then answer yes, or run it with `--apply`. It changes the profile and switches the host to it, then changes every kernel's command line, takes out `rd.bootif=0`, and changes the firewall. Until then the API ports, the nodes' way out and the vSwitch are closed on this host.
   - **It stops and names the saved profiles:** none has the host's address, or more than one has. Do what the message says, then run it again.
   - **It says that a saved profile doesn't come up by itself:** run the command it prints, then run it again.
   - **It says that the activation failed, or the host stops answering:** NetworkManager was asked to go back to the network the host had. Without an answer from the run, it tries that by itself when its checkpoint ends, 80 seconds after the switch began. Wait two minutes, then check that `ssh root@<ip> 'nmcli connection show --active'` answers. When it doesn't, power cycle the host and start at step 1. `nmcli connection show <profile>` on the host shows what is wrong with the profile, such as its gateway.
   - **It stopped for another reason:** run it again.
6. **Before the next reboot,** check that every line has `ip=<address>::<gateway>:<netmask>:::none` and `BOOTIF=01-<the uplink's MAC, with dashes>`, and none has `rd.bootif`:

   ```sh
   ssh root@<ip> 'grubby --info=ALL | grep ^args; grep ^GRUB_CMDLINE_LINUX= /etc/default/grub; cat /etc/kernel/cmdline'
   ```

## The way back

What you can do depends on what the provider gives besides SSH.

- **SSH to the initramfs, with an encrypted root only:** a host that reaches stage 1 is reachable as root before its root is open. The command below holds the boot there, and `autark8s host unlock` then opens the root. It goes on to wait for the system, which the held boot never starts: once it has printed `passphrase accepted`, stop it with Ctrl-C. The root's files are under `/sysroot`, read-only until `mount -o remount,rw /sysroot`. `rm /run/hold` lets the boot go on. The initramfs of a root that isn't encrypted answers no SSH: use a rescue system.

  ```sh
  ssh root@<ip> 'd=/run/systemd/system/initrd-cleanup.service.d
  mkdir -p $d && : >/run/hold &&
  printf "[Service]\nExecStartPre=/bin/sh -c \"while [ -e /run/hold ]; do sleep 1; done\"\n" >$d/hold.conf &&
  systemctl daemon-reload && systemctl show -p ExecStartPre initrd-cleanup.service | grep -q /run/hold &&
  echo HELD || echo "STOP: the boot is not held. Do not unlock the host: run this again."'
  ```

- **A power cycle:** a reset or a power-off and on, from the provider's panel or API. It is the way out of a hang, and needs nothing on the host.
- **A read-only console**, such as a serial log: it shows where the boot stops, and changes nothing. A serial port shows the kernel's messages only when the host boots with `console=` naming it ([a screen or a serial port](../concepts/consoles.md)).
- **A rescue system, or a console you can type into:** a host that never reaches stage 1, because its boot loader, its initramfs or its network there is broken, needs one of these. Boot the rescue system, open and mount the root as [below](#write-the-boot-loader-from-a-rescue-system), and fix it from there. At Hetzner: `autark8s hetzner host rescue <host> --reset`, check the server number and address, then run `autark8s hetzner host rescue <host> --reset --apply`, which stops what runs on the host.
- **With none of these,** a host that doesn't reach stage 1 can't be fixed in place. What is left is the provider's own reinstall of its image, which erases the drives, then [install-a-host.md](../procedures/install-a-host.md) from that image. The data on the host is lost.

## Write the boot loader from a rescue system

For a host started with BIOS whose GRUB is missing from a drive the firmware starts from, such as a console that stops at `GRUB`. Run on mirrored hosts in a VM, with an encrypted root and without, from AlmaLinux's installer. In the rescue system, as root:

```sh
mdadm --assemble --scan
lsblk -o NAME,SIZE,FSTYPE,TYPE
```

- `/boot` is the `ext4` of about 1 GiB, on a mirrored host on an array, such as `md126`, otherwise on a partition.
- The root is what is on the array or partition of about `root_gib`: `crypto_LUKS` when it is encrypted, `LVM2_member` when it isn't.
- `mdadm` prints `No arrays found` when the rescue system has started them already.

**An encrypted root only:** open it, which asks for the passphrase (`autark8s host passphrase <host>` prints it):

```sh
cryptsetup open /dev/<the root's device> root
```

Then mount the system and write GRUB to `<drive>`, on a mirrored host to each that lacks it:

```sh
vgchange -ay system && mount /dev/system/root /mnt && mount /dev/<the device of /boot> /mnt/boot &&
  mount --rbind --make-rslave /dev /mnt/dev && mount --rbind --make-rslave /proc /mnt/proc &&
  mount --rbind --make-rslave /sys /mnt/sys && mount --rbind --make-rslave /run /mnt/run &&
  chroot /mnt grub2-install --target=i386-pc /dev/disk/by-id/<drive>
```

- It prints `Installation finished. No error reported.` With an array of the mirror not whole it also warns about a ``physical volume `(null)'``, which is harmless.
- Any other end means that GRUB wasn't written: a mount that fails stops it before `grub2-install`. Put right what the last line names, run `umount -lR /mnt`, and run the block again.
- Then `sync`, and restart the server from its own drives. An encrypted root asks for its passphrase as always.
