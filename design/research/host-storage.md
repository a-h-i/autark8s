# Host storage: mdadm, LUKS and dracut on AlmaLinux 10

What mdadm, cryptsetup, dracut and systemd do on a host's drives and boot, for the `storage` role. Checked 2026-11-17 on a host (AlmaLinux 10.2: mdadm 4.4, cryptsetup 2.8.1, dracut 107, systemd 257).

## mdadm

- **mdadm 4.4 asks whether to add a write-intent bitmap** when it creates an array, and adds none if the answer is anything but `y`. Run without a terminal, it adds none. Pass `--bitmap=internal` to skip the question. V (as built).
- **A bitmap can't be added while the array syncs:** `mdadm --grow --bitmap=internal` fails with "Cannot add bitmap while array is resyncing or reshaping etc." V (as built).
- **Without a bitmap,** an unclean shutdown makes the whole array sync again. With one, only the regions written since the last clean point. V: https://man7.org/linux/man-pages/man8/mdadm.8.html (`--bitmap`)
- **`mdadm --detail --brief /dev/md/<name>`** prints the array's `ARRAY` line for `/etc/mdadm.conf`, such as `ARRAY /dev/md/hdd metadata=1.2 UUID=...`. With it there, the array assembles as `/dev/md/<name>` at boot. V (as built).
- **`mdmonitor.service`** runs only when `/etc/mdadm.conf` exists (`ConditionPathExists`), and reports to syslog (`--syslog`). V (as built: `systemctl cat mdmonitor`).

## LUKS

- **cryptsetup reads a key from stdin when the key file is `-`,** for the existing key (`--key-file`) and for a new one (`--new-keyfile`), without stopping at a newline. V: https://man7.org/linux/man-pages/man8/cryptsetup-luksAddKey.8.html
- **community.crypto's `luks_device` tests the new key before adding it,** and adds it only when it's missing. So the existing key is needed only when the new one is absent. Idempotent since community.crypto 1.4.0. V (code): https://github.com/ansible-collections/community.crypto/blob/3.5.1/plugins/modules/luks_device.py (`luks_add_key`)
- **`luks_device` with `state: present` formats a device that isn't LUKS.** It doesn't check what else the device holds. V: same page.

## What a device holds: udev's database and the disk

Checked 2026-12-05 on a workstation (util-linux 2.42.4, systemd 262) and in a VM (AlmaLinux 10.3: systemd 257, mdadm 4.4).

- **`lsblk` answers from two places:** the kernel through sysfs, and udev's database. It reads labels, UUIDs and file-system types from the device itself only when the database is unavailable. V: https://man7.org/linux/man-pages/man8/lsblk.8.html
  - **From udev's database:** `FSTYPE`, `UUID`, `PARTUUID`, `PARTLABEL` and `PARTN`. L: `strings` on `lsblk` names the properties `ID_FS_TYPE`, `ID_PART_ENTRY_UUID`, `ID_PART_ENTRY_NAME` and `PARTN`.
  - **From the kernel:** a device's name, type, size, parent and mounts, and `START`, a partition's first sector in 512-byte sectors whatever the drive's sector size. L: `lsblk --json --bytes -o NAME,START` against `/sys/class/block/<partition>/start`.
- **udev's database is what udev read the last time it probed the device.** udev watches a device node, and probes again when the node is closed after being opened for writing. V: https://www.freedesktop.org/software/systemd/man/latest/udev.html (`OPTIONS`, `watch`)
- **`udevadm settle` waits for udev's event queue to empty.** It doesn't make udev probe anything. `udevadm trigger --settle <device>` asks for a change event on the device and waits until udev has handled it. V: https://www.freedesktop.org/software/systemd/man/latest/udevadm.html
- **`wipefs` without `--all` reads the device and lists every signature on it.** With `--json --output TYPE,UUID`:
  - a blank device prints an empty `signatures` list and exits 0, and a GPT drive prints `gpt` twice and `PMBR`, each with a null UUID. L: on image files, with util-linux 2.42.4 and with AlmaLinux 10.3's 2.40.2 for the blank one.
  - a LUKS2 volume prints `crypto_LUKS` twice, and a member of a metadata-1.0 array that holds a FAT filesystem prints `linux_raid_member` once and `vfat` three times, with the filesystem's UUID. V: observed on a host, 2026-11-17 (`tests/scripts/fixtures/storage-plan/host-c-installed.capture.json`).
- **The database was once seen behind the disk after `udevadm settle` had returned.** The storage role had made a partition on each drive of a mirrored BIOS host and an array over the two. `wipefs` read `linux_raid_member` on one new member, and `lsblk` showed no file-system type on it. V: observed on a workstation, 2026-12-05, in a VM under QEMU 10.2.1 in an Ubuntu 26.04 container.
  - **It was not seen again, and its cause is not established.** The same playbook ran 18 more times on a freshly installed host of that kind, 8 under Fedora's QEMU and 10 under Ubuntu 26.04's, and a loop made 120 array members on idle drives: the database was right every time. L.
  - **A likely cause:** udev stops watching a device node while it handles an event for that node. Making a partition ends with two writes to it, a wipe and a scrub. A write by `mdadm --create` that closes while udev still handles one of those raises no event, the queue empties, and the database keeps the earlier, blank reading. I, from how udev's watch is said to work; not verified in its source.
- **The storage role doesn't decide from udev's database.** Its planner takes what a device holds and its UUID from `wipefs`, a partition's UUID from `sfdisk --json`, and asks `lsblk` for the kernel's columns only. Once a run has applied all its changes, the role has udev probe again every drive, partition, array and LUKS mapping on the host file's drives, and no logical volume, so the database matches the disks for whoever reads it next. V (code): `ansible/roles/storage/filter_plugins/storage_plan.py` (`_contents`, `storage_reprobe`), `ansible/roles/storage/tasks/main.yml`.

## Boot

- **Hetzner's installimage builds a generic initramfs:** its `/etc/dracut.conf.d/99-hetzner.conf` sets `hostonly="no"`, so every dracut module goes in, `mdraid` included. dracut's default is host-only, which installs only what this host needs to boot. V (as built); https://man7.org/linux/man-pages/man5/dracut.conf.5.html (`hostonly`)
- **installimage also sets `rd.auto=1`,** which makes the initramfs assemble every md array and open every LUKS volume it finds. So it assembled the HDD mirror, before the hostname was set and without `/etc/mdadm.conf`, as `/dev/md/<host>:hdd` rather than `/dev/md/hdd`. It then asked for the mirror's passphrase before root's, and the keyfile in `crypttab` went unused. V (as built: the boot journal); https://man7.org/linux/man-pages/man7/dracut.cmdline.7.html (`rd.auto`)
- **`omit_dracutmodules+=" mdraid "` keeps md out of the initramfs.** The arrays then assemble after root, under their names in `/etc/mdadm.conf`, and their volumes open by keyfile. It works only while root isn't on md. `dracut --force --regenerate-all` rebuilds every kernel's initramfs; the rescue image keeps its modules. V (as built); https://man7.org/linux/man-pages/man5/dracut.conf.5.html (`omit_dracutmodules`)
- **One typed passphrase opens every volume that shares it:** systemd-cryptsetup caches it in the kernel keyring for 2.5 minutes (`password-cache=`, default `yes`), and the next volume opened with it without asking. V: https://www.freedesktop.org/software/systemd/man/257/crypttab.html (`password-cache=`); the reuse across volumes as built (the boot journal).
- **systemd names each `crypttab` volume's unit `systemd-cryptsetup@<name>.service`, with each `-` of the name escaped as `\x2d`:** `luks-324736c9-…` becomes `systemd-cryptsetup@luks\x2d324736c9\x2d….service`. An `After=` must use the escaped form, with one backslash: `systemd-escape --template=systemd-cryptsetup@.service <name>` prints it. A name with two backslashes is a unit systemd reports as `not-found`, and the ordering silently does nothing. V (as built: `systemctl list-units --all 'systemd-cryptsetup@*'`).
- **`nofail` in `crypttab` drops the volume's ordering before `cryptsetup.target`,** so services that need it order themselves after its unit. V: https://www.freedesktop.org/software/systemd/man/257/crypttab.html (`nofail`)
- **`grubby --update-kernel=ALL --args=…` writes four places:** each boot entry, `/etc/default/grub` and `/etc/kernel/cmdline`, and an argument that is there is replaced, every time it occurs. `kernel-install add` takes a new kernel's line from `/etc/kernel/cmdline`. V (as built: grubby 8.40).
  - **Each boot entry is replaced as a whole** (`sed -i`), and `/etc/kernel/cmdline` is written in place (`echo … >`). A file of that name that is missing is written from a boot entry; an empty one gets the new arguments only. V: `grubby-bls`, 8.40.
  - **Killed after 10 to 99 ms, 60 times,** every file held the whole old line or the whole new one. In 7 of them only `/etc/kernel/cmdline` was still old. V (as built). A power loss was not tried.
- **The rescue boot entry has no SSH server:** its initramfs is made before `dracut-sshd` is installed, and `dracut --regenerate-all` doesn't rebuild it. V (as built).
- **GRUB's one-time boot (`grub2-reboot`) keeps its state in `/boot/grub2/grubenv`,** which is "only available when installed on a plain disk (no LVM or RAID)". V: GRUB's manual, "The GRUB environment block".

## Partition tables, clones and LVM

Checked 2026-12-02 on a host (AlmaLinux 10.2: util-linux 2.40.2, gdisk 1.0.10), unless a fact says otherwise. What a mirror does with them is in [mirrored-drives](../mirrored-drives/md-and-the-boot.md).

- **`sgdisk --replicate` copies the protective MBR's boot code with the partition table.** So the first 440 bytes of a drive made that way carry GRUB's marker although `grub2-install` never ran on it, and a marker alone doesn't show a core image in its BIOS boot partition. V (as built).
- **`sgdisk --load-backup=<file> --randomize-guids <drive>` writes the table once, with the new GUIDs already in it.** It opened the target for writing once and wrote five blocks: the two tables, their headers and the protective MBR. The boot code came with it, as with `--replicate`. V: `strace` of gdisk 1.0.10 on image files, in a VM.
- **With a cloned drive attached, udev pointed every `/dev/disk/by-partuuid` link of the drive at the clone,** as the device it had probed last, and nothing warned. V: `dd` of an NVMe drive onto another in a VM, AlmaLinux 10.
  - **A link goes back to the original once something writes to that partition,** as `vgremove` does to a physical volume, since udev then probes it again. Stopping an array left its member's link on the clone, and `mdadm --zero-superblock` through the link erased the clone's superblock. V: the same VM.
  - **LVM kept to the original,** by its devices file, and with that file left out (`--devicesfile ""`) too: `Not using device <clone's> for PV <uuid>`, then `prefers device <original's> because device id`. V: the same VM.
- **`pvs <device>` fails for a device that is no physical volume:** exit 5 and nothing on stdout, with `device is not in devices file`, or `Failed to find physical volume` when the devices file lists it. `pvs --select pv_uuid=<none>` prints nothing and exits 0. V: the same VM, LVM 2.03.
- **`wipefs -a` without `--force` opens the device exclusively:** on a mounted partition, a member of a running array, a physical volume with an active volume, and the whole drive below them, it said `probing initialization failed: Device or resource busy`, exited 1 and erased nothing. With `--force` it erased the signature of the mounted file system. V: a VM, AlmaLinux 10.3, util-linux 2.40.2, 2026-12-29.
  - **On a partition with a partition table of its own inside it erases nothing and exits 0:** `ignoring nested "gpt" partition table on non-whole disk device`, `Use the --force option to force erase.` With `--force` it erased it. V: the same VM.
- **`pvmove` without a device goes on with every volume group's interrupted moves; `pvmove <pv>` with that one's only:** `Detected pvmove in progress for <pv>`. V: the same VM.
- **`partx --update` doesn't remove a partition the table no longer has.** For each number up to the larger of the kernel's and the table's count, it skips one that isn't in the table. After `sgdisk --delete=5`, the kernel kept `sda5` and `sdb5`. V (as built); V (code): https://github.com/util-linux/util-linux/blob/v2.40.2/disk-utils/partx.c#L491-L497 (`upd_parts`)
- **`partx --delete --nr <n> <drive>` removes it, and exits 0 when the kernel doesn't have it:** "It is not error to remove non-existing partitions". Any other error, such as a busy partition, prints "<disk>: error deleting partition <n>" and exits 1. V: https://man7.org/linux/man-pages/man8/partx.8.html (`--delete`); V (code): https://github.com/util-linux/util-linux/blob/v2.40.2/disk-utils/partx.c#L337-L364 (`del_parts`); the removal as built.

## Sharing a host's drives between VMs

Measured on 2026-12-18 in an AlmaLinux 10.3 VM (kernel 6.12) that played the host, with two guests. The drives were `null_blk` devices with 5 ms per request at depth 1, not HDDs, so the numbers show the mechanism, not an adopter's latencies. The victim wrote small blocks with an fsync each, like etcd; the noisy guest wrote flat out.

### IO weights

- **Weights do not hold on LUKS over an mdadm mirror with a write-intent bitmap.** The victim's median fsync was 236 to 257 ms with BFQ and a 10:1 weight, the same as with no weights, against 12.5 ms alone. `io.cost` with `io.weight` failed too.
- **The VM that wrote is charged correctly at the drives** (`io.stat`). The weight is lost where two layers submit every VM's writes from one kernel thread: dm-crypt's write workqueue, on by default (`drivers/md/dm-crypt.c:1972-2050`, v6.12), and md raid1 with a bitmap, which hands writes to `raid1d` (`drivers/md/raid1-10.c:133-146`, v6.12). That this explains the two-mode results below is a reading, not proven.
- **Weights hold with no bitmap and with dm-crypt's `no_read_workqueue` and `no_write_workqueue`:** `io.cost` kept the victim's median at 12 to 16 ms (p99 near 325 ms); BFQ gave 61 to 68 ms, against 81 ms without weights and 287 ms with `mq-deadline`. With only one of the two changed they do not: no bitmap with LUKS defaults gave 196 to 215 ms, and the bitmap with the dm-crypt flags fell into two modes, about 20 ms or about 190 ms, with or without weights.
- **A weight costs nothing when the neighbour is idle:** the noisy guest got the drives' full throughput.
- **libvirt's `blkiotune` weight goes through systemd's `IOWeight`:** 1000 reaches BFQ as 181, and 10000 as 1000.
- **Not tried:** real HDDs, a larger bitmap chunk or a longer bitmap delay, newer kernels.

### Scratch disks

- **`cache=unsafe` stops the flushes at the drives** (26.7 to 0.3 per second) and lets the guest write at memory speed into the host's page cache.
- **It starves the neighbours more:** the victim's fsync, on a disk left at `cache=none`, took over 17 seconds, up to 97, because the page cache writes back in small writes and the drives carried fewer MB/s (3.5 to 4.2 against 9.0). Stopping the VM took about two minutes.
- **`cache=writeback` passes flushes on:** a guest flush becomes an `fdatasync` of the whole volume, and the neighbour starved the same way.

### The libvirt provider

Provider `dmacvicar/libvirt` 0.9.9, as `tofu/modules/talos-vm/versions.tf` pins it.

- **A disk's cache and IO mode are settable** (`devices.disks[].driver.cache` and `.io`), and a VM has an IO weight (`block_io_tune.weight`, and one per host device in `block_io_tune.device[]`). A disk's `io_tune` has caps only. Read in `tofu providers schema -json` and https://libvirt.org/formatdomain.html.
- **A changed `driver.cache` updates the VM in place and restarts it** (about 20 s).
- **`terraform_data` with `replace_triggered_by` replaces only the volume.** On an LVM pool the apply then fails while the VM runs, because the volume is in use; with the VM stopped, one apply replaces the volume and starts the VM. On a `dir` pool the apply succeeds and the running VM keeps writing to the deleted file.
- **`io=native` is valid only with a cache mode that bypasses the page cache,** so a scratch disk needs `io=threads`. From memory, not checked.

### The metrics of a host

- **The libvirt exporter gives, per VM disk** (labels `domain`, `vm`, `target_device`): read and write bytes, requests and times, `flush_requests_total`, `flush_time_seconds_total`, and `block_stats_info` with `driver_cache` and `source_dev=/dev/<vg>/<lv>`. Seen again on a dev platform host on 2026-12-19, with the labels Alloy leaves them.
- **`node_disk_*` covers the drives, the md array and every `dm-N`,** without partitions. `node_disk_device_mapper_info` maps a `dm-N` to its volume group and volume.
- **md and dm devices report no flushes:** flush counts are true only at the drives.
- **The node exporter reports an array's state as `node_md_state{state=…}`** with `active`, `inactive`, `recovering`, `resync` and `check`, each 0 or 1. During `sync_action=check`, `check` is 1 and `active` is 0 (seen 2026-12-19).
