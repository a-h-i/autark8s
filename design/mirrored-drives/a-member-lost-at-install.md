# A member lost at install

AlmaLinux's installer can start one of a mirror's arrays with a single drive and go on without a word. The host then keeps one copy of what that array holds, seen for `/boot`. This page says how that happens, how to recognise it, what is not known, and why the install repairs it at its end.

Seen in CI three times on a BIOS mirror ([#766](https://github.com/a-h-i/autark8s/issues/766)). Shown in VMs on 2026-12-29 with AlmaLinux 10.3's installer, kernel 6.12.0-264, mdadm 4.4, and two virtio drives (BIOS) or two NVMe drives (UEFI) in QEMU.

## What goes wrong

1. **Our `%pre` makes the arrays whole,** with `mdadm --create` (`kickstart-pre.sh`).
2. **Anaconda stops every array, and starts each one again, twice:** once to look at it, once to use it.

   ```text
   mdadm --stop /dev/md/boot
   mdadm --assemble /dev/md/boot --run --uuid=<uuid> /dev/vda2 /dev/vdb2
   ```

3. **One member can't be opened at that moment.** `--run` starts an array also when a member is missing. mdadm prints `has been started with 1 drive (out of 2)` and exits 0, so Anaconda goes on.
4. **The first write puts the other member out of date.** Every later start leaves it out, also one that names both.
5. **At the next boot the kernel starts the array at once with one drive.** Nothing adds the other one back.

Each array goes through this by itself, so `/boot` can lose a member while the root keeps both.

## How to recognise it

- **On the host:** `/proc/mdstat` shows `[2/1]` for one array and `[2/2]` for the others.
- **In the console log of a boot:** the array starts with one drive although both drives were there.

  ```text
  [    2.644668] md/raid1:md126: active with 1 out of 2 mirrors     <- boot
  [    2.926899] md/raid1:md127: active with 2 out of 2 mirrors     <- root
  ```

- **On an installed host,** BIOS or UEFI, `autark8s host prove mirror <host>` prints `FAIL:` and names the array that lacks a member.
- **In Anaconda's `storage.log`,** under `/var/log/anaconda` on the host and in `/tmp` in the installer. This is the line to look for:

  ```text
  INFO:program:Running [29] mdadm --assemble /dev/md/boot --run --uuid=<uuid> /dev/nvme0n1p2 /dev/nvme1n1p2 ...
  INFO:program:stdout[29]: mdadm: /dev/md/boot has been started with 1 drive (out of 2).
  ```

- **In the install's own output,** when it repaired the array: `install: the array of /boot had lost /dev/vda2, on the drive <id>: added back`.
- **In CI, on main,** each run of `install-vm` keeps these logs and `mdadm --examine` of every member. A repair nobody forced is a warning on the run.

## How it was shown

- **A busy member.** With `vdb2` opened with `O_EXCL`, the `mdadm --assemble --run` above printed `has been started with 1 drive (out of 2)` and exited 0.
- **A member that is gone for a moment.** When something closes a whole drive that it had open for writing, udev has the kernel read the partition table again if no partition is in use. The partitions go away and come back. While Anaconda has every array stopped, nothing uses them. With `/dev/vdb` opened for writing and closed right before each start, the 19th try started `boot` with one drive.
- **The boot that follows.** The members were then offered one by one with `mdadm --incremental`, as udev does at a boot: `boot` started with 1 of 2 and `root` with 2 of 2, and `vdb2` was refused.
- **Whole installs.** `mdadm` in the installer was replaced by a script that left one drive's member out of the start of `boot`, and on UEFI of `esp` too. The install added each member back, and the host came up with every array whole.

## What is not known

- **What closes a drive at that moment in a real install.** Nobody has caught it. 48 rounds of the same stops and starts in an idle installer lost nothing, and 31 kept logs of whole installs show no partition table read again in that window.
- **Whether that is the way it happens at all.** Anything that holds the member for a moment has the same result.
- **Why CI sees it.** A busy machine makes the window longer: a guess.
- **Whether it has happened on a real server.**

## Why the install repairs it, and doesn't prevent it

`kickstart-mirror.sh` looks at every array at the end of `%post`, after everything else that writes to the drives.

- **It doesn't depend on the cause,** which we don't know. Whatever took the member away, the end of the install sees that it is missing.
- **It says so.** A repair nobody hears of would hide a failing drive, and would keep the cause unknown.
- **It never adds back a member that md marked `faulty`.** That drive had an error during the install, and the install fails and names it.
- **It fails the install when an array stays without a member,** or when two arrays hold the partitions of one number. Nothing runs on the host yet, so installing again costs the least now.
- **When it runs doesn't matter for `/etc/mdadm.conf` or the initramfs.** Both name an array by its UUID, which doesn't change when a member is added.

**Not chosen: a udev rule in the installer that stops it from watching whole drives.** It would close the one way we could force. We have not seen that way happen in an install, so we could not tell whether the rule helped. And an install once failed because udev's record of a member was old (#217): telling udev to look less risks bringing that back. A log that shows a partition table read again right before a short start would reopen this.

## Why the install waits for /boot

A member added back is copied from the other one, and md copies one array of a drive at a time. Behind the root's first sync, which takes hours on HDDs, `/boot` would wait (`resync=DELAYED`) past the end of the install.

- **For md that is no harm.** The copy goes on at the next start of the array.
- **For GRUB it is.** `mdadm --add` gives the member its role at once: `Device Role : Active device 0`, beside `Recovery Offset : 0`. GRUB reads the role, and neither the recovery offset nor the event count ([its source](https://github.com/rhboot/grub2/blob/fedora-43/grub-core/disk/mdraid1x_linux.c)). An installed VM had its first drive's member of `/boot` emptied, added back and not copied yet when its power was cut. It did not start again:

  ```text
  error: ../../grub-core/fs/fshelp.c:257:file `/grub2/i386-pc/normal.mod' not found.
  Entering rescue mode...
  grub rescue>
  ```

- **Firmware that reads the EFI partition knows nothing of md at all,** so the same holds there. This was not tried.

So the install waits for `/boot` and `/boot/efi`, and has md copy them beside the root's sync: `echo 1 > /sys/block/<md>/md/sync_force_parallel`. 1 GiB took 7.5 seconds beside a root in its first sync. The wait ends after five minutes at most, or when the copy stops, and the install then fails and says how far the copy was. It holds for every member that isn't copied yet, whoever added it. The install doesn't wait for the root, which nothing reads before md does. It only checks that a copy to the missing member runs or is queued.
