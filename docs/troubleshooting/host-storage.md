# A volume group, LUKS volume, mirror or libvirt pool is missing, or the storage plan refuses

The host file's `storage` block says what a host's drives hold. `autark8s host configure <host>` shows the storage plan first in its dry run: it reads the host, prints the plan that would make it match, with `erases` for every action that loses data, and changes nothing. An empty `actions` list means the host matches.

## Healthy

```sh
ssh root@<ip> 'systemctl is-system-running; cat /proc/mdstat; vgs; virsh pool-list --all; ls /dev/mapper; journalctl -b -u "systemd-cryptsetup@*" --no-pager | tail; lsinitrd -m | grep -x mdraid'
```

- `running`.
- Each array with every drive up, `[UU]`, or still syncing. A mirror's first sync takes hours (about 3 for 2 TB), carries on after a reboot, and the pool is usable meanwhile. While an array syncs, its drives are busy and the VMs on them may write slowly: [host-drives-slow.md](host-drives-slow.md) says how to tell that from a VM that loads them.
- Each volume group of the `storage` block, and its libvirt pool `active` with autostart `yes`, beside the pool `images`.
- One `luks-<id>` mapping per encrypted volume, and no failed `systemd-cryptsetup@` unit.
- On a host with arrays and one system drive, no `mdraid` in the initramfs (so `grep -x mdraid` prints nothing and exits 1): the arrays assemble after the root, and their volumes open by their keyfiles. On a host whose system is on a mirror, `mdraid` stays: see [A system on a mirror](#a-system-on-a-mirror).

Under each volume group:

- **The device:** a GPT partition named after the volume group, a whole drive, or the mirror `/dev/md/<array>`, named in `/etc/mdadm.conf`. On the system array, the mirror `/dev/md/<volume group>` of a partition named after the volume group on each system drive.
- **When encrypted:** a LUKS volume labelled with the volume group's name, with two keys: the keyfile `/etc/luks/<volume group>.key` (64 bytes, mode 0600) and the host's passphrase. `/etc/crypttab` lists it between `# BEGIN storage role` and `# END storage role`, with `nofail`.
- **The boot order:** libvirt's daemons start after the volumes (`/etc/systemd/system/virtqemud.service.d/`), and the kernel command line has `rd.luks.uuid=<the root's LUKS id>`, so the initramfs asks only for the root. Below, `rd.luks.uuid` prints one per installed kernel, and `luks2` prints `1` per encrypted device.

```sh
ssh root@<ip> 'cat /etc/crypttab; ls -l /etc/luks/; grubby --info=ALL | grep -c rd.luks.uuid; for d in $(blkid -t TYPE=crypto_LUKS -o device); do echo "$d $(cryptsetup luksDump $d | grep -c ": luks2")"; done'
```

## An array is degraded

`/proc/mdstat` shows `[U_]` or `[_U]`, or the alert `ArrayDegraded` fires: an array runs on one drive. The host goes on, and a second failure loses what the array holds. Find out first whether the drive failed or the array only lost its member.

On a host whose system is on two mirrored drives, this shows both drives, what each one lacks and the next command, and changes nothing:

```sh
autark8s host replace-drive <host>
```

On any host:

```sh
ssh root@<ip> 'cat /proc/mdstat; lsblk -o NAME,SERIAL,TYPE,MOUNTPOINTS; journalctl -k | grep -i -e md/raid -e "I/O error"; ls -l /dev/disk/by-id/ | grep -e "-part"'
```

- **`recovery = <n>%`, or `resync=DELAYED`:** the member is back, and the array copies to it or waits for its turn. Let it run.
- **The drive failed:** it is gone from `lsblk`, a member shows `(F)`, the kernel logged errors on it, or every array of the system lacks its member on that drive. Replace it. On a system array, `autark8s host replace-drive` does that, by [replacing a drive of a mirrored host](../procedures/replace-a-mirrored-drive.md). On a data mirror, an array of two whole drives beside the system's, [replace it by hand](../procedures/replace-a-drive-of-a-data-mirror.md).
- **The array only lost its member:** the drive is still there, the kernel logged no error on it, and on a system drive other arrays still use it. Add the member back, as below.

**Adding a member back.** On the system's arrays, the missing member is the partition with the same number as the one that is left, on the other drive: 1 for `esp`, 2 for `boot`, 3 for `root`.

```sh
ssh root@<ip> 'mdadm /dev/md/<array> --add /dev/disk/by-id/<the other drive>-part<n> && mdadm --wait /dev/md/<array>; cat /proc/mdstat'
```

- `mdadm: added`, and then `[UU]`. `/boot` takes seconds, once no other array on the same drives syncs. On a mirrored system, `autark8s host prove mirror <host>` then prints `PASS`, on BIOS and on UEFI.
- **Don't reboot before `boot` and `esp` show `[UU]`.** GRUB and the firmware may read the member that isn't copied yet, and the host then stops at `grub rescue>`.
- **`mdadm` can't add it, or the array loses it again:** treat the drive as failed.

On a data mirror, the member is a whole drive. `<absent id>` is one of the two ids in the array's `drives` in the host file: the one whose drive `mdadm --detail /dev/md/<array>` doesn't show as `active sync`.

```sh
ssh root@<ip> 'mdadm /dev/md/<array> --re-add /dev/disk/by-id/<absent id> && mdadm --wait /dev/md/<array>; cat /proc/mdstat'
```

- `mdadm: re-added`, and then `[UU]`.
- **`--re-add for <drive> to <array> is not possible`:** nothing was changed. Check the id. When it is the right one, the array can't take that drive back: [replace it](../procedures/replace-a-drive-of-a-data-mirror.md). Don't use `--add` instead: it overwrites the drive it is given, whichever that is.

**Places that can't be read.** An array shows `[UU]` also when a drive has places it couldn't read or copy: it only lists them. On a mirrored system, `autark8s host prove mirror <host>` prints `WARNING: the array <array> lists places it can't read in <partition> on <drive>: <n>`, then still prints `PASS` and exits 0. Each line of `/sys/block/<array>/md/dev-<partition>/bad_blocks` is a first sector and a length; `<n>` is the number of such lines.

- **The other drive doesn't list the place:** nothing is lost, and the array reads it from there. Replace the drive that lists it.
- **Both drives list the same place:** what was there is gone, and no repair of the array brings it back. The app on it restores from its replicas or its backup. When it is the host's own system, [install the host again](../procedures/install-a-host.md).

## Reading the plan

- `actions` lists, in order, what the run would remove (libvirt pool, volume group, LUKS volume, array, partition, a whole drive with what it holds), resize and create.
- `notes` says what is held or opened: an array that is degraded, recovering or missing a member is left alone, and the rest of the plan goes ahead. A closed LUKS volume the run keeps shows as "would open".
- On a mirrored system, `notes` says "the system array <name> isn't whole" when a drive is missing, blank or without a partition table, or an array is degraded or recovering; nothing on those drives changes ([A system on a mirror](#a-system-on-a-mirror)).
- Partitions named after a volume group of the system array that aren't one mirror on every drive, such as one on one drive only, are deleted and made again only when nothing is on them. The note says so.
- A closed LUKS volume the run doesn't keep is erased without being opened. A volume from an earlier install shows this way.
- **`remove_vg <group> (first overwrites its volumes ...)`:** the group isn't encrypted and still holds the disks of VMs, also of VMs that are shut off. The run writes zeros over each of them before it removes the group, so that no later VM can read them. The line names the volumes, their size on the drives and how long that takes on a hard disk: about 35 minutes for 300 GiB. The run prints nothing meanwhile. Start it from a machine that stays awake and connected: a run that loses its connection has to overwrite everything again.
  - **The data is lost from the moment the overwrite starts,** also when the run is then cut off.
  - **When the run is cut off or the overwrite fails,** the group stays. Run again: it starts from the beginning. An overwrite that had begun goes on without the run, and until it ends (`pgrep -x blkdiscard` on the host prints nothing), a new run stops at `Activate the volume groups`, with `Device or resource busy`.
  - **A volume that was deleted from the group before** isn't overwritten: the group no longer knows where it was. `autark8s cluster sync` overwrites a VM's disk when it deletes it.
- An encrypted group shows no overwrite: its keys are destroyed, which takes seconds.
- **`the array <array> doesn't write to <drive>`:** the run removes a mirror, and that drive failed in it earlier, or is only a spare in it. The line names a partition when the mirror had only that. The run goes ahead, but what it overwrites or erases on the mirror doesn't reach any copy of the mirror's data there. A spare that never took part in the mirror holds none, but the run can't tell. `actions` and `erases` say `but not on <drive>`, and the end of the run prints the same as a `WARNING`.
  - **Without encryption,** what the group's volumes held when the drive dropped out can still be read in that copy, by whoever gets the drive and by a VM whose disk is put on that space.
  - **With encryption,** the copy still opens with the group's old keyfile or the host's passphrase.
  - **While the host uses any of that drive, don't wipe it.** It may hold the system, or the same run may have made a new volume group on it. Any copy of the mirror's data stays there, and a new volume on that space can read it, until the drive is out of use.
  - **Before the drive leaves the host, wipe it whole.** First take it out of the host file, apply that, and check that both commands show nothing on it: `wipefs` prints nothing at all, and `lsblk` only the drive itself. Then overwrite it, which takes about 11 hours for 6 TB on a hard disk:

    ```sh
    ssh root@<ip> 'wipefs /dev/disk/by-id/<drive>; lsblk /dev/disk/by-id/<drive>'
    ssh root@<ip> 'blkdiscard --zeroout /dev/disk/by-id/<drive> && sync /dev/disk/by-id/<drive>'
    ```

  - **When the drive can't be written any more,** destroy it once it is out of use. Don't send it back.
- **`overwrite_moved <group> (where its volumes were moved from, with zeros: ...)`:** the group isn't encrypted and gets smaller, and `pvmove` copies a volume off the space that goes. The run writes zeros over the old copy, so that no later VM can read it. It loses nothing that is in use, so `erases` doesn't list it. 300 GiB takes about 35 minutes on a hard disk, and the run prints nothing meanwhile.
  - **When the run is cut off,** run again: it starts the overwrite from the beginning. Until then, the group has a tag for what is left, `autark8s.overwrite=<extents>`, which `vgs -o vg_name,vg_tags` shows. Leave it: it goes away by itself.
  - **`is still being overwritten`:** the overwrite goes on without the run that was cut off. Wait until `pgrep -x blkdiscard` on the host prints nothing, then run again.
  - **`meant to overwrite the extents <extents>, which the volume <volume> has now`:** if that volume is a VM's disk made since the run that was cut off, its VM can read there what another VM's disk held. If that matters, remove the VM and make it again: `autark8s cluster sync` overwrites its disk when it deletes it.
- Everything the `storage` block doesn't declare is removed: a drive it doesn't use, and anything undeclared on a drive it uses.

## A refusal

The plan refuses before any change, and names the command and the device. On a real run (`--apply`, or a yes in a terminal), one write may come before the refusal: when a kept LUKS volume's keyfile is missing, the run creates `/etc/luks/<volume group>.key` and adds it to that volume, found by its ID. Leave it: the next run uses it.

- **An `/etc/crypttab` line outside the role's block opens a LUKS volume the run would erase.** Something other than the role, an operator or an earlier install, unlocks that volume at boot. The refusal quotes the line and names the device. Check what the volume holds before letting it go:

  ```sh
  ssh root@<ip> 'cryptsetup luksDump <device> | head -20; lsblk <device>'
  ```

  If nothing needs it, delete the line with the command the refusal gives, which matches the line by its volume name, and run again. The next dry run lists the erase:

  ```sh
  ssh root@<ip> "sed -i '/^<name>[[:space:]]/d' /etc/crypttab"
  ```

- **A logical volume it would remove, re-create or shrink is open.** It names the VMs that use it. Remove the VMs with OpenTofu first.
- **A volume group with a thin pool** that someone made by hand: an active pool shows as open with no VM using it, and the plan refuses the group. After an overwrite that was cut off, the run can also stop at `Activate the volume groups` with `transaction_id is 0`. When nothing in the group is needed, overwrite the whole device under it, which takes the group with it, and run again:

  ```sh
  ssh root@<ip> 'pvs -o vg_name,pv_name'
  ssh root@<ip> 'vgchange --activate n <group> && blkdiscard --zeroout <device> && sync <device>'
  ```

- **The system drive isn't the install's GPT layout, or isn't the drive under `/`.** Changing it is a reinstall.
- **A root on md, and `storage.system.on` names a drive:** the host file must name the array. Or the reverse: `system.on` names an array, and the root isn't on one.
- **A mirrored root that isn't the install's:** the root's array isn't RAID1, has a member on a drive the array doesn't list, has no member on a listed drive and isn't degraded, or has no member on any listed drive (the running root isn't the system the host file describes). Or `/boot` isn't an array on the same drives, a drive's table isn't GPT, or `root_gib` or `boot_gib` isn't the partitions' size. Changing it is a reinstall.
- **A volume group on the system array would change size.** A mirror isn't resized in place: take the volume group out of the host file and run, then put it back with the new size and run again. Its volumes are lost, and without encryption the first run overwrites them, which can take hours ([Reading the plan](#reading-the-plan)). It refuses while a VM uses one.
- **A change on the system drives while the system array isn't whole:** a volume group added, removed, resized or encrypted differently, or a stray partition to delete. Make it whole first with [replace-a-mirrored-drive.md](../procedures/replace-a-mirrored-drive.md), then run again.
- **A volume group on a drive of the system array, rather than `on` the array.** Put it on the array.
- **Partitions named after a volume group of the system array that aren't one mirror, and hold something:** an md superblock, a LUKS header or a signature, on one drive only, for example, or an array of them that isn't running. It may be the only copy of that volume group's data, so it isn't deleted. The refusal names what each drive holds. Check them by hand (`mdadm --examine`, `cryptsetup luksDump`); to remove them, take the volume group out of the host file and run.
- **A volume group on the system array has the name of a declared array.** Its mirror would be `/dev/md/<name>` too. Rename one of them.
- **Something doesn't fit:** a drive is missing, the slices are larger than the drive, or an array carries no volume group.
- **Two devices are the same by their ID, "one is a copy":** a drive that was cloned with `dd` or a cloning dock, or a partition table copied without new GUIDs, is attached beside the original. The refusal names both, with their drives, and the action that would change one. The plan doesn't choose between them.
  1. Find the one the host uses: `lsblk -o NAME,SERIAL,TYPE,MOUNTPOINTS` shows what is open on each.
  2. Shut the host down and take the other drive out, or, if nothing on it is needed, wipe it.
  3. If both have to stay, as after an interrupted drive replacement, follow step 5 of [replacing a mirrored drive by hand](../procedures/replace-a-mirrored-drive-by-hand.md#5-copy-the-partition-table-from-the-good-drive).
  4. Run again.

  With nothing to change on either, the run goes on, and `notes` names both. Only a full copy of the system drive is refused then too, as `/etc/fstab` names two file systems. Take the copy out before the host's next boot: the boot opens volumes by the same IDs, and may open the copy's.

- **A drive "can't be read with" a command, "so it may hold a copy":** a drive that isn't in `hardware.drives` shows partitions, or its signatures can't be listed, and the plan would remove or resize something. The refusal names the drive and the command.
  1. Run the command by hand on the host: it prints why it fails, such as `Input/output error` on a failing drive or a damaged partition table.
  2. Take the drive out. If nothing on it is needed and it can be written, wipe it instead: `lsblk -o NAME,SERIAL,TYPE,MOUNTPOINTS` shows whether it is the one the refusal names, and that nothing on it is in use.
  3. Run again.

  **"Can't be read clearly: the kernel has …":** the drive's partition table was changed, and the kernel still has the old one. Run the `blockdev --rereadpt` command the refusal gives, which reads the table again and writes nothing, then run again. `Device or resource busy` means something on the drive is in use.

  A run that removes and resizes nothing goes on, and `notes` names the drive. A blank drive or an empty card reader is not refused.

- **What it reads doesn't add up:** a command failed or printed nothing, or two tools disagree about a device. Run the named command by hand. When udev was still probing, a second run is enough.

- **A keyfile isn't 64 bytes** (`/etc/luks/<volume group>.key holds <n> bytes, not the 64 random bytes this role writes`). An earlier run failed while it wrote the keyfile, on a full root for one, and left it short or empty. cryptsetup takes any file as a key: if an earlier run formatted the volume with that file, or added it as a key, the volume opens for anyone with a file of the same bytes. Give the volume a new keyfile, on the host:

  1. **Find the volume's device:** `mdadm --assemble --scan`, which assembles an array the volume may be on, then `blkid -L <volume group>`. If that prints nothing, no volume was formatted: delete the file and go to step 4.
  2. **Check that the host's passphrase opens the volume,** typing what `autark8s host passphrase <host>` (on your workstation) prints:

     ```sh
     cryptsetup open --test-passphrase <device>
     ```

     `No key available with this passphrase`, with the passphrase typed right, means the short keyfile may be the volume's only key. Make the passphrase a key first, typing it at the prompt, and check again. If this fails with the same message, the file is no key either, and the volume opens only with an earlier passphrase:

     ```sh
     cryptsetup luksAddKey --key-file /etc/luks/<volume group>.key <device>
     ```

  3. **Take the short key off the volume, and delete the file,** only once the passphrase opens the volume:

     ```sh
     cryptsetup luksRemoveKey <device> /etc/luks/<volume group>.key
     rm /etc/luks/<volume group>.key
     ```

     `No key available with this passphrase` from `luksRemoveKey` means the file was never a key of the volume: delete it all the same.

  4. **Run `autark8s host configure <host> --apply` again:** it writes a new 64-byte keyfile, opens a closed volume with the passphrase and adds the keyfile to it (or formats a volume that does not exist yet).

A real run finds each device again right before it changes it: a partition by its number on the drive's `/dev/disk/by-id` name, with the GUID and the start of the plan, and an array, a LUKS volume or a physical volume by its UUID on that partition. Before removing one it also checks that nothing is mounted or open on it, and that it isn't the root's, `/boot` or the volume group `system`. A check that fails stops the run there, names what it found, and leaves that device as it was. Run again for a new plan.

## A system on a mirror

A host whose `storage.system.on` names an array has its system on a RAID1 mirror of that array's drives. The install makes its arrays over the same partition of every drive: the EFI partition's (metadata 1.0, mounted at `/boot/efi`), `/boot`'s, and the root's, which holds its LUKS volume and the volume group `system`. Their superblocks are named `<host>:esp`, `<host>:boot` and `<host>:root`. Each drive also has a BIOS boot partition, in no array. The storage role never changes them. A host installed with v0.2 or earlier has the partition of one firmware only, as number 1: the EFI partition on UEFI, or the BIOS boot partition and no `esp`.

```sh
ssh root@<ip> 'cat /proc/mdstat; cat /etc/mdadm.conf; systemctl is-active mdmonitor; grep -o "rd.md.uuid=[^ ]*" /proc/cmdline; lsinitrd -m | grep -x mdraid; for d in /dev/disk/by-id/<drive>...; do sgdisk -p $d; done'
```

**Healthy:**

- Every array shows `[UU]`.
- Each drive has the same partitions, at the same numbers and sectors: 1 the EFI partition, 2 `/boot`, 3 the root, 4 the BIOS boot partition, which comes first on the drive, then one per volume group on the array, named after it.
- `/etc/mdadm.conf` holds the install's `ARRAY` lines, one per array it made, and one per volume group's array between `# BEGIN storage role` and `# END storage role`. `mdmonitor` is `active`.
- The kernel command line has `rd.md.uuid=<the root's array>`, on a host of our own install one for `/boot`'s array too, and the initramfs holds `mdraid`.
- The storage plan of `autark8s host configure <host>` has no `actions`.

**Degraded:** a drive failed, was removed from the arrays, isn't on the host any more, or is on it and blank, such as a new drive before the replacement procedure copies the partition table to it.

- The arrays show `[U_]` or `[_U]`, and the alert `ArrayDegraded` fires.
- The host keeps running from the other drive, and a reboot still reaches the unlock ([host-boot-and-unlock.md](host-boot-and-unlock.md)).
- The plan's note says "the system array <name> isn't whole", naming a drive that is blank or has no partition table, with what it holds, and each array and what it has left.
- `autark8s host configure <host> --apply` still runs through, unless the plan would change something on the system drives. That is a refusal that names each change and points at the procedure below, until the array is whole again. Such a change is:
  - a volume group on the system array added, removed, resized, or encrypted differently;
  - a stray partition on a system drive, which the plan would delete.
- **A LUKS volume, LVM or an array on a whole system drive** can refuse the plan too, with "a removal would reach the system drive /dev/<drive>; nothing was planned". The note, where the plan prints one, says what the drive holds.
- **A failing drive that still answers but reads badly** refuses the whole plan instead of holding it, and the `host` play stops at the storage role. The refusals say two tools disagree about a device on that drive, such as "wipefs finds a partition table (…) on /dev/<drive>, and sfdisk reads none", or "mdadm --detail of /dev/<array> names …, and mdadm --examine --scan names …". The device they name is on the failing drive. Nothing is changed while the plan refuses. Take its members out of the arrays (step 2 of the procedure), and have it swapped or wipe it: once the drive is gone or blank, the plan holds with its note and the play runs.
- Replace the drive with [replace-a-mirrored-drive.md](../procedures/replace-a-mirrored-drive.md). Afterwards `autark8s host prove mirror <host>` prints `PASS` when every array, the boot loaders of each drive and `mdadm.conf` are as they should be ([what it checks of the boot loaders](host-boot-and-unlock.md#what-prove-mirror-says-of-the-boot-loaders)); `autark8s host prove mirror <host> --degraded <drive id>` proves a host that is meant to be missing that drive.

**Rebuilding:** a member was added back, and the array copies to it.

- `/proc/mdstat` shows `recovery = <n>%` and a finish time. A rebuild takes as long as the array is big: minutes for `/boot` and the root, 9 to 14 hours for a volume group that takes the rest of a 6 TB HDD.
- The plan holds the system drives with the same note until every array is `[UU]` again.
- **An `autark8s host configure` run is slow, not hung,** while a big array rebuilds or syncs: the storage dry run takes several minutes where it usually takes under a minute on an idle host, because `mdadm --examine` of each whole drive waits on the HDDs' heads. Let it run.

## Causes seen

- **One array of a mirrored system lacks a member since the install:** AlmaLinux's installer starts an array also when it can't open one of its partitions at that moment, and goes on without it. Add the member back ([An array is degraded](#an-array-is-degraded)). [How it happens](../../design/mirrored-drives/a-member-lost-at-install.md).
- **`degraded` after a reboot, with a volume group missing:** its LUKS volume didn't open. `journalctl -b -u "systemd-cryptsetup@*"` says why; the keyfile or its `crypttab` line is missing. `autark8s host configure <host> --apply` writes both again (if the keyfile exists and isn't 64 bytes, it refuses until you follow the keyfile refusal steps above).
- **A host installed over an older install asks for the old volume's passphrase at boot:** see [host-boot-and-unlock.md](host-boot-and-unlock.md).

## Checking the passphrase stays off the host's disk

A storage run sends the passphrase over SSH's input, never as a file. To see it on a run that formats a LUKS volume:

```sh
(
  folder="$(mktemp -d)" || exit
  trap 'rm -rf "$folder"' EXIT
  autark8s host configure <host> --apply --trace "$folder/trace"
  grep -c 'AnsiballZ_' "$folder/trace"
)
```

The count is `0`. A `PUT … AnsiballZ_` line means a module went to the host as a file, with its arguments: tell an admin. When the count is `0` and `no_log` held on the tasks that handle the passphrase, the trace holds no secret; only you can read the file while it exists, in case one ever leaks.
