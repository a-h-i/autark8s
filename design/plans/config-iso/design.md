# Design

Status: draft

The problem is in [#1171](https://github.com/a-h-i/autark8s/issues/1171). Why it is built this way is in [decisions.md](decisions.md), and what was run in [findings.md](findings.md).

## Goals

- After a sync, each VM's config ISO holds the config the project states now.
- Any install after that uses it: a new system disk, or a `talosctl reset` that wipes STATE.
- A config change does not restart a VM, and the plan after it is empty.
- A sync that stopped can be run again, with the same config or another, and ends with the right VM.

## The change

It is in `tofu/modules/talos-vm`:

1. **The provider makes the ISO's volume empty.** `libvirt_volume.config_iso` gets a fixed `capacity` of 512 KiB and no `create`. A config change never replaces it.
2. **One step builds the ISO and writes it into that volume.** `terraform_data.config_iso` is replaced when the config's hash or the volume's ID changes. Its script runs `build-iso.sh`, pipes the ISO to `virsh vol-upload` on the host, reads the same number of bytes back and compares the sha256. A mismatch fails the apply.
3. **The domain waits for that step** (`depends_on`), so a VM never starts before its ISO is written.

**Where `virsh` runs** follows the host file's `libvirt_uri`: over ssh for `qemu+ssh://…`, directly for `qemu:///system`. The topology module's `hosts` output has the URI already, and `cluster-host` hands it on. A project's own files do not change.

**Why no restart is needed:** `vol-upload` writes into the file that QEMU holds open. A replaced volume is a new file, which a running VM does not see.

## A sync that stopped

The module repairs it, in the one plan. `cluster sync` needs no code for it. Each row was [run](findings.md#a-sync-that-stopped) with the config changed before the retry:

| What stopped the sync                                | The next sync                                              |
| ---------------------------------------------------- | ---------------------------------------------------------- |
| The ISO was written and the VM's first start failed  | writes the current ISO, then makes the VM                  |
| Writing the ISO failed, and the build folder is gone | builds and writes it again: OpenTofu marks the step failed |
| The volume is gone from the host                     | makes the volume and writes the ISO                        |

The first row is the blocker of [the second review](https://github.com/a-h-i/autark8s/pull/1181#issuecomment-8018696419).

## An adopter who upgrades

- **The first sync writes each VM's ISO once,** also when no config changed. This repairs every ISO that is old today.
- **Its plan shows, per VM,** `terraform_data.config_iso` replaced and `terraform_data.system_disk` destroyed: 1 to add and 2 to destroy. No VM restarts, and no volume or domain is in the plan.
- **After that, each config change** shows 1 to add and 1 to destroy per VM it changes, next to the node's own change.
- **A sync that had stopped before the upgrade** is repaired by the first one after it.
- **Nothing to install and nothing to edit:** the workstation has `ssh` already, and the host has `virsh`.

## The iteration

### 1. The config ISO follows every config change

- **Outcome:** a node that installs again, for any reason, comes up on the config of the last sync, and a stopped sync can be run again.
- **Holds:** the change above; the module's README; the pages that say what a sync plans (see Watch); a `Changed` note, area `cluster`, that names the entries of the first sync.
- **Tests,** only for what our script computes, with stub `ssh` and `virsh`:
  - each form of `libvirt_uri` reaches the right command: local, and over ssh with user, port, `keyfile` and `knownhosts`;
  - a volume that holds other bytes than were sent fails, with a message that names the volume.
- **Proven live on `barn`,** by one control plane VM. Four results count:
  1. **The upgrade:** installed with the module from `main`, then moved to the new one. The plan is the one above, and the VM has not restarted.
  2. **A config change:** v2 is written, the check passes under the running VM, the domain ID is the same and the next plan is empty.
  3. **A reset:** after `talosctl reset` of STATE the node comes back on v2.
  4. **A new system disk:** v3 and another `storage_pool` in one sync. The node installs v3.
- **Proven live over ssh** by `tests/e2e/run cluster`, if the maintainer agrees ([question 1](questions.md)). `barn` runs no ssh server, so its VM goes the local way and never runs the pipe.
- **Watch:**
  - The provider reads `keyfile` and `knownhosts` from the URI, and `ssh` reads no such URI: the script has to turn them into `ssh` options. The end-to-end tests set both.
  - `vol-upload` does not shorten the volume, so the check reads only as many bytes as were sent.
  - `create` and `capacity` stay under `ignore_changes`: a volume from today's module has a `create`, and its own size.
  - macOS has no `sha256sum`, and its `stat` takes other options.
  - The ISO goes in through standard input only. Neither the config nor a path to it is an argument on the host.
  - Pages that list what a sync plans, or tell an adopter when to answer no, have to name the new entry: the control plane runbooks in `docs/runbooks/`, `docs/contributing/dev-platform-tests.md` and the stages in `tests/e2e/`.
  - [The scenarios for replacing a lost control plane](../control-plane-move/iterations/replace-by-sync.md) count six actions that a reader may accept. Without `terraform_data.system_disk` there are five, and the first sync after the upgrade also writes the ISO of every other node. Whichever of the two is built second brings them in line.

## What each run covers

Three things have not been run with a real node ([findings](findings.md#not-run)):

| Not run yet                                    | Covered by                                              |
| ---------------------------------------------- | ------------------------------------------------------- |
| A new system disk; so far STATE was wiped only | the run on `barn`, result 4                             |
| The checksum with a running VM                 | the run on `barn`, results 2 and 3                      |
| An AlmaLinux host set up by our playbook       | not by `barn`; by `tests/e2e/run cluster`, if it is run |

## What falls away, and what remains

**Of the earlier plan, these are gone:**

- **The upload that follows the build:** the volume is not replaced any more.
- **The build folder named after the config's hash.** It let a retried sync find its own file and no older one. Build and write are now one step, so no retry reads a file that another sync left.
- **The iteration in `cluster sync`** that read the state and passed `-replace`. What it was for remains, and the module does it: see [A sync that stopped](#a-sync-that-stopped).

**These cases remain:**

- **A connection that breaks while the ISO is written** fails the apply and can leave a broken ISO until the next sync. A node that installs in between waits, and comes up in the same boot once the ISO is whole ([run](findings.md#a-transfer-that-breaks-off)). [Question 2](questions.md) is about this.
- **A volume deleted on the host under a running VM:** the next sync makes it again, but the VM holds the deleted file until the ISO is ejected and inserted (run), or the VM is stopped and started (by reading). A reset before that brings back the old config. After an `rm` instead of `virsh vol-delete`, the plan fails until `virsh pool-refresh images` on the host.
- **A volume on the host that is not in the state:** each sync fails and says that the volume exists. The way out is to delete it on the host. Making the volume no longer uploads anything, so a cut transfer can't cause this any more.
- **A config that keeps the sync from reaching the node:** a corrected one does not reach the running node either. Its ISO is right, so a reset or a new disk is enough.

The module's README gets these in "Known gaps". That a plan does not show a node's own drift is [#1180](https://github.com/a-h-i/autark8s/issues/1180).

## Calls made without the maintainer

1. One iteration in place of two, since the module alone repairs a stopped sync.
2. The volume is made empty by the provider. Today it needs a built file, which is how a retry could miss it.
3. 512 KiB: the script takes a config of at most 128 KiB (Linux's limit for one environment variable), and the ISO adds about 370 KiB.
4. `terraform_data.system_disk` goes. It only told the build that the disk was new, and the ISO is now right before that.

## Left to the builder

Whether the write is a script of its own or part of `build-iso.sh`, and whether the run on `barn` becomes a script that can run again.
