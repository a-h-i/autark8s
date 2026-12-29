Status: draft

# `host replace-drive`, step one: scenarios

For [#1821](https://github.com/a-h-i/autark8s/issues/1821), from [the design](../../../mirrored-drives/replace-drive.md). A server keeps its system on two drives, each a copy of the other. One fails, and an operator has it replaced.

```text
autark8s host replace-drive <host>                        shows where things stand
autark8s host replace-drive <host> --old <id> [--apply]   takes the failed drive out of use
autark8s host replace-drive <host> --new <id> [--apply]   copies everything to the new drive
```

In the examples, drive `S1` works, `S2` has failed and `S3` is the new one. In the commands each stands for the drive's full id.

- **What the command promises:** it never destroys the copy that still works, neither by its own mistake nor by a slip of mine. It doesn't bring back data that is already gone. A server can be replaced: the apps on it have replicas and backups.
- **It refuses only when there is something better to do first,** and says what.
- **★ marks the critical scenarios,** to be read one by one: 3, 4, 6, 7, 8 and 9. A fault there erases the working drive or sends it away.
- **Each holds on BIOS and on UEFI,** and on BIOS also for a server that Hetzner's `installimage` installed.

## Scenarios

**1. I look first, and nothing changes**

- **Given** `S2` has failed
- **When** I run the command with no flag, or with `--old` or `--new` but without `--apply` and without saying yes
- **Then** I see each drive with its serial and size, what would be done, and the next command to run. For a used `S3` I see what would be erased
- **And** nothing on the server has changed

**2. I take the failed drive out of use**

- **Given** `S2` has failed. It may still be in the server, or already be gone
- **When** I run `--old S2 --apply`
- **Then** the server and its VMs run on from `S1`
- **And** the last lines tell me which serial to have swapped, `S2`, and which must stay, `S1`

**3. ★ The working drive has the data, but the server couldn't boot from it**

- **Given** `S2` has failed. `S1` has all the data, but its boot loader is missing. The server still runs, because it started before that mattered
- **When** I run `--old S2 --apply`
- **Then** it is refused, and nothing has changed. It says that the server would not come up again after the swap, for which it is switched off, and which step puts the boot loader on `S1`
- **And** once I have done that step, the same command goes through

**4. ★ I name the wrong drive to take out**

- **Given** `S2` has failed, and I mix up the serials
- **When** I run `--old S1 --apply`
- **Then** it is refused, and nothing has changed. It says that `S1` is the drive the server runs on, and that `S2` is the one with parts missing
- **And** right after a crash, while the server still compares its two drives, `--old` is refused for either. It says how far that is, and to run it again when it has ended

**5. I fill the new drive**

- **Given** `S2` is gone and an empty `S3`, at least as big, is in its place. It doesn't matter whether I ran `--old` or the provider had swapped the drive already
- **When** I run `--new S3 --apply`
- **Then** it tells me that it copies from `S1` to `S3`, and not to reboot until it says so
- **And** the VMs run on meanwhile
- **And** when all is copied, the server can start from `S3` alone, and `host prove mirror` prints `PASS` once the host file names `S3`. Large volumes may take hours more, and it says how far they are

**6. ★ The new drive is a used one**

- **Given** the provider put in an `S3` that still has another customer's system. That system has a volume group called `vms`, as mine has, and after the swap the server started theirs in place of mine
- **When** I run `--new S3 --apply`
- **Then** everything on `S3` is erased, and it is filled as an empty drive is
- **And** nothing in my own `vms` has changed. It tells me that mine is not started, and how to start it

**7. ★ I name the wrong drive to fill**

- **Given** `S2` is out
- **When** I run `--new --apply` with a drive that isn't the replacement
- **Then** it is refused, and every byte on that drive and on `S1` is as it was

  | I name                                                              | It tells me to                                         |
  | ------------------------------------------------------------------- | ------------------------------------------------------ |
  | `S1`, by any of its names                                           | name the new drive: this one holds the system          |
  | a data drive, or one with something mounted                         | look at what uses it, which it names                   |
  | `S2`, still in use                                                  | run `--old S2` first                                   |
  | another drive while `S3` is being filled                            | go on with `S3`                                        |
  | a drive that shares a volume group with another drive in the server | look at both, which it names                           |
  | a drive whose `vms` is the only `vms` it can find: it may be mine   | start my own first, or erase this one by the procedure |
  | a drive that is too small                                           | ask for one at least as big                            |

- **And** if the drive comes into use, or its name moves to another drive, between the check and the erase, nothing is erased

**8. ★ The server gives no clear answer**

- **Given** a question to the server fails, comes back empty or makes no sense. For example, the list of what is mounted comes back empty
- **When** I run `--old` or `--new` with `--apply`
- **Then** it stops before it writes anything more, and names what it couldn't read. It never takes an empty answer for "nothing is there"
- **And** when `S2` is so broken that it never answers, it says to switch the server off, have `S2` taken out, and run the same command again

**9. ★ The run is cut off, and I run it again**

- **Given** `--old` or `--new` was cut off: I pressed Ctrl-C, the connection dropped, or the server lost power in the middle of the copy
- **When** the server is up and I run the same command again
- **Then** it goes on where it was, and ends as if nothing had happened. What was copied is not erased
- **And** when nothing is left to do, it says so, changes nothing and succeeds

**10. Parts of the working drive can't be read**

- **Given** `S2` is gone, and `S1` has a few places that can't be read any more. That data is lost
- **When** I run `--new S3 --apply`
- **Then** everything else is copied. It ends with an error: the copy is finished but not whole, with how much is missing and in which part, such as `vms`
- **And** what is already known to be unreadable is listed before I say yes, also at `--old`. Neither is refused for it: what to restore is for me and the apps to decide

## No way out

What the command says, and what is left. It builds no rescue for any of these.

| What happened                                                                                   | It says                                      | What is left                                                                                                                                                        |
| ----------------------------------------------------------------------------------------------- | -------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The boot loader can't be put on `S1` (3)                                                        | the refusal of scenario 3, again             | The server runs until its next reboot. Move the apps, install again                                                                                                 |
| Neither drive is whole: `S1` has the only `/boot`, `S2` the only `vms` (4)                      | which part is only where. `--old` is refused | If both drives still work, [add the parts back](../../../../docs/troubleshooting/host-storage.md#an-array-is-degraded). If not, install again, and the apps restore |
| `S1` never answers, or dies during the copy (8, 10)                                             | that the copy can't be finished              | Install again, and the apps restore                                                                                                                                 |
| `S1` has so many unreadable places that the copy itself gives up, at about 500 in one part (10) | the same                                     | The same                                                                                                                                                            |

**`S3` fails during the copy** has a way out that needs nothing new: the run ends and names it. Put its id in the host file, take it out with `--old S3`, and fill another. This is read from the design, not tried.

## Out of scope

- **Data mirrors:** step two.
- **A mirror of three drives, a drive that is also in a data mirror, and `installimage` on UEFI:** refused, with the manual procedure named.
- **The provider pulls `S1` in place of `S2`.** The server can then start from `S2` with old data, and nothing on it shows that. Scenario 2 names the drive that must stay, and scenario 5 the one it copies from. When that is `S2`, switch off and have `S1` put back.
- **A power cut in the seconds while `/boot` is copied.** The server may need someone to pick `S1` in the boot menu. `S1` is unharmed.
- **Which drive is the bad one when both look whole,** and data on a used drive that no tool recognises. The command shows what it can, and I decide.
- **What an app lost.** The command names the part of the server, not the files.

## What the design has to change

The design page is approved and not changed here. Scenarios 2, 5, 6, 9 and 10 need this first:

1. **A used drive must not block its own erase (6).** With the other `vms` started, `host prove mirror` fails, and the design writes nothing until it passes. The judgement of `S1` has to pass over what sits on the drive named with `--new`.
2. **The unreadable places have to be read (10).** The mirror records them and still calls both drives whole. The command reads that list before it asks, and after each copy.
3. **`--new` waits when the server compares its drives after a power cut (9).** Read strictly, the design refuses. Nothing is at risk while it waits.
4. **The words:** which drive stays, which one it copies from, and that a run with nothing left to do succeeds.

## How each is proven

**VM:** a real swap on a mirrored server. **Stub:** stand-in tools that record each call. **Tried:** the command doesn't exist yet, so I made the state by hand and looked at what the tools do.

| #   | Proven by                                                          | Tried                                                                                                                       |
| --- | ------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------- |
| 1   | Stub: no call writes. VM: the drives' layout before and after      | no, but it needs nothing new                                                                                                |
| 2   | VM, BIOS and UEFI: `S2` there, and gone                            | yes                                                                                                                         |
| 3 ★ | VM, UEFI: the boot entry deleted. Stub for BIOS                    | that `host prove mirror` sees it: yes. The repair on the working drive: no                                                  |
| 4 ★ | Stub: each case. VM: after a power cut                             | the power cut: yes                                                                                                          |
| 5   | VM, BIOS and UEFI: then a start from each drive alone              | yes, the start from the new drive                                                                                           |
| 6 ★ | VM, BIOS, `installimage`'s layout                                  | yes                                                                                                                         |
| 7 ★ | Stub: each row. VM: the working drive's bytes before and after     | the bytes, and a drive that comes into use before the erase: yes                                                            |
| 8 ★ | Stub: each question, unanswered in each way                        | a drive that never answers: yes, on a small mirror. It can be marked as failed, and taking it out hangs while a write waits |
| 9 ★ | VM: power cut between two steps and during a copy. Stub: each step | yes                                                                                                                         |
| 10  | VM: a drive with unreadable places                                 | yes, on a small mirror: with 2 such places the rest was copied, and with 700 the copy gave up                               |

- **Only a real server shows** its firmware, a drive that answers slowly, and hours of copying. The first real replacement is that run, and no scenario waits for it.
- **The build adds to `tests/host-vm`:** swapping a drive, cutting the power, and `installimage`'s layout. None is there today. The mirror jobs took 20 and 35 of their 60 minutes.
- **`installimage` itself runs in no VM.** Its layout was made by converting one of our own installs.

## At acceptance

On BIOS with `installimage`'s layout: a swap with a used drive, cut off once in the middle, then a start from the new drive alone. On UEFI: the same with an empty drive.
