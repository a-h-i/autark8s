# What md and the boot do on a mirror

What mdadm, dracut, GRUB and the firmware were found to do on a host whose system is on a mirror. Each fact has its source, as in [design/research](../research/README.md#conventions). What a tool does to any drive is in [host-storage.md](../research/host-storage.md).

**Where the facts come from,** where one doesn't say otherwise:

- **"HDD host":** a BIOS host with two HDDs, 2026-12-02 (AlmaLinux 10.2: mdadm 4.4, cryptsetup 2.8.1, dracut 107, systemd 257, grub2-pc 2.12, util-linux 2.40.2). Its drives were failed, wiped and rebuilt in turn.
- **"NVMe host":** a BIOS host with two 894 GiB NVMe drives, 2026-12-03, the same versions. No drive was failed on it.
- **"VM":** hosts that `host install` and `host configure` made in a VM, BIOS and UEFI, 2026-12-29 (AlmaLinux 10.3: kernel 6.12.0-264, mdadm 4.4, dracut 107, systemd 257, grub2 2.12).

The HDD host and the NVMe host were installed with Hetzner's `installimage`, before autark8s had an install of its own. Such hosts still run, and their layout is not the one our install makes.

## What our own install leaves

- **Each drive has both boot loaders,** and a host starts from either drive in either mode, whichever it was installed in. V (VM, 2026-12-31: `tests/host-vm/install bios-mirror` and `tests/host-vm/wipe`).
- **A host installed with BIOS gets a boot entry at its first start with UEFI.** The firmware starts `EFI/BOOT/BOOTX64.EFI`, and an `AlmaLinux` entry for that drive's EFI partition is there afterwards. V (VM with one drive, 2026-12-31: `efibootmgr`). Shim's fallback loader writes it. I
- **The root's array and a volume group's have a write-intent bitmap; `/boot` and the EFI partition have none.** An unclean shutdown can make those two sync again in full: `system.boot_gib` for `/boot`, and 256 MiB for `esp` on UEFI. A root that our own install made up to 2026-12-29 has none either, and it isn't added there ([why](replace-drive.md#with-a-bitmap-and-without)). V (VM: `/proc/mdstat`); V (code): `kickstart-pre.sh`, `tasks/ops/create_array.yml`, `host.schema.json`.
- **An EFI partition's member reads as two things:** `wipefs` finds `linux_raid_member` and `vfat` on it, where `lsblk` shows one. The storage planner accepts exactly that pair on a member of the `/boot/efi` array, and refuses any other disagreement between the two tools. V (HDD host and VM).
- **`/etc/mdadm.conf` holds two kinds of `ARRAY` line:** Anaconda's for the arrays the install made, by UUID, and the storage role's for the volume groups' between its markers. The initramfs holds a copy. V (VM: `lsinitrd -f etc/mdadm.conf`).
- **The kernel's command line names two arrays,** the root's and `/boot`'s, each with an `rd.md.uuid=` that Anaconda wrote. So both assemble in the initramfs, on UEFI too, and the EFI partition's and the volume groups' after the root is mounted. V (VM: `/proc/cmdline`, the kernel log).
- **`systemctl is-enabled mdmonitor` prints `disabled` while the service runs.** V (VM). `is-active` is the question to ask.

## What a host that installimage installed has

What a host installed before our own installer has, on BIOS. UEFI was not looked at.

- **One array per `PART` line, three in all, on a BIOS host too:** `md0` for `/boot/efi` (vfat), `md1` for `/boot` (ext4) and `md2` for the root's LUKS volume, each a RAID1 of the same partition on both drives. V (HDD host: `lsblk`, `/proc/mdstat`).
- **The EFI partition's array has metadata 1.0, the others 1.2.** Metadata 1.0 puts the superblock at the end, so each member also reads as a plain vfat file system from its start. V (HDD host: `mdadm --detail --scan`); V (code): the rescue system's `/root/.oldroot/nfs/install/functions.sh`, "make ESP always RAID1 and use metadata 1.0 (end of partition)".
- **Each drive has four partitions:** 1 the EFI partition (256 MiB), 2 `/boot` (1 GiB), 3 the root (40 GiB), 4 a BIOS boot partition (1 MiB). The rest of each drive is free. V (HDD host).
- **The arrays are named after the rescue system:** `rescue:0`, `rescue:1`, `rescue:2` in their superblocks, since they were made while the hostname was `rescue`. V (HDD host: `mdadm --examine`).
- **`/etc/mdadm.conf` exists after the install** and names the three arrays by UUID, as `/dev/md/0` to `/dev/md/2`. So `mdmonitor` is enabled and running from the first boot. V (HDD host).
- **Every array has an internal write-intent bitmap,** and the first boot runs a check of each in turn. V (HDD host: `/proc/mdstat`).
- **The root is one LUKS volume, on `md2`,** and `/etc/crypttab` has one line. `post-install.sh`'s rule of exactly one LUKS volume holds. V (HDD host).
- **`/etc/fstab` mounts `/boot` and `/boot/efi` by file system UUID,** and the root as `/dev/system/root`. V (HDD host).
- **installimage's `99-hetzner.conf` adds `mdraid` and sets `mdadmconf="yes"`,** so the initramfs holds a copy of `/etc/mdadm.conf` as it was when the initramfs was built. V (HDD host: `/etc/dracut.conf.d/99-hetzner.conf`, `lsinitrd --mod`); https://man7.org/linux/man-pages/man5/dracut.conf.5.html (`mdadmconf`)
- **The kernel command line has `rd.auto=1`,** and `rd.luks.uuid=` of the root's LUKS volume from `post-install.sh`. It names no array until `host configure` adds `rd.md.uuid=` for the root's. Then only that one assembles in the initramfs. V (HDD host: `/proc/cmdline`).
- **The installed system has no `sgdisk` and no `strings`** until the storage role installs `gdisk`. V (HDD host).
- **installimage makes the same shape on NVMe drives:** three arrays (`/boot/efi` with metadata 1.0, `/boot`, the root's LUKS volume), named `rescue:0` to `rescue:2`, a BIOS boot partition as partition 4 of each drive, and GRUB on both, each boot code pointing at sector 2048. The partitions are `nvme<n>n1p<n>`. V (NVMe host: `lsblk`, `/proc/mdstat`, `mdadm --examine`).
- **A volume group on the mirror is then partition 5 of each drive,** after the BIOS boot partition. Seen on running hosts, 2026-12-29, with the EFI partition's array, partition 4 and the bitmaps as above.

## The boot

- **`rd.md.uuid=<uuid>` limits what the initramfs assembles:** "only activate the raid sets with the given UUID. This parameter can be specified multiple times." V: https://man7.org/linux/man-pages/man7/dracut.cmdline.7.html (`rd.md.uuid`)
  - **It takes mdadm's colon form,** `rd.md.uuid=00000000:00000000:00000000:00000000`, and with it only the arrays it names assemble in the initramfs, and the others after the root is mounted. V (as built: the kernel log).
- **A degraded array is started after two thirds of `rd.retry`,** which is 180 seconds by default: "After 2/3 of the time, degraded raids are force started." V: https://man7.org/linux/man-pages/man7/dracut.cmdline.7.html (`rd.retry`)
  - **The wait is for a member the array expects and that is absent,** such as a drive that died between a shutdown and the boot. V (as built: in a VM started with one of its two system drives gone, the root's array started 130.6 s into the boot).
  - **A member removed first (`mdadm --fail --remove`) is not waited for:** with one drive's members removed and that drive wiped, the root's array started 4.5 s into the boot, and the whole boot took 27 s. V (as built: the boot journal).
- **GRUB finds `/boot` by its array:** `BOOT_IMAGE=(mduuid/<UUID>)/vmlinuz-…` on BIOS, `(md/boot)` on UEFI. V (HDD host and VM: `/proc/cmdline`).
- **With the boot loader on both drives,** the first 440 bytes of each drive are the same, and so is the first MiB of each BIOS boot partition, where GRUB's core image sits. V (HDD host: `dd` of each, compared by checksum).
- **Boot code without its core image hangs.** With the table and its boot code copied and no `grub2-install`, a VM that tried the new drive first stopped at `GRUB` and didn't go on to the good drive. V (VM, BIOS).
- **`grub2-install` works before the drive has any member.** Run right after the table was copied, it wrote a core image that found `/boot` on the good drive: the VM started with the new drive first in its boot order. V (VM, BIOS).
- **A member of `/boot` that is still being copied stops GRUB or doesn't, by its place in the array.** As device 0 it did ([the other page](a-member-lost-at-install.md#why-the-install-waits-for-boot)). As device 1, at 0.1% and with its drive first in the boot order, it didn't, and the host started. V (VM, BIOS, once). That GRUB reads the lowest device is inferred from the two.
- **A new drive's EFI partition starts a UEFI host without a boot entry only through the fallback,** `\EFI\BOOT\BOOTX64.EFI`. QEMU's firmware takes it, with its saved settings and with fresh ones. V (VM, UEFI).

## Removing and adding a member

- **`mdadm /dev/<array> --fail <part> --remove <part>` printed only `mdadm: hot removed <part> from <array>`,** with no `set <part> faulty` line. V (as built).
- **After `--fail --remove`, `mdadm --examine --scan` still lists the removed member, and `mdadm --detail` doesn't.** `--examine` reads the superblocks on the devices, and the removed member's is left as it was; `--detail` asks the running array. V (as built); https://man7.org/linux/man-pages/man8/mdadm.8.html (`--examine`, `--detail`)
- **The alert `ArrayDegraded` followed the drive:** after `--fail --remove` it went pending, then firing, for all four arrays, and it resolved once they were rebuilt. It stayed quiet during an array's first sync. V (as built: the alert's state in Grafana).
- **The kernel's names of the two drives swapped between two boots:** `sda` became `sdb`. The ids under `/dev/disk/by-id/` stayed. V (as built).
- **A drive pulled from a running host leaves an idle array at `[UU]`.** `mdadm --remove detached` alone then fails with `Device or resource busy`; `--fail detached --remove detached` works. V (VM, BIOS).
- **A partition table copied onto a used drive brings back what its old partitions held.** `wipefs -a` on the whole drive erases the table's signatures only. With the table copied back to the same offsets, each partition read its old signature again, and udev assembled the old md members, of metadata 1.2 and 1.0, into arrays of their own (`md127`, `md126`, auto-read-only). `mdadm <array> --add` of such a partition failed with `mdadm: Cannot open <part>: Device or resource busy`. V: observed on loop devices on Fedora 45, 2026-12-18 (mdadm 4.6, util-linux 2.42.4, systemd 262.2), with `sfdisk -d | sfdisk` for the copy.
  - **A removed member of the same array was not assembled, and `--add` took it:** `mdadm: added <part>`, then a rebuild. The same without a bitmap and with an internal one. V: the same run, once each.
  - **`--add` to an array of metadata 1.2 replaces an old md superblock, and leaves a file system's signature.** An old 1.2 superblock sits where the new one is written, and an old 1.0 one, at the partition's end, was gone after the rebuild. An ext4 signature at offset 0x438 stayed, so `wipefs` listed `linux_raid_member` and `ext4` on the member; the storage planner refuses that as several signatures. V: the same run; V (code): `ansible/ansible_collections/autark8s/host/plugins/filter/storage_plan.py` (`_signatures`).
  - **`wipefs -a` on each partition, with the old arrays stopped, left one signature on each member after `--add`.** V: the same run.
- **The same on an installed host in a VM,** with `sgdisk --replicate` for the copy: a mirrored BIOS host on AlmaLinux 10.3 (kernel 6.12.0-264, mdadm 4.4, util-linux 2.40.2, gdisk 1.0.10, systemd 257), one drive's members removed and its partitions given old arrays of metadata 1.2 and 1.0 and a file system. The old arrays came up after the copy; with them stopped and each partition wiped, every `--add` worked, each member read one signature after the rebuild, `host prove mirror` printed `PASS` and the storage plan refused nothing. V: observed 2026-12-18, in a VM of `tests/host-vm/install`, variant `bios-mirror`.
  - **`sgdisk --replicate` and `--randomize-guids` each printed `Warning: The kernel is still using the old partition table.`** on the drive just wiped, in four runs of four, before `The operation has completed successfully.` After `udevadm settle` the kernel had the new partitions. The cause was not looked for. V: the same VM.
  - **udev started an old volume group again once the copied table brought its partition back.** `wipefs -a` of that partition then failed with `probing initialization failed: Device or resource busy`, and `mdadm --stop` of an old array under an active volume group with `Cannot get exclusive access`. After `vgchange -an`, both worked. V: the same VM.
- **What comes up by itself from another host's drives depends on LVM's devices file.** Three used NVMe drives, made on one VM, were attached to another that had a volume group of its own, `vg0`, on a mirror. V (VMs of AlmaLinux's cloud image, 10.3, 2026-12-29: kernel 6.12.0-264, mdadm 4.4, lvm2 2.03.41, systemd 257).
  - **With `/etc/lvm/devices/system.devices`,** the old arrays came up (`auto-read-only`) and no old volume group did.
  - **Without it, every old volume group came up too.** One of them was also named `vg0`: it started, and the host's own `vg0` didn't, so its mount was missing. LVM logged `VG vg0 finished` for the second one it saw. With the used drive erased, `vgchange -ay vg0` started the host's own.
  - **Our own install leaves the file:** Anaconda writes the installed system's, with every physical volume it knows. V (code): https://github.com/rhinstaller/anaconda/blob/rhel-10/pyanaconda/modules/storage/installation.py (`_write_lvm_devices_file`). On such a host in a VM, two starts with a used drive attached activated the host's groups and not the drive's. V (VM, BIOS: the console).
  - **LVM makes the file by itself only when it sees no volume group.** On a host with groups and no file, `pvcreate` and `vgcreate` said `Not creating system devices file due to existing VGs.` So a host installed without it stays without it. `vgimportdevices -a` makes one, of every group it sees. V: the same VMs; https://github.com/lvmteam/lvm2/blob/v2_03_41/man/lvmdevices.8_des. `installimage`'s scripts don't name the file. Its hosts have none: six of six, installed between 2026-11-21 and 2026-12-03 when autark8s still ran `installimage`. V (the running hosts, read 2026-12-29).
  - **`pvs --devices <pv>` calls a physical volume on another attached drive missing.** `pvs --devicesfile ""` showed both, neither missing. V: the same VMs.
  - **An array whose second member was a drive left behind** stayed `inactive` with its one member as `(S)`. One made with a `missing` member came up degraded. `mdadm --stop` stopped both.
  - **`vgchange -an --devices <pv> --select vg_uuid=<uuid>` reaches the used drive's group alone,** also when the host has one of that name. By name, LVM says `Multiple VGs found with the same name: skipping vg0`. With a file system of it mounted it changes nothing: `contains a filesystem in use`, exit 5.
  - **Then `mdadm --stop`, `wipefs -a` of each partition and `wipefs -a` of the drive left no partition and no signature,** and the host's own group stayed mounted and writable. V: the same VMs, two drives.
- **A member that is still being copied is in its array at once:** `slot` 1, `state` `spare`, in `/sys/block/<md>/md/dev-<part>/`. V (VM: during a copy slowed down).
- **Of several arrays that wait on the same drives, the kernel starts any one.** Among those that wait the choice is "based arbitrarily on address of mddev structure". V (code): https://github.com/torvalds/linux/blob/v6.12/drivers/md/md.c (`md_do_sync`). With `/boot`, the root and a volume group added one right after the other, the volume group went before the root in six runs of six. V (VM, BIOS).
- **`echo idle > /sys/block/<md>/md/sync_action` makes a copy give way to another array's,** and it goes on later. It took two tries when the kernel picked the same array again. V (VM, BIOS).

## GRUB's core image

- **`grub2-install --target=i386-pc` run while the arrays rebuilt printed, twice, ``grub2-install: warning: Couldn't find physical volume `(null)'. Some modules may be missing from core image..``,** then `Installation finished. No error reported.` The core image it wrote was byte for byte the one on the other drive. Run after every array was `[UU]`, it printed no warning. V (as built).
- **A core image's first sector names the rest of it:** its bytes 500 to 507 hold the sector the rest starts at on that drive, and bytes 508 and 509 the number of sectors that follow. Embedded in a BIOS boot partition it is twice the size of `core.img`, the second half being error-correction codes, and the partition is zero after it. With the partition at sector 2048 and at sector 4096, the first sectors differ and every sector after them is the same. V (as built: `grub2-bios-setup` of grub2 2.12 into image files on a workstation, read with `od` and `sha256sum`; and on mirrored hosts with grub2-pc 2.12-56.el10: the partition at sector 2048, the rest named at 2049, 157 sectors, the same on the two drives of a host); V (code): https://cgit.git.savannah.gnu.org/cgit/grub.git/plain/grub-core/boot/i386/pc/diskboot.S?h=grub-2.12 (`blocklist_default_start`, `blocklist_default_len`), https://raw.githubusercontent.com/rhboot/grub2/grub-2.12/util/setup.c (`save_blocklists`, `maxsec`, `grub_reed_solomon_add_redundancy`)

- **`grub2-install --target=i386-pc` works on a host started with UEFI,** and on a drive with sectors of 4096 bytes. The BIOS boot partition at sector 34 takes the core image. V (VM, 2026-12-31: grub2-pc 2.12-56.el10_3.1, a loop device of each sector size).
- **What `grub2-install` puts in `/boot/grub2/i386-pc` is the package's:** its modules, lists and `boot.img` equal those in `/usr/lib/grub/i386-pc` byte for byte. It doesn't copy `kernel.img`, `diskboot.img` and `lzma_decompress.img`, of which it makes `core.img`. A second run writes the same `core.img`. V (the same VM).

## How long it takes

- **A rebuild or a first sync runs at the HDDs' speed:** the four arrays with a 20 GiB volume group, 61 GiB in all, rebuilt in a few minutes; a 5.42 TiB array synced at 112 MB/s at its start and 175 MB/s at 28%, about 9 to 14 hours in all. V (as built: `/proc/mdstat`).
- **Reading the drives is slow meanwhile:** the storage role's dry run took several minutes where it takes 37 seconds, since `mdadm --examine` of a whole drive waits on the heads. V (as built).
- **The first sync of an 853 GiB array ran at 200 to 250 MB/s.** A reboot five minutes in did not stop it ("not clean -- starting background reconstruction"), and it ended 1 hour 8 minutes after that ("resync done"). `host prove mirror` then printed `PASS`, and the storage role planned nothing. V (as built: `/proc/mdstat`, the kernel log).
- **A boot took 32 seconds on the NVMe host,** with the root's array up 3.5 seconds in. V (the boot journal).
