# Replacing a drive with a command

Status: approved 2026-12-29

How `autark8s host replace-drive` puts a new drive in the place of a failed one, for those who build and change it. A person follows [replace-a-mirrored-drive.md](../../docs/procedures/replace-a-mirrored-drive.md). The steps one by one are in [replace-a-mirrored-drive-by-hand.md](../../docs/procedures/replace-a-mirrored-drive-by-hand.md), for what the command refuses.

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

- **The arrays don't say which drive is meant.** A drive being removed looks like one that md lost track of, and a spare like a replacement. So the command never picks a drive, and never says that one is healthy.
- **Each flag does one thing,** and the two aren't given together.
- **The same command again finishes an interrupted run.** Nothing is remembered between runs: each reads the host and starts at the first thing not done. With nothing left to do it says so, writes nothing, and succeeds unless [data is known to be lost](#places-that-cant-be-read).
- **`--old` and `--new` change nothing by themselves.** They show each drive by id, model, serial and size, and each step: `--old` which drive goes and which one must stay, `--new` which one it copies from and which one it fills. Then they ask in a terminal, or take `--apply`, like every host command. **That is the consent, also to erase a used drive.**
- **The drive that was shown is the drive that is written.** Its serial, size and the kernel's `diskseq` are kept for the run and compared inside each locked write, which then works on that device and not on the link again. Any other disk stops the run. That is compared last, after the slow tools. What is left is a drive swapped for another between that and the moment the writing tool opens it.
- **A read that is empty, fails, takes too long or can't be understood is a refusal,** never "nothing there". Only a list that is empty on a healthy host, such as that of [unreadable places](#places-that-cant-be-read), may be empty, when its read is known to have succeeded.
- **A tool the host lacks is a refusal** that names `host configure`, which brings it.
- **It is a playbook,** `autark8s.host.replace_drive`, for one host at a time.
- **Two runs at once:** each write is one command on the host that takes a lock (`flock`), reads the good drive, the target, the array and its free slot again, and only then writes. Once a new drive has joined an array, `--new` for any other drive is refused.
- **It refuses only when something better can be done first,** and names that. What is already lost is named, not rescued: a host can be replaced, and the apps on it have replicas and backups.

## No flag: what it sees

It only reads. It prints the drives and arrays, then the first of these that fits, with the ids filled in. **Only `--old` says to swap a drive,** after its proof.

| It sees                                                                                           | It prints                                                                                                                                                                                 |
| ------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Every array has both members, one of them on a drive the host file does not name, or being copied | How far each copy is, what to change in the host file, and `host prove mirror`                                                                                                            |
| Every array whole                                                                                 | Nothing is missing. To take out a drive that reports errors: `--old`, once for each of the two drives                                                                                     |
| Some of the new drive's steps done                                                                | The same `--new <id>` again                                                                                                                                                               |
| No array has a member of the old drive, and a new drive is there                                  | `--new <id>`, for each drive that could be it                                                                                                                                             |
| The same, and no new drive is there                                                               | The same `--old <id>` again, which proves the good drive and then says what to swap                                                                                                       |
| Each drive has the only copy of some array                                                        | Which array is only on which drive. If both drives work, [add the members back](../../docs/troubleshooting/host-storage.md#an-array-is-degraded). If not, install the host again          |
| A member `faulty` or missing, or a drive gone, and the other drive whole                          | The drive failed (`--old <id>`), or md lost track of it ([add the member back](../../docs/troubleshooting/host-storage.md#an-array-is-degraded)). A drive that is gone has only the first |

## `--old`: take a drive out

**Before the first member goes,** all of this holds, or nothing is written:

- `<id>` is a drive of the system array in the host file. It may be gone from the host.
- **The two ids are two drives.** A host file that names one drive twice is refused, by the look and by `host prove mirror` too.
- **One and the same good drive covers every array.** Each array is a running RAID 1 of two members, the good drive's is `in_sync`. A refusal says which drive the system is on and which one lacks members.
- **A resync after an unclean shutdown has ended.** Until then nothing says which drive has the newer data, so `--old` is refused and says how far it is. [How long that is](#with-a-bitmap-and-without) depends on the bitmap.
- **The good drive can start the host:** what `host prove mirror --degraded <id>` judges, [of the good drive alone](#the-proof). The refusal says that the host wouldn't come up after the swap, and names the procedure's step that writes the boot loader, to be run on the good drive.

**Before it asks, it also says,** and refuses for neither:

- **Which partitions are in no array,** on either drive, except the BIOS boot partition: they aren't copied. The old drive's come from the kernel's list, without a read of the drive. A partition that md left is not named: udev still has its array's UUID, and that array runs here. When it is gone or can't be listed, nobody knows whether it held anything else.
- **What of the good drive is already known to be unreadable** ([below](#places-that-cant-be-read)).

**Then, for each array:** read again that the good drive's member is `in_sync`, and take the old drive's out. When the drive is gone, the array forgets the member whose device is gone. It leaves an array with the good drive's member alone.

**When the old drive never answers,** md marks its member `faulty`, but can't remove it while a write waits for that drive. That one wait ends at a time limit, and since the good drive has passed, the run says to switch the host off, have the drive taken out, and give the same command again. When the root has a write that waits too, not even a login ends (seen in a VM). The proof's own limit then ends the run before any check, and it says the same, that nothing was checked, and to keep the drive.

**At the end** the proof is asked again. If it passes, the command prints the serial to have swapped, and the one that must stay. If not, it says not to have the drive swapped, and why.

The proof reads structure. It doesn't show that the firmware will start the good drive.

## `--new`: fill a drive

**Before any write, on every run:**

- `<id>` is a whole drive, and not the good one, under any of its names.
- **The host file names it for nothing else.** It may name it as the replacement already, in the old drive's place.
- **A resync after an unclean shutdown is waited for,** as a copy is.
- The old drive is in no array, and the good drive passes the other checks of `--old`. **When the old drive itself comes back wiped,** `<id>` is its old id, and after the first add it is in an array again. The computed table tells the two apart: with it, a member is one of the refill. Without it, the member is from before, and the run is refused and names `--old`.
- It is at least as big as the good drive, with sectors of the same size.
- **This host doesn't use it,** as [the next section](#a-used-drive) tells.

**How it knows its own table.** Each GUID on the new drive, the disk's and every partition's, is computed from the good drive's GUID in that place and from `<id>`, as the storage role computes those of the partitions it makes. On a rerun the table must be exactly the one it would write: the same numbers, starts, sizes, types and GUIDs. Any other table is content, and is erased with the rest.

### A used drive

What is on the drive doesn't refuse it. **The run without `--apply` lists what will be erased:** each partition, signature, array and volume group, with its size and name. For an array or a group with empty slots it says how many, and the ids it has. It adds that content without a signature can't be shown: only the person who names the drive can know of it.

**First, what an earlier run did is set aside.** On a drive with the computed table, a partition that is in the same array as its partner on the good drive is this command's work, copied or not. That partition and everything on its array are left out of all the checks below, and are never erased. The checks hold for the rest of the drive.

**Arrays and volume groups can come up from a used drive by themselves.** The kernel's stack in sysfs, from the drive's partitions upwards, shows which. Everything there is the used drive's, unless one of these holds:

| It is this host's, and the run is refused, when                                                                | Read from                                                                                                                                              |
| -------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| anything of it is mounted, swapped to or held open                                                             | sysfs, `/proc/self/mountinfo`, `/proc/swaps`, the open count of each mapping                                                                           |
| an array started on it, or a volume group on it, also has a part on another drive here                         | the array's UUID on every drive and partition, and on the named drive in each RAID member that `wipefs` finds; `pvs --devicesfile ''` over every drive |
| an array on it, running or `inactive`, has its UUID in `/etc/mdadm.conf`                                       | `mdadm --detail`                                                                                                                                       |
| a physical volume on it is in LVM's devices file                                                               | `/etc/lvm/devices/system.devices`, by its PVID, where there is one                                                                                     |
| a volume group on it has a name of the host file, and no drive of the host file has another group of that name | the host file, LVM by UUID                                                                                                                             |

- **Looking takes every drive, changing only the named one.** Asked of one drive, LVM calls a volume on the next one missing. So who belongs to a group is read over all drives, without the devices file. A member counts as absent only when every drive was read, and otherwise the run is refused. Only then `vgchange -an --devices <pv> --select vg_uuid=<uuid>` gets the one device and the UUID.
- **A name alone makes nothing ours.** The UUID tells two groups apart. Shown in a VM. Only a group on the good drive or on another drive of the host file shows that the host's own is elsewhere: one on a second used drive does not.
- **LVM's list has to have every group that runs here,** which the kernel's own id of each volume names. A list without one is no answer.
- **The last row is the case that can't be told:** that group may be the host's own, or the host's own may be on a volume that is still locked. The run names the UUID, and says to start the host's own first or to erase the drive by the procedure.
- **A host that `installimage` installed has no devices file** ([the facts](md-and-the-boot.md#removing-and-adding-a-member)). There a used drive's groups come up at the start, and one can come up in place of the host's own. It is erased when the host's own is seen on another drive. The command then names each group of the host file that isn't active, with [the procedure's step](../../docs/procedures/replace-a-mirrored-drive-by-hand.md#3-the-provider-replaces-the-drive) that starts it by its UUID, and starts none.
- **Active isn't in use,** but mounted is: a used drive's group that was mounted in place of the host's own is refused, and the refusal names the same step.
- **An old copy of one of this host's arrays,** on the old drive put back unwiped, isn't in the running array. It is erased, when the good drive runs that array. When nothing runs it, the run is refused.
- **A member that doesn't say which array it is of,** or a physical volume without its group, may be this host's. The run is refused, and says to erase the drive by hand if the person knows that it isn't. A device that udev has nothing of is refused too, with the command that makes udev read it again.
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
- **Erasing goes from the top down:** volume groups are made inactive, arrays stopped, then each partition's signatures go, and the drive's table last.
- **Each erase is one command under the lock:** it checks as above, and runs `wipefs -a` without `--force`. That fails on what was mounted or started since the check, and the run stops. Shown in a VM.
- **What `wipefs` left is read back,** since its exit code doesn't say. On a partition with a partition table of its own inside it erases nothing and exits 0. That needs `--force`, and is a refusal that names [the procedure's step](../../docs/procedures/replace-a-mirrored-drive-by-hand.md#4-find-the-new-drive).
- **Before each add** the good drive's member of that array is `in_sync`, the slot is free, and the partition is the one with the good member's number.
- **The new table can bring older content to light,** where its partitions start. Step 2 clears it by the same rules, from every partition that isn't a member of an array being filled.
- **GRUB comes before any member.** The copied table brings boot code that hangs without a core image. Written at once, GRUB finds `/boot` on the good drive. Shown in a VM: the host started with the new drive first and no member on it.
- **GRUB is written again when its state isn't reached,** once in a run, and never cleared. If it still differs from the good drive's, the run says so and goes on; the final proof needs the procedure's step for that.
- **Don't reboot from step 2 until the boot arrays are whole.** The run says it before step 2. GRUB and the firmware read a member [without asking whether it is copied](a-member-lost-at-install.md#why-the-install-waits-for-boot).
- **The root is waited for before the volume groups go in.** The kernel picks any array that waits ([md_do_sync](https://github.com/torvalds/linux/blob/v6.12/drivers/md/md.c)): with all added at once it was the volume group, in six VM runs of six.
- **A rerun waits too.** While a boot array or the root is still being copied, the plan has the wait as its step, from the function that the writing run follows. The run then asks whether to go on, says that nothing is erased, and doesn't erase what it didn't show. A volume group still being copied is no step.
- **A wait has no deadline.** The playbook runs in rounds of about 20 seconds, each reading the host again and doing what is next, and the CLI starts the next round while a copy holds up a step. It prints how far the copy is, and Ctrl-C is safe. It stops when either member is lost, is `faulty` or gives no answer, or when md gave the copy up, and names the drive.
- **A new drive that fails during the copy** is taken out as any other: its id goes into the host file, then `--old`.
- **The loader's path is read from the good drive's own boot entry,** and the file must be there. The generic `\EFI\BOOT` doesn't count. No such entry, or two that differ, is a refusal, already at `--old`.
- **A dead entry is deleted only when it is the only one,** loads the same path, and step 5 is reached. Otherwise the run names them and leaves them.

**At the end** the host is read once more. With a step left, the run says which, and to give the same command again, and not that the host may be rebooted. Otherwise it says how far the volume groups are. What stays undone is named too, with the procedure's step, since the full proof will fail on it: a core image that differs, or a dead entry that was left. **It leaves the full proof to the operator:** put the new id in the old one's place in the array's `drives`, run `host pull`, and `host prove mirror` once the copies end. Before the edit it can't pass.

### Places that can't be read

md copies past a place that the good drive can't read, notes it in the `bad_blocks` list of both members, and calls the copy `in_sync`. Shown in a VM.

- **The run reads that list** of the good drive's member in every array, before it asks and after each copy. The kernel shows at most 4,095 bytes of it, and can cut the last line short. At that length only whole lines are counted, and the total is given as "at least" that much.
- **The rest is copied, and nothing is refused.** With any such place the run ends with an error, also when nothing is left to do: the copy is finished but not whole, how much is missing, and in which array, by what is on it.
- **Most show up only during the copy,** since md knows a place only once it has tried it. For an array that is still copying when the run ends, the run says to give the same command again after the copy. `host prove mirror`, which comes then too, prints a `WARNING` for them.
- **The list holds 512 entries for each member.** Beyond that md gives the copy up and the new member never gets `in_sync`. By the kernel's source, an array without such a list gives up at the first place. The run says that the copy can't be finished and that the host has to be installed again.

## The proof

`host prove mirror` stays the one judge of whether a drive can start the host. The CLI asks it before and after `--old`, and before `--new`. The play refuses to write when it isn't told that the proof passed, and what the person was shown. It needs five changes:

- **A judgement of the good drive alone,** for this command: members on the old or the new drive, and a copy onto the new one, are passed over. `--degraded` refuses each of them, so it can't be asked before the first member goes, nor on a rerun of `--new`. It is what `--old` ends with, and asks on UEFI for the loader's file too, so that a loader lost since the first proof still stops the swap.
- **It passes over a volume group on the drive named with `--new`,** and nowhere else. A used drive's group can have started in place of the host's own, and would fail the proof that has to pass before that group is erased. An array on that drive alone is passed over too, which matters once the host file names the new drive. `--old` still fails on such an array: there it would be the last copy. Shown in a VM.
- **It never reads the drive that goes.** Today it does.
- **A core image counts only when all of it was read,** at exactly the length its first sector declares. Today it hashes whatever arrives, even nothing.
- **A limit on the whole answer, held on the operator's machine.** A read that a failing drive never answers can't be stopped on the host. The next run finds the lock held, and says so.

## Two layouts

Hosts that Hetzner's `installimage` made still run. On BIOS they have [another layout](md-and-the-boot.md#what-a-host-that-installimage-installed-has): an array under `/boot/efi`, and the BIOS boot partition as number 4, though it comes first on the drive.

- **An array's role comes from what is mounted or opened on it,** down the chain from `/`, `/boot` and `/boot/efi`. It never comes from a partition's number, an array's name or its metadata version. An array with no role goes last.
- **One function decides which boot loaders the new drive gets:** GRUB when the good drive has a BIOS boot partition, a boot entry when the running kernel was started by UEFI. An array under `/boot/efi` says nothing about it.
- **The BIOS boot partition is found by its type.** The good drive has exactly one on BIOS.
- **On UEFI, `/boot/efi` is an array of metadata 1.0,** which the firmware can read as a plain partition.
- **A layout nobody recorded is refused:** `installimage` on UEFI, known by its `/etc/dracut.conf.d/99-hetzner.conf`. Without that file the layout and the loader are still judged by what is read.

## With a bitmap and without

A write-intent bitmap tells md after an unclean shutdown which parts of an array may differ, so that it copies those alone. A new install's root has one, `installimage` gave one to every array, and a root that our own install made up to 2026-12-29 has none and isn't given one.

- **No step depends on it,** and a new drive is copied in full either way.
- **Only the wait for a resync differs,** before `--old` and on a rerun of `--new`. With a bitmap it is short. Without one it is the whole root: for 40 GiB about five minutes at 150 MB/s (reckoned, not measured).

## What it is made of

- **One pure filter,** `replace_drive_plan`: a reading, the host file and the named drive in; the steps left or the refusals out. No task decides anything.
- **One module,** `replace_drive`: it reads the host, and makes every change under the lock, each after a new reading of the whole host. It takes nothing from the storage role, whose reads touch every drive.
- **One function decides whether a drive may be erased,** `why_not` in `plugins/module_utils/new_drive.py`. The plan asks it before the yes, and the module before each write.
- **Not the storage role's scrub** (`scrub.yml`, `wipe_drive.yml`). It checks in one task and erases in the next, with `--force`.
- **From the procedure:** its commands for the members, GRUB and the boot entry, which ran on BIOS and UEFI. **The table is written with `sfdisk`,** in one call that names only the new drive: the good drive's table as text, with the computed GUIDs. `sgdisk` 1.0.10 can't do every size when the good drive's table has `first-lba: 2048`, as our own install's has, and its last partition runs to the last usable sector: `--load-backup` fails on a drive that is 1 to 2,013 sectors bigger, and `--move-second-header` on one of the same size. Shown in a VM, and on image files.
- **Not the storage role's planner, nor its `mdadm --examine --scan`.** The planner refuses the whole host when a failing drive makes two tools disagree, and the scan reads every drive. Of the old drive only its name and its members' state in sysfs are read. The one exception is LVM's look over every drive, when the old one is still in the host at `--new`: it has a time limit, and a refusal when that ends.

## How it is tested

- **The filter,** on answers recorded from VMs: each refusal, each step's state, and each read empty, failed or cut short. Among them are a core image cut short, a list of unreadable places of 4,095 bytes, cut inside a line and a wiped drive that keeps its id. For the `installimage` layout there is a [whole host](../../tests/scripts/fixtures/storage-plan/README.md) with example ids.
- **The tasks, with stub tools that record each call.** The test follows every target, through its links and partitions, to the drive it is on in that reading. A drive that wasn't named may be read, and is written by nothing but md. Between the yes and a write the link moves to another drive that would pass every check, a read fails, a partition is mounted or a second run comes, and each time the run stops.
- **Used drives, in a VM without a devices file,** laid out as `installimage` does: an old array, an old group started in place of the host's own, two used drives that share a group, and a mounted partition. The first two are erased while the host's own group stays whole, and the others are refused. With a devices file no old group starts ([seen in a VM](md-and-the-boot.md#removing-and-adding-a-member)), and the refusal for a volume in that file only compares its PVID, so the filter's tests show it.
- **Places that can't be read, in a VM:** the good drive's member on a device that gives errors.
- **One swap on BIOS and one on UEFI in a VM,** in the mirror jobs of `install-vm` if they fit:
  - The VM is killed between two steps and during one, and the same command finishes: in the middle of erasing, after GRUB and before the first member, and during the first copy with `/boot` mounted.
  - With the VM off, the good drive is compared with its copy from before, by its own sectors and not the image file's bytes: outside the arrays nothing differs.
  - The host then starts from each drive alone, on copies, with its known data.
- **What no test shows:** real firmware, a drive that answers slowly, and hours of rebuilding.

## What an operator sees

The alert `ArrayDegraded` is how most operators get here. It opens [host-storage.md](https://autark8s.org/docs/latest/troubleshooting/host-storage/), whose section [An array is degraded](../../docs/troubleshooting/host-storage.md#an-array-is-degraded) asks whether the drive failed or the array only lost its member. That section names the command.

- **The steps by hand stay whole,** on a page of their own, as the way on after a refusal.
- **During a replacement** `ArrayDegraded` fires for each array until it is whole. `DriveDisappeared` fires 30 minutes after the old drive is gone, for up to a day, unless the new one takes its kernel name. `DriveSaturated` is silent while anything is copied.

## Two steps

1. **The system mirror of two drives,** on BIOS and UEFI. A used drive as the new one is part of it, also on a host without LVM's devices file. Refused, with the procedure named: a mirror of three, and a drive that is also in a data mirror.
2. **Data mirrors,** arrays of whole drives. They have no table and no boot files, and `host prove mirror` doesn't judge them, so they need a proof of their own first.
