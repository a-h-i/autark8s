# Mirrored drives

How a host keeps its system on two drives, what holds the two copies together, and what we learned about the ways they come apart.

| Page                                                       | What it covers                                                                                    |
| ---------------------------------------------------------- | ------------------------------------------------------------------------------------------------- |
| [a-member-lost-at-install.md](a-member-lost-at-install.md) | How AlmaLinux's installer can start an array with one drive, and why the install repairs it       |
| [md-and-the-boot.md](md-and-the-boot.md)                   | What mdadm, dracut, GRUB and the firmware were found to do on a mirror, each fact with its source |
| [replace-drive.md](replace-drive.md)                       | The design of the command that puts a new drive in a failed one's place                           |

What mdadm, LUKS and dracut do on any drive is in [research/host-storage.md](../research/host-storage.md).

## The mirror

A host is mirrored when `storage.system.on` in its host file names an array. The install partitions every drive of that array alike and makes one RAID 1 array over the same partition of each drive:

| Partition | What it is                                                                             |
| --------- | -------------------------------------------------------------------------------------- |
| 1         | The EFI partition: the array `esp`, metadata 1.0                                       |
| 2         | `/boot`: the array `boot`, metadata 1.2                                                |
| 3         | The root's LUKS volume: the array `root`, metadata 1.2                                 |
| 4         | The BIOS boot partition with GRUB's core image, in no array, before the first megabyte |

- **Rule: the partitions have these numbers on every drive.** `kickstart-pre.sh` stops the install when the kernel lists others.
- **Choice: one layout, with the boot loaders of BIOS and UEFI,** whichever the installer was started in. A rescue system can be started in one mode and the server's own drives in the other. A host with one drive has the same partitions, without arrays.
- **Anaconda installs the boot loader of its own mode, and the kickstart adds the other.** On UEFI that is `grub2-install --target=i386-pc` on each system drive. On BIOS the packages bring the EFI files, and `gen_grub_cfgstub` writes the configuration that points GRUB at `/boot`. No boot entry can be written on BIOS, so UEFI starts such a host through `EFI/BOOT/BOOTX64.EFI`.
- **Choice: the BIOS boot partition is number 4, at sectors 34 to 2047.** `/boot/efi`, `/boot` and the root keep the numbers and the places they have on hosts that were installed with UEFI before. That start is also how `host prove mirror` knows a host with both boot loaders.
- **A service keeps the BIOS boot loader at the installed GRUB package.** GRUB's own package updates the EFI files, which are in the mirror. It writes nothing for BIOS on a host that runs with UEFI, so the one for BIOS would stay at the version of the install.
  - `autark8s-bios-loader.service` (the `bios_loader` role) runs at each boot, and `autark8s host update` starts it after the packages. So it also follows a plain `dnf update`, at the next boot.
  - It compares GRUB's files in `/boot/grub2/i386-pc` with the package's, and each drive's boot code and core image with the ones there. It runs `grub2-install` only where something differs, one drive at a time, and checks what it wrote.
  - **It copies `kernel.img`, `diskboot.img` and `lzma_decompress.img` into that folder too,** once no drive is left to write. `grub2-install` makes the core image of them and doesn't copy them, so an update that changes only these would go unseen.
  - **Their absence says that a write is not finished.** `grub2-install` removes them when it succeeds, and [puts the folder back as it was when it fails](md-and-the-boot.md#grubs-core-image). So after a drive that could not be written, or a run that was cut off, the next run writes every drive again. While one drive stays broken, the good one is written again at each boot. After someone else has run `grub2-install`, one write too many follows.
  - A drive it can't write, or whose BIOS boot partition it can't find, leaves a failed unit that names the drive. The other drive is tried all the same. A member that is gone from the arrays is not under `/boot`, and fails nothing.
  - It doesn't watch the package's files, and doesn't run at shutdown: a write that a power-off cuts short is the one thing that can break a loader that worked.
- **Hosts from v0.2 or earlier have one boot loader,** and keep it: partition 1 is the EFI partition on UEFI, or the BIOS boot partition on BIOS, and there is no partition 4. Nothing converts them. Every command treats them as before.
- **Choice: metadata 1.0 for the EFI partition.** It sits at the member's end, so firmware that knows nothing of md reads each member as a plain EFI partition.
- **A volume group on the system array** has a mirror of its own, on a further partition of each drive. The storage role makes it.

## What a host starts from

What runs before the kernel reads one member by itself, and doesn't ask md whether that member is up to date:

1. **The firmware.** UEFI follows its boot order, which has an entry for each drive's EFI partition. Without an entry it falls back to `EFI/BOOT/BOOTX64.EFI`. BIOS runs GRUB's boot code from the first sector of a drive, and the install puts it on each.
2. **GRUB** reads `/boot` from a member that carries the array's UUID.
3. **The kernel** starts the arrays with md, which knows what is copied. From here on a copy under way is safe.

**So `/boot` and the EFI partition have to be copied before a host reboots, and the root doesn't.** A host whose first drive held an empty member of `/boot`, not copied yet, stopped at `grub rescue>` ([how that was shown](a-member-lost-at-install.md#why-the-install-waits-for-boot)).

## What keeps it whole

| When                      | What looks                          | What it does                                                                                                                                                                                                   |
| ------------------------- | ----------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| At the end of the install | `kickstart-mirror.sh`               | Adds a missing member back and says so. Fails the install when an array can't be made whole                                                                                                                    |
| `host configure`          | The storage role's plan             | Changes nothing on the system drives while an array isn't whole, and refuses a run that asks for a change there. It adds no member back                                                                        |
| While the host runs       | `mdmonitor`                         | Writes md's events to the journal. The role starts it on a host with arrays                                                                                                                                    |
| When you ask              | `autark8s host prove mirror <host>` | Prints `FAIL:` when an array lacks a member or is still copied to, or when a drive lacks a boot loader: GRUB's for BIOS, or the boot entry when it runs with UEFI. Warns when GRUB's is older than its package |

## Who is told, and who isn't

**With telemetry,** in a project that states `observability.ingest` and takes the LGTM stack's host alerts:

- **Alloy on the host** sends the node exporter's metrics, `node_md_*` among them, and the smartctl exporter's, to the project's ingest.
- **`ArrayDegraded`,** critical after five minutes, fires for each array with a failed member or one that is only missing. Shown with `promtool test rules` on two arrays, one with a member missing and none failed: it fires for that one alone. Its runbook is [host-storage.md](../../docs/troubleshooting/host-storage.md#an-array-is-degraded).
- **The alerts in `drives.yaml`** watch the drives themselves: failing, wearing out, or gone.
- **`DriveSaturated` stays silent** while an array of the host is checked, synced or rebuilt.

**Without it,** someone has to look: `host configure` notes that the system array isn't whole, and `host prove mirror` fails.

**Gaps:**

- **A project with no `observability.ingest` hears nothing** until someone runs one of those two. Alloy is installed on its hosts, and off.
- **A drive that holds its data and can't start the host has no alert,** for want of GRUB or a boot entry. `host prove mirror` sees both, when someone runs it.
- **A host installed before the install checked its mirror** may have lost a member without a word. If it is the first drive's member of `/boot`, the host may start an old `/boot`, and a kernel update then doesn't take effect: GRUB reads that member without looking at its age. This follows from GRUB's source and was not tried.
- **Between the install and the first `host configure`, no telemetry runs.** So the install itself has to say that an array lost a member, or stop.

## When a drive goes

- **The host runs on,** from the other drive, and every array shows `[U_]` or `[_U]`.
- **It can still reboot.** The initramfs waits for the drive before it starts the root's array without it.
- **`host configure` still runs through,** as long as nothing in the host file asks for a change on the system drives.
- **Replacing the drive** is [replace-a-mirrored-drive.md](../../docs/procedures/replace-a-mirrored-drive.md), and what the states look like is [host-storage.md](../../docs/troubleshooting/host-storage.md#a-system-on-a-mirror).
