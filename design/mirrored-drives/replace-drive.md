# Replacing a drive with a command

How `autark8s host replace-drive` puts a new drive in the place of a failed one, for those who build and change it. **The command isn't built.** Until it is, a person follows [replace-a-mirrored-drive.md](../../docs/procedures/replace-a-mirrored-drive.md), whose steps this design takes over.

- **The good drive** is the one that keeps its copy (in a mirror of three, the first that is whole), **the old drive** the one that goes, **the new drive** the one that comes.
- **The boot files** are what a host reads before md runs: GRUB on BIOS, the EFI partition on UEFI, and `/boot` on both. **The boot arrays** are those under `/boot` and, where there is one, `/boot/efi`.

## One command, run twice

```sh
autark8s host replace-drive <host> [--old <id>] [--new <id>] [--apply]
```

```mermaid
flowchart TB
  read["Read the host"] --> state{"Which state?"}
  state -->|"the old drive is in an array"| out["Take its members out"]
  out --> proof["Prove that the good drive starts the host alone"]
  proof --> person["A person swaps the drive"]
  person -->|"run it again"| read
  state -->|"a new drive is there"| table["Copy the partition table"]
  table --> boot["Make the new drive start the host"]
  boot --> fill["Refill the root, then the volume groups"]
  fill --> check["Prove the mirror"]
  state -->|"anything else"| refuse["Refuse, and say why"]
```

- **It keeps no state of its own.** Each run reads the host and goes on from what it finds. So running it again after an interruption is always right, and there is no resume flag.
- **Without `--apply` it changes nothing.** It names the good, the old and the new drive by id, model and size, with each step it would take.
- **It reads again before each write.** A read that is empty, fails or can't be understood is a refusal, never "nothing there".
- **It is a playbook,** `autark8s.host.replace_drive`, as the other host commands are. It takes one host, since a person stands beside it.
- **What stays with a person:** finding and swapping the drive, editing the host file, and the [rescue](../../docs/troubleshooting/host-boot-and-unlock.md) of a host that doesn't start.

## Two layouts, one set of rules

Our own install lays a mirror out one way. Hosts that Hetzner's `installimage` made before it are still running, and their drives are older, so the command meets them first.

| On each drive            | Our install                                      | `installimage`, on BIOS                         |
| ------------------------ | ------------------------------------------------ | ----------------------------------------------- |
| **BIOS boot partition**  | Number 1, on BIOS only                           | Number 4, and yet the first on the drive        |
| **EFI partition**        | Number 1, on UEFI only: an array of metadata 1.0 | Number 1, on BIOS too: an array of metadata 1.0 |
| **`/boot` and the root** | Numbers 2 and 3                                  | Numbers 2 and 3                                 |
| **Volume groups on it**  | From number 4                                    | From number 5                                   |
| **Names of the arrays**  | `<host>:esp`, `<host>:boot`, `<host>:root`       | `rescue:0`, `rescue:1`, `rescue:2`              |
| **Write-intent bitmap**  | On the volume groups' arrays only                | On every array                                  |

`installimage` on UEFI was never recorded. The rules below don't need to know it.

- **An array's role comes from what is mounted or opened on it,** down the chain from `/`, `/boot`, `/boot/efi` and each volume group. It never comes from a partition's number, an array's name or its metadata version.
- **An array with no role found is treated as data,** and goes last. `/boot` or `/` with no array under it is a refusal, and so is `/boot/efi` on UEFI.
- **The firmware decides how the host starts,** read from the running kernel. An array under `/boot/efi` says nothing about it: a BIOS host may have one.
- **The BIOS boot partition is found by its type.** On BIOS there must be exactly one on each drive. None, or two, is a refusal.
- **A member's partner is the partition of the same number on the good drive,** since the table was copied from it. That is the only use of a number, and it holds for any layout.
- **A partition of the good drive in no array, other than the BIOS boot partition,** can't be refilled. The run names it, leaves the new one empty and goes on.
- **A tool the host lacks is a refusal that names `host configure`,** which brings it. On these hosts `sgdisk` came with the storage role.

## The states

Everything is judged from one reading: the drives by id, sysfs for each array and member, the partition tables, what each partition holds, and the firmware's boot entries. The host file says which drives belong to which array.

| State                   | How it is recognised                                                                                            | What the run does                                                   |
| ----------------------- | --------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------- |
| **Whole**               | Every array has an `in_sync` member on each of its drives                                                       | Nothing, unless `--old` names a drive to take out                   |
| **Failed, still there** | A member is `faulty`, and its drive answers                                                                     | Takes out every member of that drive                                |
| **Gone, still listed**  | A drive of the host file isn't on the host, and an array still has a member whose device is gone                | Has the arrays forget it                                            |
| **Ready for the swap**  | No array has a member of the old drive, and no new drive is there                                               | Proves the good drive, names the drive to swap, and ends            |
| **Lost track of**       | An array misses a member, no member is `faulty`, and the drive that should hold it is `in_sync` in other arrays | Refuses: the drive didn't fail. It names the page that adds it back |
| **New drive, blank**    | A whole drive that the host file doesn't name, or names and no array has, with no signature and no partition    | Copies the partition table                                          |
| **New drive, in use**   | The same, with anything on it                                                                                   | Refuses, unless `--new` names it                                    |
| **Table copied**        | Its partitions have the good drive's numbers, starts and sizes, and GUIDs of their own                          | Clears them, then goes on with the boot files                       |
| **Partly filled**       | Some arrays have their member on the new drive                                                                  | Adds the missing ones, in order                                     |
| **Copying**             | Every array has its member, and one is still being rebuilt                                                      | Says how far each one is                                            |

- **The table is compared by number, start and size,** never by the order on the drive, which differs from the order of the numbers on an `installimage` host.
- **An array of two whole drives, a data mirror, has fewer states:** there is no table and no boot file, and the drive itself is the member.
- **One case can't be told apart.** On a data mirror whose only member on a drive is gone, a drive that was taken out and one that md lost track of look the same. The run then names both readings and changes nothing without `--old` or `--new`.
- **A drive wiped and put back keeps its id.** It is the new drive because it is blank and in no array, whatever its name.

## The writes

In this order. Each one is a single command on the host, which runs to its end when the connection is lost.

| Write                                                                   | What must be true before it                                                      | An interruption after it leaves                                    | What the next run does        |
| ----------------------------------------------------------------------- | -------------------------------------------------------------------------------- | ------------------------------------------------------------------ | ----------------------------- |
| **1. Take out a member** of the old drive                               | Every array the old drive is in has an `in_sync` member on a good drive          | Some arrays with one member, the others as they were               | Takes out the rest            |
| **2. Clear the new drive,** when `--new` names it                       | It is in no array with another drive, and no array on it is in `/etc/mdadm.conf` | A drive that is blank, or still holds something                    | Clears it again, or goes on   |
| **3. Copy the partition table**                                         | The new drive is blank, isn't the good one, and is at least as big               | The whole table, or none: one command writes it with its new GUIDs | Goes on, or copies it         |
| **4. Clear the new partitions,** all of them                            | The table and the kernel agree, and no partition is in an array                  | Some partitions with an old signature                              | Clears those that are in none |
| **5. BIOS: write GRUB**                                                 | The one partition of the type BIOS boot is empty                                 | A core image that is whole, or not                                 | Writes it when it differs     |
| **6. Add the boot arrays:** `/boot`, and `/boot/efi` where there is one | The good drive's member is `in_sync`                                             | A copy under way, which md goes on with                            | Waits for it                  |
| **7. UEFI: the boot entry**                                             | `/boot/efi` is whole on the new drive                                            | An entry in no boot order, or a dead one still there               | Does what is missing          |
| **8. Add the root, then the volume groups**                             | The boot files are whole on the new drive                                        | Copies under way, and arrays still to add                          | Adds the rest                 |

- **GRUB comes before any member.** The copied table brings the good drive's boot code with it, and that code hangs at `GRUB` for want of a core image. A person writes GRUB last, so a reboot during the rebuild hits that. Written at once, it finds `/boot` on the good drive. Shown in a VM: with the new drive first in the boot order and no member on it yet, the host started.
- **Write 4 clears every partition of the new drive,** the BIOS boot partition included, whatever its number. A used drive can hold an old core image there.
- **Write 5 depends on the firmware, and so does write 7.** A BIOS host with an EFI partition gets GRUB and no boot entry. The entry of write 7 takes its partition number from the member under `/boot/efi`.
- **On BIOS, an array under `/boot/efi` goes in with `/boot`,** though the host starts without it: 256 MiB cost nothing, and one order is simpler than two.
- **`/boot` is waited for before the root goes in.** GRUB reads a member without asking whether it is copied ([why](a-member-lost-at-install.md#why-the-install-waits-for-boot)). A new member that took the second place in its array didn't stop the host while it was copied, one that took the first place did. So the window is `/boot`'s own copy, and the run says not to reboot during it.
- **The root goes before the volume groups, and is waited for.** The kernel picks any of the arrays that wait, so adding them together lets a volume group of many hours go first ([md_do_sync](https://github.com/torvalds/linux/blob/v6.12/drivers/md/md.c)). It did in six VM runs of six.
- **The wait has no deadline.** It prints how far each array is, and ends only when the copy is done or the member is lost. Stopping it is safe.
- **The dead boot entry goes last,** once the new one is in the order. Entries are told apart by partition id. The new order is the old one with the new entry added, and a write that would lose any other number is a refusal.

## How it ends

- **Before the swap** with what `host prove mirror --degraded <old id>` checks. If the good drive can't start the host alone, the run says not to have the drive swapped, and why.
- **After the swap,** once the volume groups are filling and every other array is whole. It doesn't wait the 9 to 14 hours a large hard disk takes. It says how far each array is, and that `host prove mirror` is still to be run.
- **When every array is whole,** also on a later run, with what `host prove mirror` checks.
- **It names what to change in the host file:** the `drives` line of each array that lists the old id, with the new id in the same place, and `host pull` for the `hardware` block. It edits neither.

## What it refuses

- **A host without a mirror,** or an `--old` that the host file has in no array.
- **A good drive that isn't whole:** an array the old drive is in has no `in_sync` member elsewhere, or a member on the good drive is `faulty`.
- **An old and a good drive that are the same,** or two drives with one partition id. A clone answers to the other's names.
- **A new drive that is too small,** by bytes.
- **A new drive that holds something,** unless `--new` names it. The refusal says what it holds.
- **More than one drive that could be the new one,** until `--new` names it.
- **A new drive the host uses:** mounted, in a volume group that is open, or in an array of `/etc/mdadm.conf`.
- **A kernel that has other partitions than the table,** on the new drive after the copy.
- **A partition on the new drive in the wrong array.**
- **Any reading it can't understand.**

There is no flag to go on anyway. The procedure stays for what the command refuses.

## What an operator sees

The alert `ArrayDegraded` is how most operators get here, so the command ships with the page it opens. The telemetry, and who hears nothing, is in [the folder's overview](README.md#who-is-told-and-who-isnt).

- **`docs/troubleshooting/mirror-lost-a-drive.md`** is new and has one symptom: a mirror that has lost a drive. It opens with the one question that matters:
  - **The drive failed:** `host replace-drive`.
  - **The array only lost track of it:** the drive answers, has no errors and is whole in the other arrays. Add the member back.
- **`runbook_url` of `ArrayDegraded` opens that page,** changed in the pull request that ships the command, so adopters update their alert files once.
- **[host-storage.md](../../docs/troubleshooting/host-storage.md#a-system-on-a-mirror) gives up to it** what a degraded and a rebuilding array look like. It keeps what a healthy mirror looks like, and how the storage plan reads one that isn't whole.
- **The procedure** shrinks to the swap itself, what a person does when the command refuses, and a link here.

What the alerts do meanwhile, read from their rules:

| Alert              | During a replacement                                                                                                                                         |
| ------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `ArrayDegraded`    | Fires for each array until that array is whole, for hours on a large volume group. A member being copied doesn't count as active                             |
| `DriveDisappeared` | Fires 30 minutes after the old drive is gone, and stops within a day. It goes by the kernel's name, so it stays quiet when the new drive takes the old one's |
| `DriveSaturated`   | Silent while any array of the host is copied                                                                                                                 |

## What it is made of

**Reused:**

- **From the storage role:** the commands it reads a host with; the resolver, which finds a device again by what stays with it before each write (`storage_resolve`); the check that nothing uses a device (`storage_preflight`); and the steps that clear a drive and a partition (`wipe_drive.yml`, `scrub.yml`).
- **From the procedure:** its commands for the members, the table, GRUB and the boot entry, which ran on BIOS and UEFI.
- **`host prove mirror`,** which the CLI runs after the play. It judges on the operator's machine, so a second copy in the playbook would drift from it.

**New:**

- **One pure filter,** `replace_drive_plan`: a reading and the host file in, a state and the steps left or the refusals out. No task decides anything.
- **The playbook,** which reads, asks the filter, takes one step and reads again.
- **The reads of the boot entries and of each member's state,** which the storage role doesn't have.

**Not reused: the storage role's planner.** It refuses the whole host when two tools disagree about a device, and a failing drive makes them disagree. That is right for a run that may erase, and wrong for the one that replaces that very drive. So this filter reads the good and the new drive in full, and asks the old one for nothing but its name and its members' state.

## How it is tested

| What                                                                                             | Where                                                                   |
| ------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------- |
| **Every state and every refusal,** and each read empty, failed or cut short                      | Unit tests of the filter, on answers recorded from VMs, in both layouts |
| **An invariant on every plan,** worked out from the reading alone: no write names the good drive | The same tests, on every recorded reading                               |
| **The commands and their order**                                                                 | The tasks with stub tools, as `storage-ops` does                        |
| **The arrays with the real mdadm,** the run stopped after each write and started again           | A VM with small spare drives, whose system isn't touched                |
| **One whole swap on BIOS and one on UEFI,** ending with a start from the new drive alone         | The two mirror jobs of `install-vm`, which have such a host running     |

- **A whole swap took about four minutes in a VM,** restarts included, without the start from the new drive alone. The jobs have a limit of 60 minutes. Whether it fits is measured before it is added.
- **The `installimage` layout is recorded already,** as a whole host: [host-c-installed.capture.json](../../tests/scripts/fixtures/storage-plan/README.md), from a real BIOS host just installed, with every id an example. It has no volume group on the mirror, and it lacks the reads this command adds.
- **The rest comes from a VM laid out like it by hand:** the same partitions, metadata, names and bitmaps, a volume group on number 5, and drives with made-up serials. A swap there records each state, and no real host is read. That run is also the one proof of the command on that layout. Whether a VM job repeats it is decided by what it costs.
- **What no test shows:** `installimage`'s own output on UEFI, real firmware, a drive that answers slowly or with errors, and hours of rebuilding.

## What differs from what was agreed

- **`--old` is added.** `DriveFailing` can fire while every array is whole. Nothing in the arrays then says which drive should go, so a person has to.
- **One flag names the new drive,** `--new`, and it also allows its erasure. Naming a drive by its serial is the moment of care, and a second flag would only repeat it.
- **GRUB is written before the members,** where the procedure writes it after them. The reason is above.
- **The run after the swap ends before the volume groups are whole.** Ending with the full proof would keep it, and the operator's terminal, open for up to 14 hours.
- **The arrays are tested in a VM, not in the storage tests' container.** That container has no drive, no loop device and no device mapper, and it shares the kernel of the machine it runs on. Giving it md would let a test reach the arrays of a developer's workstation.

## Two steps

Both are meant for v0.3, a pull request each:

1. **The system mirror,** on BIOS and UEFI and in both layouts. A mistake there costs the host, and it has all the boot files. Until step 2, a drive of a data mirror is a refusal that names the procedure, and nothing is written, also when the same drive is in both.
2. **Data mirrors:** arrays of whole drives. They add the drive itself as a member and leave out the table and the boot files. The states and the order of the writes stay.

## What the trials say is hard

- **Which drive is which.** The kernel's names swap between boots, a pulled drive leaves idle arrays at `[UU]`, and an NVMe drive has several ids. Everything goes by the id in the host file, found again before each write.
- **What a used drive brings back.** With the table copied to the same places, old arrays and volume groups start by themselves, at once, and hold the partitions.
- **The moments when a reboot hurts.** They are short now, but a person has to know them. The run says before it starts which step it is.
- **A host whose system arrays have no write-intent bitmap,** which is every host of our own install. After an unclean shutdown md can copy the whole array again instead of what changed. For a root of 40 GiB that is about five minutes at the 150 MB/s of a large hard disk (reckoned, not measured), and `/boot` takes seconds. The host runs meanwhile. The proposal is to leave it: the install isn't changed for this command, which works with a bitmap and without.
- **A failing drive that still answers.** No run had one that reads slowly or badly. A read of it may hang, so each one needs a limit.
- **A rebuild that stands still.** `echo idle` to the array's `sync_action` starts one again that was held back. No run had one that hung by itself.
