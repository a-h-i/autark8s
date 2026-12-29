Status: draft

# `host replace-drive`, step one: scenarios

For [#1821](https://github.com/a-h-i/autark8s/issues/1821), from [the design](../../../mirrored-drives/replace-drive.md). A host keeps its system on a mirror of two drives, one fails, and an operator puts another in its place.

```text
autark8s host replace-drive <host>                        says what it sees
autark8s host replace-drive <host> --old <id> [--apply]   takes the failed drive out
autark8s host replace-drive <host> --new <id> [--apply]   fills the new one
```

- **The good drive** has the copy that is left, **the old drive** is the failed one, and **the new drive** takes its place.
- **★ marks the critical scenarios:** a fault there destroys the last good copy, or sends the good drive away. They are 4, 5, 7, 8, 9, 10 and 11, to be read one by one.
- **Each holds on BIOS and on UEFI,** and on BIOS also for a host that Hetzner's `installimage` made. "Refused" means that nothing was written, or nothing more once a run had begun, and that the reason is printed.
- **(open n)** is a line the design doesn't settle. It is written as recommended under [Open](#open-for-your-decision).

## Scenarios

**1. Looking tells me where I stand**

- **Given** a mirrored host with a failed drive, at any point of the replacement
- **When** I run the command with no flag
- **Then** I see each drive by id, model, serial and size, what each still holds of the mirror, and the next command with the ids filled in
- **And** it never tells me to have a drive swapped, and never calls a drive healthy
- **And** when a drive may only have dropped out of the mirror, it gives both readings: the drive failed, or it can be added back

**2. Nothing is written until I agree**

- **Given** a failed drive to take out, or a used drive to fill
- **When** I run `--old` or `--new` without `--apply`, and don't say yes in a terminal
- **Then** I see the drive and every step, and for a used drive everything that would be erased, by name and size
- **And** the host and all its drives are as they were

**3. Take the failed drive out**

- **Given** a drive that failed, still in the host or already gone, and a good drive with a whole copy of everything
- **When** I run `--old <the failed drive> --apply`
- **Then** the host runs on from the good drive alone, with its VMs and data untouched
- **And** only at the end, once the good drive is shown to be able to start the host, I get the serial of the drive to have swapped

**4. ★ The good drive can't start the host**

- **Given** a failed drive, and a good drive with all the data but no working boot loader or, on UEFI, no boot entry
- **When** I run `--old <the failed drive> --apply`
- **Then** it is refused before anything is taken out, and names what the good drive lacks and the step that repairs it (open 6)
- **And** if that only shows after the drive was taken out, it says not to have the drive swapped, and why

**5. ★ The drive I want to take out has the only good copy**

- **Given** a mirror where one drive has the only good copy of something: I named the wrong drive, each drive has the only copy of a different part, or the two are still being compared after a power cut
- **When** I run `--old` for that drive with `--apply`
- **Then** it is refused, and says what only that drive has, or how far the comparison is
- **And** when each drive has the only copy of something, no flag says so too, and that neither may be swapped (open 5)

**6. Fill a new drive**

- **Given** the failed drive is out, by `--old` or because the provider has already swapped it, and an empty drive at least as big is in its place
- **When** I run `--new <the new drive> --apply`
- **Then** the new drive gets a full copy, and the host can start from it alone
- **And** the VMs run on meanwhile, and before it begins I am told until when I must not reboot
- **And** the large volumes may still be copying when it ends: it says how far they are

**7. ★ Fill a used drive**

- **Given** a new drive with another host's partitions, mirrors and volumes, some of which came up by themselves. One of its volume groups has the same name as one of mine and may have started in its place
- **When** I run `--new <that drive> --apply`
- **Then** what the used drive held is erased, the drive is filled as an empty one is, and my own volumes keep every byte
- **And** if a volume group of mine did not start because of it, it is named at the end, and I start it (open 2)

**8. ★ The wrong drive named to be filled**

- **Given** the failed drive is out
- **When** I run `--new --apply` for a drive that isn't the replacement
- **Then** it is refused, and the good drive and the named one keep every byte

  | The drive I name                                                                             | What it says                            |
  | -------------------------------------------------------------------------------------------- | --------------------------------------- |
  | the good drive, by any of its names                                                          | it holds the host's system              |
  | one the host uses for something else, or that has something mounted or open                  | what uses it                            |
  | one that shares a mirror or a volume group with another drive in the host                    | which drive                             |
  | one with the only volume group here that has a name of the host file                         | that this may be the host's own         |
  | a second new drive, when another is already being filled                                     | which drive that is                     |
  | the failed drive, not taken out yet                                                          | to run `--old` first                    |
  | one that is smaller, or has sectors of another size                                          | both sizes                              |
  | one whose name leads to another drive, or that came into use, between the look and the write | what changed, and where the run stopped |

**9. ★ What it can't judge, it refuses**

- **Given** a host that doesn't answer clearly: a question that gets nothing, an error, nonsense, or no answer in time, or a tool that is missing
- **When** I run `--old` or `--new` with `--apply`
- **Then** it stops before the next write and says what it couldn't read. It never takes "no answer" for "nothing there"
- **And** the same holds for a host this step doesn't cover: a mirror of three drives, a drive that is also in a data mirror, or `installimage` on UEFI. There it names the manual procedure

**10. ★ The same command finishes an interrupted run**

- **Given** `--old` or `--new` was cut off at any point: Ctrl-C, a lost connection, or the host losing power
- **When** the host is up and I run the same command again
- **Then** it goes on from the first thing not done, and ends as an uninterrupted run does
- **And** what was already copied is neither erased nor started again, and the good drive never loses anything
- **And** when a power cut makes the two drives compare themselves first, it waits for that, and says so (open 4)

**11. ★ A drive fails during the copy**

- **Given** `--new` is copying
- **When** the new drive drops out, or the good drive has places that can't be read
- **Then** the run ends with an error that names the drive, and never says that the copy is whole
- **And** for places that can't be read, it says which part of the host they are in (open 1)

**12. A second run when all is done**

- **Given** the new drive is filled, before or after I put its id in the host file
- **When** I run the same `--new --apply` again
- **Then** nothing is written, and it ends well with what is left for me: the host file, then `host prove mirror` (open 7)
- **And** once the copies have ended and the host file names the new drive, `host prove mirror` prints `PASS`

## Where each is proven

**VM:** a real swap on a mirrored host. **Stub:** stand-in tools that record each call. "Ran" means that I ran the proof by hand, since the command doesn't exist: the state can be made and looked at.

| #    | Proven by                                                                                                          | Can it be run?                                                                                                                                                |
| ---- | ------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1    | Stub, on recorded answers; the VM swap looks at each stage                                                         | Yes. The VM runs give the answers to record                                                                                                                   |
| 2    | Stub: no call that writes. VM: the drives' layout before and after                                                 | Yes                                                                                                                                                           |
| 3    | VM, BIOS and UEFI: once with the drive there, once with it gone                                                    | Ran with the drive there, on both. The last trial ran it with the drive gone                                                                                  |
| 4 ★  | VM, UEFI: the good drive's boot entry deleted. Stub for BIOS                                                       | Ran on UEFI: `host prove mirror` fails and names the drive. It can only be asked that after the drive is out; asking before needs the change the design lists |
| 5 ★  | Stub: each case. VM: the comparison after a power cut                                                              | Ran for the power cut                                                                                                                                         |
| 6    | VM, BIOS and UEFI: then a start from each drive alone, with known data                                             | Ran on `installimage`'s layout, with a used drive. The last trial ran an empty one, on both                                                                   |
| 7 ★  | VM, BIOS, `installimage`'s layout, beside the host's own group                                                     | Ran: the used drive's `vms` started in place of the host's                                                                                                    |
| 8 ★  | Stub: each row, no write to a drive not named. VM: the open and shared drives, and the good drive's bytes compared | Ran for the bytes, and for a partition mounted just before the erase: refused, its file system whole                                                          |
| 9 ★  | Stub: each read empty, failed, garbled or late, before each write                                                  | Yes. The time limit and the lock can be tried only once they are built                                                                                        |
| 10 ★ | VM: killed between two steps and during a copy. Stub: stopped after each write                                     | Ran: killed after the boot loader and in the root's copy, then finished with the data whole                                                                   |
| 11 ★ | VM: a source with unreadable sectors. Stub: a member that drops out                                                | Ran on a small mirror in the VM, not in a whole swap                                                                                                          |
| 12   | VM: the end of each swap                                                                                           | Ran for the last line: `PASS` on `installimage`'s layout                                                                                                      |

**Only a live run shows:** real firmware choosing the new drive, a drive that answers slowly, and hours of copying. The first real replacement is that run, and nobody can order a failing drive. No scenario waits for it.

**Gaps in what exists:**

- **`tests/host-vm` can't swap a drive,** cut the power, or make a host with `installimage`'s layout. The build adds all three. The mirror jobs took 20 minutes (BIOS) and 35 (UEFI) of their 60, so there is room.
- **`installimage` itself runs in no VM.** The layout was made by converting one of our own installs: the same partitions, bitmaps, no list of LVM devices. What else `installimage` leaves is not in it.
- **The saved scripts of the last trial are half stale.** They work only from a checkout's `.cache/drive-swap/`. The part that follows the procedure page stops at its first line, since the page has 24 code blocks now and it expects 18.

## Not covered, on purpose

- **Data mirrors:** step two.
- **A reboot while `/boot` is being copied.** It is the one interruption after which the host may not come back by itself: a BIOS host can stop at `grub rescue>` until someone picks the good drive. It lasts seconds, the good copy is safe, and scenario 6 warns of it.
- **Naming the healthy drive when both look whole.** Nothing on the host tells which one the operator means. The serial and model are shown before the yes.
- **Data on a used drive that no tool recognises:** the list can't show it, and says so.
- **A failing drive under a whole swap, two runs at once in a VM, and a cut at every write in a VM:** the design leaves them out, and the stub tests hold the rule.
- **What `host prove mirror`, `host pull` and `host unlock` do already.**

## Open, for your decision

Each is written above as recommended. **1, 2 and 3 are faults I saw in a VM, and I would not build before they are settled.**

1. **The mirror calls a copy whole when part of it is lost.** The good drive had 8 sectors that couldn't be read. The copy ended with both drives in sync and nothing missing by any sign the design looks at, and the data in that place could be read from neither. `host prove mirror` doesn't look at it either.
   - **Recommended:** read the list of bad places that the mirror keeps for each drive. `--old` refuses when the good drive has any, and `--new` ends with an error when there are any after a copy. It costs one small read for each part.
   - **Not recommended:** reading the whole good drive before `--old`. It takes hours on large disks. The page can say how to do it by hand while the old drive still answers, since the mirror can then repair such a place from it.
2. **A used drive can block its own erase.** `--new` writes only after the proof of the good drive has passed. With the used drive's volume group started in place of the host's, `host prove mirror --degraded` failed: `the volume group vms sits on md125, which is not an array of the system drives`. On the six real hosts this is the case the design wants to cure.
   - **Recommended:** the judgement of the good drive passes over a group that sits on the drive named with `--new`, and nowhere else.
3. **If the provider pulls the wrong drive after `--old`, the host starts from the old one.** It came up as `running`, without what was written since the drive was taken out, and `host prove mirror --degraded` said `PASS` with the good drive named as the one that is gone. So `--old` for the good drive would probably be taken too, and a new drive filled from the old data (not tried). No scenario above covers this, because the design has no answer.
   - **Recommended:** `--old` ends by removing the mirror's mark from the old drive, where it still answers. The host then shouldn't start from it (not tried), and the provider puts the right drive back. This also stops the old drive from rejoining at a restart, as one part of it did in two trials of two.
   - **The cost:** one more write, to a failing drive, with a time limit. And the old drive is no longer a spare copy that starts by itself, if the good drive dies before the new one is filled. If you want that spare, the smaller version is a warning beside the serial.
4. **A power cut late in `--new`.** On a host whose root has no bitmap, the two drives compare the whole root afterwards. Read strictly, the design refuses `--new` until that ends.
   - **Recommended:** wait for it, as for a copy. Both drives have the data by then, so nothing is at risk.
5. **Each drive has the only copy of something.** `--old` refuses either drive, and the table for no flag has no row for it.
   - **Recommended:** the row says so, names the parts, and points to adding the lost ones back.
6. **What the refusal in scenario 4 tells me to do.** The design names no way on.
   - **Recommended:** it names the procedure's boot loader step, run on the good drive. The procedure says that this use of the step is untested, so the build tries it once.
7. **A second run when all is done.** The design doesn't say how it ends.
   - **Recommended:** success, "nothing left to do", and what is left for the operator.
8. **A drive that this command filled once and that fails later.** `--new` knows its own work by the marks it left on the drive, so it could take that drive for an interrupted run. This is from reading the design, not tried.
   - **Recommended:** a failed member on the named drive is a refusal that names `--old`.

## At acceptance

A BIOS swap on `installimage`'s layout with a used drive, cut off once in the middle: its output, the good drive's bytes compared, and a start from the new drive alone. Then the same on UEFI with an empty drive.
