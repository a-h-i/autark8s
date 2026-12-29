# Replacing a drive with a command

Status: approved 2026-12-29

How `autark8s host replace-drive` puts a new drive in the place of a failed one, for those who build and change it. **The command isn't built.** Until it is, a person follows [replace-a-mirrored-drive.md](../../docs/procedures/replace-a-mirrored-drive.md), whose steps it takes over.

**The good drive** keeps its copy, **the old drive** goes, **the new drive** comes. **The boot arrays** are those under `/boot` and, where there is one, `/boot/efi`.

## A person names the drive

```sh
autark8s host replace-drive <host>                        # says what it sees
autark8s host replace-drive <host> --old <id> [--apply]   # takes that drive out of its arrays
autark8s host replace-drive <host> --new <id> [--apply]   # fills that drive
```

```mermaid
flowchart LR
  look["No flag:<br>what it sees, and<br>the next command"] --> old["--old:<br>the old drive leaves<br>every array"]
  old --> swap["A person<br>swaps the drive"]
  swap --> new["--new:<br>the new drive<br>is filled"]
  new --> edit["A person edits the host file,<br>then host prove mirror"]
```

- **The arrays don't say which drive is meant.** After one member is taken out, a drive being removed looks like one that md lost track of. A spare looks like a replacement. So the command never picks a drive, and never says that one is healthy.
- **Each flag does one thing,** and the two aren't given together.
- **The same command again finishes an interrupted run.** Nothing is remembered between runs: each reads the host and starts at the first thing not done.
- **`--old` and `--new` change nothing by themselves.** They show each drive by id, model, serial and size, and each step. Then they ask in a terminal, or take `--apply`, like every host command. **That is the consent, also to erase a used drive:** nobody is asked for the serial a second time.
- **A read that is empty, fails, takes too long or can't be understood is a refusal,** never "nothing there".
- **A tool the host lacks is a refusal** that names `host configure`, which brings it.
- **It is a playbook,** `autark8s.host.replace_drive`, for one host at a time.
- **Two runs at once:** each write is one command on the host that takes a lock (`flock`), reads the good drive, the target, the array and its free slot again, and only then writes. Once a new drive has joined an array, `--new` for any other drive is refused.

## No flag: what it sees

It only reads. It prints the drives and arrays, then the first of these that fits, with the ids filled in. **It never says to swap a drive:** only `--old` does, after its proof.

| It sees                                                                                           | It prints                                                                                                                                                                                                |
| ------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Every array has both members, one of them on a drive the host file does not name, or being copied | How far each copy is, what to change in the host file, and `host prove mirror`                                                                                                                           |
| Every array whole                                                                                 | Nothing is missing. To take out a drive that reports errors: `--old`, once for each of the two drives                                                                                                    |
| Some of the new drive's steps done                                                                | The same `--new <id>` again                                                                                                                                                                              |
| No array has a member of the old drive, and a new drive is there                                  | `--new <id>`, for each drive that could be it                                                                                                                                                            |
| The same, and no new drive is there                                                               | The same `--old <id>` again, which proves the good drive and then says what to swap                                                                                                                      |
| A member `faulty` or missing, or a drive gone, and the other drive whole                          | Both readings: the drive failed (`--old <id>`), or md lost track of it ([add the member back](../../docs/troubleshooting/host-storage.md#an-array-is-degraded)). A drive that is gone has only the first |

## `--old`: take a drive out

**Before the first member goes,** all of this holds, or nothing is written:

- `<id>` is a drive of the system array in the host file. It may be gone from the host.
- **One and the same good drive covers every array.** Each array is a running RAID 1 of two members, the good drive's is `in_sync`, and none is resyncing.
- **A resync after an unclean shutdown has ended.** Until then nothing says which drive has the newer data, so `--old` is refused and says how far it is. [How long that is](#with-a-bitmap-and-without) depends on the bitmap.
- **The good drive can start the host:** what `host prove mirror --degraded <id>` judges, [of the good drive alone](#the-proof).
- **Every partition of the good drive is in an array,** except the BIOS boot partition. Any other means that the old drive may hold something with no copy.
- **The old drive has the same partitions,** by number, start and size as the kernel lists them, without a read of the drive. An extra one is a refusal: the mirrors don't cover it. When the drive is gone or can't be listed, the run says before it asks, and again at the end, that nobody knows whether it held anything else.

**Then, for each array:** read again that the good drive's member is `in_sync`, and take the old drive's out. When the drive is gone, the array forgets the member whose device is gone. It leaves an array with the good drive's member alone.

**At the end** the proof is asked again. If it passes, the command prints the serial to have swapped. If not, it says not to have the drive swapped, and why.

The proof reads structure. It doesn't show that every sector of the good drive can be read, or that the firmware will start it.

## `--new`: fill a drive

**Before any write, on every run:**

- `<id>` is a whole drive, and not the good one, under any of its names.
- **The host file names it for nothing else.** It may name it as the replacement already, in the old drive's place.
- The old drive is in no array, and the good drive passes the checks of `--old`. **When the old drive itself comes back wiped,** `<id>` is its old id, and after the first add it is in an array again. The computed table tells the two apart: with it, a member is one of the refill. Without it, the member is from before, and the run is refused and names `--old`.
- It is at least as big as the good drive, with sectors of the same size.
- **This host doesn't use it,** as [the next section](#a-used-drive) tells. That is a wrong target, not a used drive.

**How it knows its own table.** Each GUID on the new drive, the disk's and every partition's, is computed from the good drive's GUID in that place and from `<id>`, as the storage role computes those of the partitions it makes. On a rerun the table must be exactly the one it would write: the same numbers, starts, sizes, types and GUIDs. Somebody's data can have the same sizes, never those GUIDs. Any other table is content, and is erased with the rest: a copied, half-written or changed one too.

### A used drive

What is on the drive doesn't refuse it. **The run without `--apply` lists what will be erased:** each partition, signature, array and volume group, with its size and name. For an array or a group with empty slots it says how many, and the ids it has. It doesn't say where the other drive is. It adds that content without a signature can't be shown.

**First, what an earlier run did is set aside.** On a drive with the computed table, a partition that is in the same array as its partner on the good drive is this command's work, copied or not. That partition and everything on its array are left out of all the checks below, and are never erased. The checks hold for the rest of the drive. Shown in a VM: during the first copy of a mounted `/boot`, three of the rows below would have refused the rerun.

**Arrays and volume groups can come up from a used drive by themselves.** The kernel's stack in sysfs, from the drive's partitions upwards, shows which. Everything there is the used drive's, unless one of these holds:

| It is this host's, and the run is refused, when                                               | Read from                                                                                  |
| --------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------ |
| anything of it is mounted, swapped to or held open                                            | sysfs, `/proc/self/mountinfo`, `/proc/swaps`, the open count of each mapping               |
| an array started on it, or a volume group on it, also has a part on another drive here        | the array's UUID on each partition of every drive; `pvs --devicesfile ''` over every drive |
| an array on it, running or `inactive`, has its UUID in `/etc/mdadm.conf`                      | `mdadm --detail`                                                                           |
| a physical volume on it is in LVM's devices file                                              | `/etc/lvm/devices/system.devices`, by its PVID, where there is one                         |
| a volume group on it has a name of the host file, and no other drive has a group of that name | the host file, LVM by UUID                                                                 |

- **Looking takes every drive, changing only the named one.** Asked of one drive alone, LVM calls a physical volume on the next drive missing. So who belongs to a group is read over all drives, without the devices file. A member counts as absent only when every drive was read, and otherwise the run is refused. Only then `vgchange -an --devices <pv> --select vg_uuid=<uuid>` gets the one device and the UUID.
- **A name alone makes nothing ours.** An old host's group is often called the same as ours, and the UUID tells them apart. Shown in a VM beside a mounted group of the same name, which kept running.
- **The last row is the case that can't be told:** the only group of that name may be the host's own, or the host's own may be on a volume that is still locked. The run says so and names the UUID.
- **A host that `installimage` installed has no devices file,** also when autark8s ran it, before its first release. The row about that file never holds there, so an old group with a name of the host file is told by the last row alone. When the host's own group is seen on another drive, the old one is erased.
- **Active isn't in use.** Without the devices file a used drive's groups come up at the start, with nothing open. One can also come up in place of the host's own and be mounted there. That is refused as mounted, and the refusal names [the procedure's step](../../docs/procedures/replace-a-mirrored-drive.md#3-the-provider-replaces-the-drive).
- **An array or a group with an empty slot is the used drive's,** once no other drive here has a part of it.
- **An old copy of one of this host's arrays,** on the old drive put back unwiped, isn't in the running array. It is erased, when the good drive runs that array. When nothing runs it, the run is refused.
- **What can't be read, or a holder of another kind on it, such as an opened LUKS volume,** is a refusal that says what was seen.

### The steps

Each has a state it must leave, which is read back. A run starts at the first one that isn't reached, and each state accepts what the later steps leave.

| Step                        | The state it must leave                                                                                                                                                                                           |
| --------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **1. Erase**                | No partition, no signature, and nothing running on the drive; or the computed table, from an earlier run                                                                                                          |
| **2. Partition table**      | The computed table, its second header at the drive's end, and the kernel agreeing. Each partition is empty or a member of the array it is meant for; the BIOS boot partition is left to step 3, whatever it holds |
| **3. BIOS: GRUB**           | Boot code that points at the drive's own BIOS boot partition, and the good drive's core image there                                                                                                               |
| **4. The boot arrays**      | The new member `in_sync` in each                                                                                                                                                                                  |
| **5. UEFI: the boot entry** | An active entry for the new drive's EFI partition in the boot order, with every number that was there                                                                                                             |
| **6. UEFI: the dead entry** | No entry of this system names a partition that is gone                                                                                                                                                            |
| **7. The root**             | The new member `in_sync`                                                                                                                                                                                          |
| **8. The other arrays**     | The new member added                                                                                                                                                                                              |

- **A drive that has joined an array is never erased, and gets no table.** If it hasn't the computed one there, the run is refused.
- **Erasing goes from the top down:** volume groups are made inactive, arrays stopped, then each partition's signatures go, and the drive's table last. So a run that was cut short still sees the partitions that are left.
- **Each erase is one command under the lock:** it finds the device again, checks as above, and runs `wipefs -a` without `--force`. That opens the device for itself alone, so what was mounted or started since the check makes it fail, and the run stops. Shown in a VM on a partition that was mounted, in an array, or under an active volume, and on the whole drive.
- **What `wipefs` left is read back,** since its exit code doesn't say. On a partition with a partition table of its own inside it erases nothing and exits 0. That needs `--force`, and is a refusal that names [the procedure's step](../../docs/procedures/replace-a-mirrored-drive.md#4-find-the-new-drive).
- **Before each add** the good drive's member of that array is `in_sync`, the slot is free, and the partition is the one with the good member's number.
- **The new table can bring older content to light,** where its partitions start. Step 2 clears it by the same rules, from every partition that isn't a member of an array being filled.
- **GRUB comes before any member.** The copied table brings boot code that hangs without a core image. Written at once, GRUB finds `/boot` on the good drive. Shown in a VM: with the new drive first in the boot order and no member on it, the host started.
- **GRUB is written again when its state isn't reached,** once in a run, and never cleared. A core image cut short by an interruption is replaced that way. If it still differs from the good drive's, the run says so and goes on; the final proof needs the procedure's step for that.
- **Don't reboot from step 2 until the boot arrays are whole.** The run says it before step 2. GRUB and the firmware read a member [without asking whether it is copied](a-member-lost-at-install.md#why-the-install-waits-for-boot).
- **The root is waited for before the volume groups go in.** The kernel picks any array that waits ([md_do_sync](https://github.com/torvalds/linux/blob/v6.12/drivers/md/md.c)), and with all added at once the volume group went first in six VM runs of six.
- **A wait has no deadline.** It prints how far the copy is, and Ctrl-C is safe. It stops when either member is lost, `faulty` or can't be read, and names the drive.
- **The loader's path is read from the good drive's own boot entry,** and the file must be there. The generic `\EFI\BOOT` doesn't count. No such entry, or two that differ, is a refusal, already at `--old`.
- **A dead entry is deleted only when it is the only one,** loads the same path, and step 5 is reached. Otherwise the run names them and leaves them.

**At the end** it says how far the volume groups are, which can take 9 to 14 hours on a large hard disk. **It leaves the full proof to the operator:** put the new id in the old one's place in the array's `drives`, run `host pull`, and `host prove mirror` once the copies end. The proof reads its drives from the host file, so before the edit it can't pass. Handing it a pair of ids would save one command, hours later, for a second way to call it.

## The proof

`host prove mirror` stays the one judge of whether a drive can start the host. The CLI asks it before and after `--old`, and before `--new`. The play refuses to write when it isn't told that the proof passed. It judges BIOS and UEFI hosts, and needs three changes:

- **A judgement of the good drive alone,** for this command: members on the old or the new drive, and a copy onto the new one, are passed over. `--degraded` refuses each of them, so it can't be asked before the first member goes, nor on a rerun of `--new`. It stays as strict as it is, and is what `--old` ends with.
- **It never reads the drive that goes.** Today it reads the first sectors of every drive.
- **A limit on the whole answer, held on the operator's machine.** A read that a failing drive never answers can't be stopped on the host.

## Two layouts

Hosts that Hetzner's `installimage` made before our own install still run, and their drives are older. On BIOS they have [another layout](md-and-the-boot.md#what-a-host-that-installimage-installed-has): an array under `/boot/efi`, and the BIOS boot partition as number 4, though it comes first on the drive.

- **An array's role comes from what is mounted or opened on it,** down the chain from `/`, `/boot` and `/boot/efi`. It never comes from a partition's number, an array's name or its metadata version. An array with no role goes last.
- **The firmware decides between GRUB and a boot entry,** read from the running kernel. An array under `/boot/efi` says nothing about it.
- **The BIOS boot partition is found by its type.** The good drive has exactly one on BIOS.
- **On UEFI, `/boot/efi` is an array of metadata 1.0,** which the firmware can read as a plain partition.
- **A layout nobody recorded is refused:** `installimage` on UEFI, known by its `/etc/dracut.conf.d/99-hetzner.conf`.

## With a bitmap and without

A write-intent bitmap tells md after an unclean shutdown which parts of an array may differ, so that it copies those alone.

- **Decided: a new install's root array has one,** by default and without a setting. `/boot` and the EFI partition have none: they are copied in seconds. The install changes in a pull request of its own.
- **Both kinds of root must work.** Hosts of our own install from before that change have a root without one, and it isn't added to them. Hosts of `installimage` have one on every array.
- **No step depends on it.** Members are added and taken out alike, and a new drive is copied in full either way.
- **Only the wait before `--old` differs.** With a bitmap that resync is short. Without one it is the whole root: for 40 GiB about five minutes at 150 MB/s (both reckoned, not measured).

## What it is made of

- **One pure filter,** `replace_drive_plan`: a reading, the host file and the named drive in; the steps left or the refusals out. No task decides anything.
- **From the storage role:** its commands for reading a host, the resolver that finds a device again before a write (`storage_resolve`) and the check that nothing uses it (`storage_preflight`), both inside the locked command.
- **Not the storage role's scrub** (`scrub.yml`, `wipe_drive.yml`). It checks in one task and erases in the next, and its `wipefs --force` also erases what was mounted in between. It zeroes 16 MiB at each end too, which step 1 doesn't need.
- **From the procedure:** its commands for the members, GRUB and the boot entry, which ran on BIOS and UEFI. **The table is new in one respect:** the good drive's table is saved to a file, and one `sgdisk` call that names only the new drive loads it with the computed GUIDs. The procedure's call sets random ones; this one hasn't been run.
- **Not the storage role's planner, nor its `mdadm --examine --scan`.** The planner refuses the whole host when a failing drive makes two tools disagree, and the scan reads every drive. Of the old drive only its name and its members' state in sysfs are read. The one exception is LVM's look over every drive, when the old one is still in the host at `--new`: it has a time limit, and a refusal when that ends.

## How it is tested

- **The filter,** on answers recorded from VMs: each refusal, each step's state, and each read empty, failed or cut short. For the `installimage` layout there is a [whole host](../../tests/scripts/fixtures/storage-plan/README.md) with example ids. Its other states come from a VM laid out like it by hand.
- **The tasks, with stub tools that record each call.** The test follows every target, through its links and partitions, to the drive it is on in that reading. A drive that wasn't named may be read, and is written by nothing but md. This is worked out from the calls, never from the plan's names.
- **A wrong target:** the id's link points at the good drive, or moves between the read and the write. The run must refuse.
- **A read that fails,** at each write.
- **Used drives, in a VM with small spare drives:** one with an old array, one with an old volume group named like the host's, each erased and filled while the host's own group stays mounted; and one with a mounted partition, refused with nothing changed. **All of them are in step one, and run again on a host without a devices file,** as `installimage` left them. There the old group is started in place of the host's own first, and is erased while the host's stays whole. Two more there are refused: an old group over two used drives of which one is named, and an old group with a name of the host file when no other drive has one.
- **Busy between the check and the erase:** a stub mounts the partition in that moment. The run stops, and the file system is whole.
- **One swap on BIOS and one on UEFI in a VM,** in the mirror jobs of `install-vm` if they fit:
  - The VM is killed between two steps and during one, and the same command finishes.
  - With the VM off, the good drive's backing file is compared with its copy from before: outside the arrays not a byte differs.
  - The host then starts from each drive alone, on copies, with its known data.
- **Left out,** since they only make the list longer: two runs at once in a VM, a power cut at every write, and every name a drive can have.
- **What no test shows:** real firmware, a drive that answers slowly or with errors, and hours of rebuilding.

A swap took about four minutes in a VM, of the 60 a job has. The extra starts are measured before they are added.

## What an operator sees

The alert `ArrayDegraded` is how most operators get here. It opens [host-storage.md](https://autark8s.org/docs/latest/troubleshooting/host-storage/), whose section [An array is degraded](../../docs/troubleshooting/host-storage.md#an-array-is-degraded) asks whether the drive failed or the array only lost its member. **That section gets the command when it ships.** There is no page of its own, and the alert doesn't change.

- **The procedure stays whole** as the way on after a refusal.
- **During a replacement** `ArrayDegraded` fires for each array until it is whole. `DriveDisappeared` fires 30 minutes after the old drive is gone, for up to a day, unless the new one takes its kernel name. `DriveSaturated` is silent while anything is copied. Who hears nothing is in [the overview](README.md#who-is-told-and-who-isnt).

## Two steps

1. **The system mirror of two drives,** on BIOS and UEFI. A used drive as the new one is part of it, also on a host without LVM's devices file. Refused, with the procedure named: a mirror of three, and a drive that is also in a data mirror.
2. **Data mirrors,** arrays of whole drives. They have no table and no boot files, and `host prove mirror` doesn't judge them, so they need a proof of their own first.

## What is still hard

- **Raw data without a signature can't be shown.** Only the person who names the drive can know of it.
- **A failing drive that still answers.** No run had one.

- **A used drive with a group named like ours can keep our own from starting,** at the start after the swap, on a host without LVM's devices file. Our own install writes one; a host that `installimage` installed has none, also when autark8s ran it, before its first release ([the facts](md-and-the-boot.md#removing-and-adding-a-member)). The command stops and erases the old group, then names each group of the host file that isn't active. It starts none.

## For the build

Left open here on purpose, from the design's review:

- **What stays undone is named at the end:** a core image that differs, or a dead entry that was left, each with the procedure's step, since the full proof will fail on it.
- **A time limit on the operator's machine doesn't stop the command on the host.** The next run finds the lock held, and says so.
- **The marker of `installimage` counts in one direction.** Without it, the layout and the loader are still judged by what is read.
- **The backing files are compared by the drive's own sectors,** not by the bytes of the image file.
- **Tests of a rerun:** in the middle of erasing, during the first copy with `/boot` mounted, after GRUB and before the first member, with a core image cut short, and with a wiped drive that keeps its id. One test with stub tools has a second run come between a read and a write.
