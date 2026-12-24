# Design

Status: draft

The problem is in [#1171](https://github.com/a-h-i/autark8s/issues/1171). Why it is built this way is in [decisions.md](decisions.md), and what was run in [findings.md](findings.md).

## Goals

- A VM that a sync gives a new system disk boots from an ISO with the config of that sync.
- A sync never uploads an ISO that was built from another config.
- A sync that stopped before a VM was made can be run again, and the VM gets the config of the second sync.
- A changed machine config, or a wiped build folder, still plans nothing for a VM and its ISO.

## The change

Two parts are in `tofu/modules/talos-vm/iso.tf`, and one is in `cluster sync`:

1. **The upload follows the build.** `libvirt_volume.config_iso` gets `replace_triggered_by = [terraform_data.config_iso]`. The build already follows the system disk, so a new disk now brings a new ISO all the way to the host.
2. **An ISO's folder is named after its config.** The build writes to `<build_dir>/<vm>/<sha256 of the machine config>/config.iso`, and the upload reads from there. An upload finds the ISO of the config it was planned with, or none. `build-iso.sh` does not change.
3. **Sync builds the ISO again for a VM it did not finish.** Before its plan, sync reads the state. For each VM whose build is in the state while its ISO volume or its domain is not, it gives the plan `-replace` on that build. There is one plan, as today. [Question 1](questions.md) is about this part.

**What the first two parts do** to an upload without a build, where today it takes whatever file is there:

| The build folder                          | Today                                | Then                               |
| ----------------------------------------- | ------------------------------------ | ---------------------------------- |
| Still holds the ISO of the current config | uploads it                           | uploads it                         |
| Holds an ISO of an older config           | uploads the old one, reports success | fails: `no such file or directory` |
| Was wiped                                 | fails: `no such file or directory`   | the same                           |

**Why the third part is needed:**

- With the first two alone, a stopped sync can be run again only while the folder is there and the config is the same.
- They do nothing for a VM whose ISO was uploaded and whose start then failed, on a missing bridge for one. The provider keeps no domain in the state then, and nothing is new for the next sync but the domain. If the config was changed in between, the VM boots from the old ISO ([run](findings.md#a-vm-whose-first-start-failed)). `talos_machine` then applies the new config, but only if it reaches the node, and the old config may be what keeps it from that.

No VM runs from the ISO in either case, so making it again restarts nothing. In a cluster that is whole, sync finds no such VM.

## An adopter who upgrades

- **A sync after the upgrade changes nothing:** no VM restarts and no ISO is made again. Run with the real provider ([findings](findings.md#the-upgrade)).
- **An ISO that is old today stays old** until its VM gets a new disk. It is then made again in the same sync.
- **When a system disk is replaced,** sync's list of replaced volumes also names the VM's config ISO. The list has a text for it already (`cli/internal/tofu/volumes.go`).
- **A sync that had stopped before the upload** does not find its file after the upgrade, since the folder has another name. The third part repairs it.
- **There is nothing else to do,** and each iteration has its `Fixed` note.

## Iterations

Each is one pull request, in this order. The second needs the first: without it, a build made again does not replace an ISO that is already on the host. The first works alone.

### 1. A new system disk gets a new ISO

- **Outcome:** a VM whose system disk a sync makes again comes up on the config the project states now, and an ISO of an older config is never uploaded.
- **Holds:** the first two parts, the module's README and a `Fixed` note, area `cluster`.
- **Shown by a module test with the mocked provider,** three applies in one file ([tried](findings.md#the-module-test)): the VM is made; a changed config leaves the ISO's volume alone; a new system disk uploads the file that was built from the current config. Today's module fails it, and so does the module with the second part only.
- **Proven live by one run** ([question 2](questions.md)): one control plane VM from the module on `barn`, set up as in the spike on #1171. Two results count:
  1. **The upgrade:** install v1 with the module from `main`, then change to the new one. The plan is empty and the VM has not restarted.
  2. **The fix:** apply v2, then change only `storage_pool`. The node runs v2 after its install. The spike saw v1 there.
- **Watch:**
  - The test applies, so it runs `build-iso.sh`, which needs `xorriso`. CI's `check` job has none, and `tofu test` can't skip. So a script test runs it, from a folder that the `tofu-test` check does not read, with a stub `xorriso`: what the ISO holds is not its subject.
  - The mocked provider gives both system disks one ID, so the test has to set another for the second (`override_resource`).
  - The README's "A rebuilt VM gets a fresh ISO" becomes true. "Known gaps" gains the cases under [What stays possible](#what-stays-possible).

### 2. A sync that stopped can be run again

- **Outcome:** `autark8s cluster sync <cluster>` finishes what a stopped or failed one began, with the config the project states now.
- **Holds:** the third part; the module's README, whose way out by hand then concerns only `cluster tofu <cluster> -- apply` and a volume deleted on the host; a `Fixed` note, area `cli`.
- **Shown by a unit test of the function that picks the builds,** in `cli/internal/tofu`, on a state taken from a real `tofu state pull` with its values replaced:
  - a VM without its ISO volume and a VM without its domain are each picked;
  - a whole VM, and one whose build is not in the state, are not.
- **And by one test of sync,** that it plans once, with a `-replace` for each build that was picked.
- **`Proven live: no`:** what is new is which addresses our code picks from the state, and the first test runs that code for real. What OpenTofu and the provider do with a `-replace` was run on the real provider for this plan ([run](findings.md#a-vm-whose-first-start-failed)).
- **Watch:**
  - OpenTofu ignores a `-replace` address that does not exist and says nothing, so the first test compares whole addresses, with the host's and the VM's module. The stub `tofu` has to record the arguments of `plan`, which it does not today.
  - The state holds secrets. `Held` in `cli/internal/tofu/state.go` lets only addresses and IDs out, and this read has to do the same.

## What stays possible

- **`talosctl reset` that wipes STATE:** the node reads the ISO of its last install and can stay on that config. No sync gave it a new disk, so nothing here sees it. [Question 3](questions.md) is about this. That a plan does not show it is [#1180](https://github.com/a-h-i/autark8s/issues/1180).
- **A system disk deleted on the host under a running VM:** the sync makes the disk and the ISO again but does not restart the VM. If the config changes before the VM is next started, it installs the config of that sync. A VM that is off is started by the same sync and is right.
- **An ISO volume deleted on the host, or a plan by hand:** the state still has the volume when sync reads it, so nothing is repaired. The upload uses the ISO of the current config if the folder still has it, and otherwise fails. The way out is in the module's README: one `cluster tofu <cluster> -- apply` with a `-replace` for each such VM. It applies everything that is pending, without sync's list of deleted volumes and its refusal to delete DNS.
- **A VM that started on a wrong config:** when that config keeps `talos_machine` from reaching the node, a corrected one does not reach it either. The VM and its disk are whole, so sync makes no new ISO. With iteration 1, a new system disk is the way out, and it brings the ISO.
- **A volume left on the host and not in the state:** each retry then fails, and says that the volume exists. A sync killed during the upload (about 400 KB) can leave one, and so can a lost connection: the provider deletes the volume after a failed upload, but only if libvirt still answers (by reading, `volume_resource.go:326-353`, v0.9.9). The way out is to delete that volume on the host and sync again. The README says so, and nothing is built for it.

## Calls made without the maintainer

1. The ISO of an older build stays in the build folder until the folder goes, about 400 KB each. Today the next build overwrites it. The folder is in memory and readable by its owner only.
2. A missing ISO is made again, though a node that has installed does not need it: libvirt does not start a VM whose ISO volume is gone.
3. The VM is not replaced together with its system disk ([why](decisions.md#the-vm-is-not-replaced-with-its-disk)).
4. Both iterations fit a v0.2 patch: neither changes a name, a setting or a running cluster.

## Left to the builder

Whether sync prints a line about the ISO it builds again, since the plan already shows it as requested, and whether the module test is a file of its own. The folder's hash covers the config and not how the ISO is built, which a line in the module's README should say.
