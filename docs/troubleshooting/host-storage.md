# A volume group, LUKS volume, mirror or libvirt pool is missing, or the storage plan refuses

The host file's `storage` block says what a host's drives hold. `autark8s-ansible storage <host>` is the dry run: it reads the host, prints the plan that would make it match, and changes nothing. An empty `actions` list means the host matches.

## Healthy

```
ssh root@<ip> 'systemctl is-system-running; cat /proc/mdstat; vgs; virsh pool-list --all; ls /dev/mapper; journalctl -b -u "systemd-cryptsetup@*" --no-pager | tail; lsinitrd -m | grep -x mdraid'
```

- `running`.
- Each array with every drive up, `[UU]`, or still syncing. A mirror's first sync takes hours (about 3 for 2 TB), carries on after a reboot, and the pool is usable meanwhile.
- Each volume group of the `storage` block, and its libvirt pool `active` with autostart `yes`, beside the pool `images`.
- One `luks-<id>` mapping per encrypted volume, and no failed `systemd-cryptsetup@` unit.
- On a host with arrays and one system drive, no `mdraid` in the initramfs: the arrays assemble after the root, and their volumes open by their keyfiles. On a host whose system is on a mirror, `mdraid` stays: see [A system on a mirror](#a-system-on-a-mirror).

Under each volume group:

- **The device:** a GPT partition named after the volume group, a whole drive, or the mirror `/dev/md/<array>`, named in `/etc/mdadm.conf`. On the system array, the mirror `/dev/md/<volume group>` of a partition named after the volume group on each system drive.
- **When encrypted:** a LUKS volume labelled with the volume group's name, with two keys: the keyfile `/etc/luks/<volume group>.key` (mode 0600) and the host's passphrase. `/etc/crypttab` lists it between `# BEGIN storage role` and `# END storage role`, with `nofail`.
- **The boot order:** libvirt's daemons start after the volumes (`/etc/systemd/system/virtqemud.service.d/`), and the kernel command line has `rd.luks.uuid=<the root's LUKS id>`, so the initramfs asks only for the root.

```
ssh root@<ip> 'cat /etc/crypttab; ls -l /etc/luks/; grubby --info=ALL | grep -c rd.luks.uuid; for d in $(blkid -t TYPE=crypto_LUKS -o device); do echo "$d $(cryptsetup luksDump $d | grep -c ": luks2")"; done'
```

## Reading the plan

- `actions` lists, in order, what the run would remove (libvirt pool, volume group, LUKS volume, array, partition, a whole drive with what it holds), resize and create.
- `notes` says what is held or opened: an array that is degraded, recovering or missing a member is left alone, and the rest of the plan goes ahead. A closed LUKS volume the run keeps shows as "would open".
- On a mirrored system, `notes` says "the system array <name> isn't whole" while a drive of it is gone, is blank (no partition table) while the root's array runs without it, or an array on its drives is degraded, recovering or missing a member. Nothing on those drives changes; the other drives, the boot wiring and the rest of the `host` play go ahead. See [A system on a mirror](#a-system-on-a-mirror).
- Partitions named after a volume group of the system array that aren't one mirror on every drive, such as one on one drive only, are deleted and made again only when nothing is on them. The note says so.
- A closed LUKS volume the run doesn't keep is erased without being opened. A volume from an earlier install shows this way.
- Everything the `storage` block doesn't declare is removed: a drive it doesn't use, and anything undeclared on a drive it uses.

## A refusal

The plan refuses before any change, and names the command and the device:

- **An `/etc/crypttab` line outside the role's block opens a LUKS volume the run would erase.** Something other than the role, an operator or an earlier install, unlocks that volume at boot. The refusal quotes the line and names the device. Check what the volume holds before letting it go:

  ```sh
  ssh root@<ip> 'cryptsetup luksDump <device> | head -20; lsblk <device>'
  ```

  If nothing needs it, delete the line with the command the refusal gives, which matches the line by its volume name, and run again. The next dry run lists the erase:

  ```sh
  ssh root@<ip> "sed -i '/^<name>[[:space:]]/d' /etc/crypttab"
  ```

- **A logical volume it would remove, re-create or shrink is open.** It names the VMs that use it. Remove a worker without data disks with OpenTofu first, which overwrites its disk. OpenTofu refuses to delete a data disk or a control plane's disk: shut that VM down.
  - **The run deletes what is left in the volume group without overwriting it,** so in an unencrypted one a later VM could read it. Before the run, with the VMs shut off, overwrite each volume left there, as root on the host. Each takes as long as writing the whole volume:

    ```sh
    virsh vol-list <group>
    virsh vol-wipe --pool <group> <volume>
    ```

- **The system drive isn't the install's GPT layout, or isn't the drive under `/`.** Changing it is a reinstall.
- **A root on md, and `storage.system.on` names a drive:** the host file must name the array. Or the reverse: `system.on` names an array, and the root isn't on one.
- **A mirrored root that isn't the install's:** the root's array isn't RAID1, has a member on a drive the array doesn't list, has no member on a listed drive and isn't degraded, or has no member on any listed drive (the running root isn't the system the host file describes). Or `/boot` isn't an array on the same drives, a drive's table isn't GPT, or `root_gib` or `boot_gib` isn't the partitions' size. Changing it is a reinstall.
- **A volume group on the system array would change size.** A mirror isn't resized in place: take the volume group out of the host file and run, then put it back with the new size and run again. Its volumes are lost, and the run refuses while a VM uses one. In an unencrypted volume group, first overwrite each volume left in it, with the VMs shut off and as root on the host: `virsh vol-wipe --pool <group> <volume>`.
- **A change on the system drives while the system array isn't whole:** a volume group added, removed, resized or encrypted differently, or a stray partition to delete. Make it whole first with [replace-a-mirrored-drive.md](../procedures/replace-a-mirrored-drive.md), then run again.
- **A volume group on a drive of the system array, rather than `on` the array.** Put it on the array.
- **Partitions named after a volume group of the system array that aren't one mirror, and hold something:** an md superblock, a LUKS header or a signature, on one drive only, for example, or an array of them that isn't running. It may be the only copy of that volume group's data, so it isn't deleted. The refusal names what each drive holds. Check them by hand (`mdadm --examine`, `cryptsetup luksDump`); to remove them, take the volume group out of the host file and run.
- **A volume group on the system array has the name of a declared array.** Its mirror would be `/dev/md/<name>` too. Rename one of them.
- **Something doesn't fit:** a drive is missing, the slices are larger than the drive, or an array carries no volume group.
- **What it reads doesn't add up:** a command failed or printed nothing, or two tools disagree about a device. Run the named command by hand. When udev was still probing, a second run is enough.

- **A keyfile isn't 64 bytes** (`/etc/luks/<volume group>.key holds <n> bytes, not the 64 random bytes this role writes`). An earlier run failed while it wrote the keyfile, on a full root for one, and left it short or empty. cryptsetup takes any file as a key: if a run before this refusal existed formatted the volume with that file, or added it as a key, the volume opens for anyone with a file of the same bytes. Give the volume a new keyfile, on the host:

  1. **Find the volume's device:** `mdadm --assemble --scan`, which assembles an array the volume may be on, then `blkid -L <volume group>`. If that prints nothing, no volume was formatted: delete the file and go to step 4.
  2. **Check that the host's passphrase opens the volume.** It is `luks_passphrase` in `ansible/inventory/host_vars/<host>.sops.yaml` ([describe-a-host.md](../procedures/describe-a-host.md#3-the-passphrase-person)). This prints it, from your project's root on your machine:

     ```sh
     sops decrypt --extract '["luks_passphrase"]' ansible/inventory/host_vars/<host>.sops.yaml
     ```

     Then, on the host, type it at this prompt:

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

  4. **From your project, run `autark8s-ansible host <host> --apply`:** it opens the volume with the passphrase, writes a new keyfile and adds it to the volume.

  **If a short keyfile was ever deleted or replaced by hand,** the volume may still have the empty key, although the file is 64 bytes now and nothing refuses it. Once the passphrase opens the volume (step 2), test it with an empty file, on the host:

  ```sh
  : > /root/empty.key
  cryptsetup open --test-passphrase --key-file /root/empty.key <device>
  ```

  `No key available with this passphrase` means the empty file is no key. No message means it is one: remove it with `cryptsetup luksRemoveKey <device> /root/empty.key`. Then delete `/root/empty.key`.

A real run checks each device again right before removing it: still the planned one, nothing mounted or open on it, and not the root's, `/boot` or the volume group `system`. A check that fails stops the run there.

## A system on a mirror

A host whose `storage.system.on` names an array has its system on a RAID1 mirror of that array's drives. The install makes its arrays over the same partition of every drive: on UEFI the EFI partition's (metadata 1.0, mounted at `/boot/efi`), then `/boot`'s, and the root's, which holds its LUKS volume and the volume group `system`. Their superblocks are named `<host>:esp`, `<host>:boot` and `<host>:root`. On BIOS each drive has a BIOS boot partition and no array for it. The storage role never changes them.

```
ssh root@<ip> 'cat /proc/mdstat; cat /etc/mdadm.conf; systemctl is-active mdmonitor; grep -o "rd.md.uuid=[^ ]*" /proc/cmdline; lsinitrd -m | grep -x mdraid; for d in /dev/disk/by-id/<drive>...; do sgdisk -p $d; done'
```

**Healthy:**

- Every array shows `[UU]`.
- Each drive has the same partitions, at the same numbers and sectors: 1 the EFI partition or, on BIOS, the BIOS boot partition, 2 `/boot`, 3 the root, then one per volume group on the array, named after it.
- `/etc/mdadm.conf` holds the install's `ARRAY` lines, one per array it made, and one per volume group's array between `# BEGIN storage role` and `# END storage role`. `mdmonitor` is `active`.
- The kernel command line has `rd.md.uuid=<the root's array>`, and the initramfs holds `mdraid`.
- `autark8s-ansible storage <host>` plans nothing.

**Degraded:** a drive failed, was removed from the arrays, isn't on the host any more, or is on it and blank, such as a new drive before the replacement procedure copies the partition table to it.

- The arrays show `[U_]` or `[_U]`, and the alert `ArrayDegraded` fires.
- The host keeps running from the other drive, and a reboot still reaches the unlock ([host-boot-and-unlock.md](host-boot-and-unlock.md)).
- The plan's note says "the system array <name> isn't whole", naming a blank drive, and each array and what it has left.
- `autark8s-ansible host <host> --apply` still runs through, unless the plan would change something on the system drives. That is a refusal that names each change and points at the procedure below, until the array is whole again. Such a change is:
  - a volume group on the system array added, removed, resized, or encrypted differently;
  - a stray partition on a system drive, which the plan would delete.
- **A failing drive that still answers but reads badly** refuses the whole plan instead of holding it, and the `host` play stops at the storage role. The refusals say two tools disagree about a device on that drive, such as "wipefs finds a partition table (…) on /dev/<drive>, and sfdisk reads none", or "mdadm --detail of /dev/<array> names …, and mdadm --examine --scan names …". The device they name is on the failing drive. Nothing is changed while the plan refuses. Take its members out of the arrays (step 2 of the procedure), and have it swapped or wipe it: once the drive is gone or blank, the plan holds with its note and the play runs.
- Replace the drive with [replace-a-mirrored-drive.md](../procedures/replace-a-mirrored-drive.md). Afterwards, on a BIOS host, `autark8s-prove-mirror <host>` prints `PASS` when every array, the boot loader and `mdadm.conf` are as they should be; `autark8s-prove-mirror <host> --degraded <drive id>` proves a host that is meant to be missing that drive.

**Rebuilding:** a member was added back, and the array copies to it.

- `/proc/mdstat` shows `recovery = <n>%` and a finish time. A rebuild takes as long as the array is big: minutes for `/boot` and the root, 9 to 14 hours for a volume group that takes the rest of a 6 TB HDD.
- The plan holds the system drives with the same note until every array is `[UU]` again.
- **A storage or `host` run is slow, not hung,** while a big array rebuilds or syncs: the storage dry run takes several minutes where it takes 37 seconds otherwise, because `mdadm --examine` of each whole drive waits on the HDDs' heads. Let it run.

## Causes seen

- **`degraded` after a reboot, with a volume group missing:** its LUKS volume didn't open. `journalctl -b -u "systemd-cryptsetup@*"` says why; the keyfile or its `crypttab` line is missing. `autark8s-ansible host <host> --apply` writes both again.
- **A host installed over an older install asks for the old volume's passphrase at boot:** see [host-boot-and-unlock.md](host-boot-and-unlock.md).

## Checking the passphrase stays off the host's disk

A storage run sends the passphrase over SSH's input, never as a file. To see it on a run that formats a LUKS volume:

```
autark8s-ansible storage <host> --apply -- -vvv > /tmp/storage-run.log 2>&1
grep -c 'AnsiballZ_' /tmp/storage-run.log
rm /tmp/storage-run.log
```

The count is `0`. A `PUT … AnsiballZ_` line means a module went to the host as a file, with its arguments: tell an admin. The log itself holds no secret.
