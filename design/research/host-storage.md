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

## A root on md

Checked 2026-12-02, on a BIOS host with two HDDs (AlmaLinux 10.2: mdadm 4.4, cryptsetup 2.8.1, dracut 107, systemd 257, grub2-pc 2.12), right after `ansible/playbooks/install.yml` (now `ansible/ansible_collections/autark8s/host/playbooks/install.yml`) installed it with `SWRAID 1` and `SWRAIDLEVEL 1`. "As built" means read on that host.

### What installimage makes

- **One array per `PART` line, three in all, on a BIOS host too:** `md0` for `/boot/efi` (vfat), `md1` for `/boot` (ext4) and `md2` for the root's LUKS volume, each a RAID1 of the same partition on both drives. V (as built: `lsblk`, `/proc/mdstat`).
- **The EFI partition's array has metadata 1.0, the others 1.2.** Metadata 1.0 puts the superblock at the end, so each member also reads as a plain vfat file system from its start. V (as built: `mdadm --detail --scan`); V (code): the rescue system's `/root/.oldroot/nfs/install/functions.sh`, "make ESP always RAID1 and use metadata 1.0 (end of partition)".
  - **So `wipefs` finds two signatures on each member of `md0`,** `linux_raid_member` and `vfat`, where `lsblk` shows one. The storage planner accepts exactly that pair on a member of the `/boot/efi` array, and refuses any other disagreement between the two tools. V (as built: `wipefs` and `lsblk` on the members).
- **Each drive has four partitions:** 1 the EFI partition (256 MiB), 2 `/boot` (1 GiB), 3 the root (40 GiB), 4 a BIOS boot partition (1 MiB). The rest of each drive is free. V (as built).
- **The arrays are named after the rescue system:** `rescue:0`, `rescue:1`, `rescue:2` in their superblocks, since they were made while the hostname was `rescue`. V (as built: `mdadm --examine`).
- **`/etc/mdadm.conf` exists after the install** and names the three arrays by UUID, as `/dev/md/0` to `/dev/md/2`. So `mdmonitor` is enabled and running from the first boot. V (as built).
- **Every array has an internal write-intent bitmap,** and the first boot runs a check of each in turn. V (as built: `/proc/mdstat`).
- **The root is one LUKS volume, on `md2`,** and `/etc/crypttab` has one line. `post-install.sh`'s rule of exactly one LUKS volume holds. V (as built).
- **`/etc/fstab` mounts `/boot` and `/boot/efi` by file system UUID,** and the root as `/dev/system/root`. V (as built).

### The boot

- **installimage's `99-hetzner.conf` adds `mdraid` and sets `mdadmconf="yes"`,** so the initramfs holds a copy of `/etc/mdadm.conf` as it was when the initramfs was built. V (as built: `/etc/dracut.conf.d/99-hetzner.conf`, `lsinitrd --mod`); https://man7.org/linux/man-pages/man5/dracut.conf.5.html (`mdadmconf`)
- **The kernel command line still has `rd.auto=1`,** and `rd.luks.uuid=` of the root's LUKS volume from `post-install.sh`. It names no array. V (as built: `/proc/cmdline`).
- **`rd.md.uuid=<uuid>` limits what the initramfs assembles:** "only activate the raid sets with the given UUID. This parameter can be specified multiple times." V: https://man7.org/linux/man-pages/man7/dracut.cmdline.7.html (`rd.md.uuid`)
  - **It takes mdadm's colon form,** `rd.md.uuid=00000000:00000000:00000000:00000000`, and with it only the root's array assembles in the initramfs, and the other arrays after the root is mounted. V (as built: the kernel log).
- **A degraded array is started after two thirds of `rd.retry`,** which is 180 seconds by default: "After 2/3 of the time, degraded raids are force started." V: https://man7.org/linux/man-pages/man7/dracut.cmdline.7.html (`rd.retry`)
  - **The wait is for a member the array expects and that is absent,** such as a drive that died between a shutdown and the boot. V (as built: in a VM started with one of its two system drives gone, the root's array started 130.6 s into the boot).
  - **A member removed first (`mdadm --fail --remove`) is not waited for:** with one drive's members removed and that drive wiped, the root's array started 4.5 s into the boot, and the whole boot took 27 s. V (as built: the boot journal).
- **GRUB finds `/boot` by the array's UUID:** `BOOT_IMAGE=(mduuid/<md1's UUID>)/vmlinuz-…`. V (as built: `/proc/cmdline`).
- **The boot loader is on both drives.** The first 440 bytes of each drive are the same, and so is the first MiB of each BIOS boot partition, where GRUB's core image sits. V (as built: `dd` of each, compared by checksum).
- **The installed system has no `sgdisk` and no `strings`** until the storage role installs `gdisk`. V (as built).

### Removing and replacing a drive

Checked 2026-12-02, on the same host, while each drive was failed, wiped and rebuilt in turn, and a volume group on the mirror was grown to the rest of the drives (util-linux 2.40.2, grub2-pc 2.12).

- **`mdadm /dev/<array> --fail <part> --remove <part>` printed only `mdadm: hot removed <part> from <array>`,** with no `set <part> faulty` line. V (as built).
- **After `--fail --remove`, `mdadm --examine --scan` still lists the removed member, and `mdadm --detail` doesn't.** `--examine` reads the superblocks on the devices, and the removed member's is left as it was; `--detail` asks the running array. V (as built); https://man7.org/linux/man-pages/man8/mdadm.8.html (`--examine`, `--detail`)
- **The alert `ArrayDegraded` followed the drive:** after `--fail --remove` it went pending, then firing, for all four arrays, and it resolved once they were rebuilt. It stayed quiet during an array's first sync. V (as built: the alert's state in Grafana).
- **The kernel's names of the two drives swapped between two boots:** `sda` became `sdb`. The ids under `/dev/disk/by-id/` stayed. V (as built).
- **`sgdisk --replicate` copies the protective MBR's boot code with the partition table.** So the first 440 bytes of a drive made that way carry GRUB's marker although `grub2-install` never ran on it, and a marker alone doesn't show a core image in its BIOS boot partition. V (as built).
- **`sgdisk --load-backup=<file> --randomize-guids <drive>` writes the table once, with the new GUIDs already in it.** It opened the target for writing once and wrote five blocks: the two tables, their headers and the protective MBR. The boot code came with it, as with `--replicate`. V: `strace` of gdisk 1.0.10 on image files, in a VM.
- **With a cloned drive attached, udev pointed every `/dev/disk/by-partuuid` link of the drive at the clone,** as the device it had probed last, and nothing warned. V: `dd` of an NVMe drive onto another in a VM, AlmaLinux 10.
  - **A link goes back to the original once something writes to that partition,** as `vgremove` does to a physical volume, since udev then probes it again. Stopping an array left its member's link on the clone, and `mdadm --zero-superblock` through the link erased the clone's superblock. V: the same VM.
  - **LVM kept to the original,** by its devices file, and with that file left out (`--devicesfile ""`) too: `Not using device <clone's> for PV <uuid>`, then `prefers device <original's> because device id`. V: the same VM.
- **`pvs <device>` fails for a device that is no physical volume:** exit 5 and nothing on stdout, with `device is not in devices file`, or `Failed to find physical volume` when the devices file lists it. `pvs --select pv_uuid=<none>` prints nothing and exits 0. V: the same VM, LVM 2.03.
- **`pvmove` without a device goes on with every volume group's interrupted moves; `pvmove <pv>` with that one's only:** `Detected pvmove in progress for <pv>`. V: the same VM.
- **`grub2-install --target=i386-pc` run while the arrays rebuilt printed, twice, ``grub2-install: warning: Couldn't find physical volume `(null)'. Some modules may be missing from core image..``,** then `Installation finished. No error reported.` The core image it wrote was byte for byte the one on the other drive. Run after every array was `[UU]`, it printed no warning. V (as built).
- **A core image's first sector names the rest of it:** its bytes 500 to 507 hold the sector the rest starts at on that drive, and bytes 508 and 509 the number of sectors that follow. Embedded in a BIOS boot partition it is twice the size of `core.img`, the second half being error-correction codes, and the partition is zero after it. With the partition at sector 2048 and at sector 4096, the first sectors differ and every sector after them is the same. V (as built: `grub2-bios-setup` of grub2 2.12 into image files on a workstation, read with `od` and `sha256sum`; and on mirrored hosts with grub2-pc 2.12-56.el10: the partition at sector 2048, the rest named at 2049, 157 sectors, the same on the two drives of a host); V (code): https://cgit.git.savannah.gnu.org/cgit/grub.git/plain/grub-core/boot/i386/pc/diskboot.S?h=grub-2.12 (`blocklist_default_start`, `blocklist_default_len`), https://raw.githubusercontent.com/rhboot/grub2/grub-2.12/util/setup.c (`save_blocklists`, `maxsec`, `grub_reed_solomon_add_redundancy`)
- **A partition table copied onto a used drive brings back what its old partitions held.** `wipefs -a` on the whole drive erases the table's signatures only. With the table copied back to the same offsets, each partition read its old signature again, and udev assembled the old md members, of metadata 1.2 and 1.0, into arrays of their own (`md127`, `md126`, auto-read-only). `mdadm <array> --add` of such a partition failed with `mdadm: Cannot open <part>: Device or resource busy`. V: observed on loop devices on Fedora 45, 2026-12-18 (mdadm 4.6, util-linux 2.42.4, systemd 262.2), with `sfdisk -d | sfdisk` for the copy.
  - **A removed member of the same array was not assembled, and `--add` took it:** `mdadm: added <part>`, then a rebuild. The same without a bitmap and with an internal one. V: the same run, once each.
  - **`--add` to an array of metadata 1.2 replaces an old md superblock, and leaves a file system's signature.** An old 1.2 superblock sits where the new one is written, and an old 1.0 one, at the partition's end, was gone after the rebuild. An ext4 signature at offset 0x438 stayed, so `wipefs` listed `linux_raid_member` and `ext4` on the member; the storage planner refuses that as several signatures. V: the same run; V (code): `ansible/ansible_collections/autark8s/host/plugins/filter/storage_plan.py` (`_signatures`).
  - **`wipefs -a` on each partition, with the old arrays stopped, left one signature on each member after `--add`.** V: the same run.
- **The same on an installed host in a VM,** with `sgdisk --replicate` for the copy: a mirrored BIOS host on AlmaLinux 10.3 (kernel 6.12.0-264, mdadm 4.4, util-linux 2.40.2, gdisk 1.0.10, systemd 257), one drive's members removed and its partitions given old arrays of metadata 1.2 and 1.0 and a file system. The old arrays came up after the copy; with them stopped and each partition wiped, every `--add` worked, each member read one signature after the rebuild, `autark8s-prove-mirror` printed `PASS` and the storage plan refused nothing. V: observed 2026-12-18, in a VM of `tests/host-vm/install`, variant `bios-mirror`.
  - **`sgdisk --replicate` and `--randomize-guids` each printed `Warning: The kernel is still using the old partition table.`** on the drive just wiped, in four runs of four, before `The operation has completed successfully.` After `udevadm settle` the kernel had the new partitions. The cause was not looked for. V: the same VM.
  - **udev started an old volume group again once the copied table brought its partition back.** `wipefs -a` of that partition then failed with `probing initialization failed: Device or resource busy`, and `mdadm --stop` of an old array under an active volume group with `Cannot get exclusive access`. After `vgchange -an`, both worked. V: the same VM.
- **`partx --update` doesn't remove a partition the table no longer has.** For each number up to the larger of the kernel's and the table's count, it skips one that isn't in the table. After `sgdisk --delete=5`, the kernel kept `sda5` and `sdb5`. V (as built); V (code): https://github.com/util-linux/util-linux/blob/v2.40.2/disk-utils/partx.c#L491-L497 (`upd_parts`)
- **`partx --delete --nr <n> <drive>` removes it, and exits 0 when the kernel doesn't have it:** "It is not error to remove non-existing partitions". Any other error, such as a busy partition, prints "<disk>: error deleting partition <n>" and exits 1. V: https://man7.org/linux/man-pages/man8/partx.8.html (`--delete`); V (code): https://github.com/util-linux/util-linux/blob/v2.40.2/disk-utils/partx.c#L337-L364 (`del_parts`); the removal as built.
- **A rebuild or a first sync runs at the HDDs' speed:** the four arrays with a 20 GiB volume group, 61 GiB in all, rebuilt in a few minutes; a 5.42 TiB array synced at 112 MB/s at its start and 175 MB/s at 28%, about 9 to 14 hours in all. V (as built: `/proc/mdstat`).
- **Reading the drives is slow meanwhile:** the storage role's dry run took several minutes where it takes 37 seconds, since `mdadm --examine` of a whole drive waits on the heads. V (as built).

### On NVMe

Checked 2026-12-03, on a BIOS host with two 894 GiB NVMe drives (the same AlmaLinux 10.2 image), installed and set up the same way. No drive was failed on it.

- **The install took six minutes, and the setup matched the HDD host's:** the first `autark8s-ansible host --apply` ended with the same `changed=` count, and the second with `changed=0`. V (as built: the plays' recaps).
- **installimage makes the same shape on NVMe drives:** three arrays (`/boot/efi` with metadata 1.0, `/boot`, the root's LUKS volume), named `rescue:0` to `rescue:2`, a BIOS boot partition as partition 4 of each drive, and GRUB on both, each boot code pointing at sector 2048. The partitions are `nvme<n>n1p<n>`. V (as built: `lsblk`, `/proc/mdstat`, `mdadm --examine`).
- **The kernel numbered the drives against the host file's order here too:** the first drive of the array was `nvme1n1`. V (as built).
- **The first sync of an 853 GiB array ran at 200 to 250 MB/s.** A reboot five minutes in did not stop it ("not clean -- starting background reconstruction"), and it ended 1 hour 8 minutes after that ("resync done"). `autark8s-prove-mirror` then printed `PASS`, and the storage role planned nothing. V (as built: `/proc/mdstat`, the kernel log).
- **The boot took 32 seconds,** with the root's array up 3.5 seconds in and the other three after the switch to the root. V (as built: the boot journal).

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
