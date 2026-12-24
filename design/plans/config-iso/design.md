# Design

Status: draft

The problem is in [#1171](https://github.com/a-h-i/autark8s/issues/1171). Why it is built this way is in [decisions.md](decisions.md), and what was run in [findings.md](findings.md).

## Goals

- A VM that a sync gives a new system disk boots from an ISO with the config of that sync.
- A sync that has to upload an ISO builds it first, whatever the build folder holds.
- A changed machine config, or a wiped build folder, still plans nothing for a VM and its ISO.

## The two rules

```text
1  ISO's volume missing   ──> ISO built ──> ISO uploaded      today: skips "built"
2  system disk made again ──> ISO built ──> ISO uploaded      today: stops after "built"
```

1. **The build follows a missing upload, in `cluster sync`.** When the plan creates or replaces a VM's ISO volume and does not build its ISO, sync plans again with `-replace` on that VM's `terraform_data.config_iso`. It shows, asks about and applies the second plan.
2. **The upload follows the build, in the module.** `libvirt_volume.config_iso` gets `replace_triggered_by = [terraform_data.config_iso]`. The build already follows the system disk.

**Why the first rule is not in the module too:** the upload needs the build's file, so the build can't also wait for the upload: that is a cycle. A volume that is gone is known only to the plan, and sync already reads the plan (`cli/autark8s/cmd/cluster/sync.go`, `plan`).

**The missing file is not the worst case of the first rule.** With the volume gone and an older file still in the folder, today's sync uploads the old config and reports success ([run](findings.md#the-volume-is-gone)).

## An adopter who upgrades

- **A sync after the upgrade changes nothing:** no VM restarts and no ISO is made again. Run with the real provider ([findings](findings.md#the-upgrade)).
- **An ISO that is old today stays old** until its VM gets a new disk. It is then made again in the same sync.
- **When a system disk is replaced,** sync's list of replaced volumes also names the VM's config ISO. The list has a text for it already (`cli/internal/tofu/volumes.go`).
- **There is nothing to do,** and each iteration has its `Fixed` note.

## Iterations

Each is one pull request, and both ship in one release, in this order. The second alone would add a way to get stuck: it deletes the old ISO before it builds the new one, so a sync that stops in between needs the first to be run again ([run](findings.md#the-second-iteration-alone)). The first works alone.

### 1. A sync can be run again after it stopped before the upload

- **Outcome:** `autark8s cluster sync <cluster>` finishes what a stopped sync began, with the current config, and no one has to know about `-replace`.
- **Holds:** the first rule in `cluster sync`; the module's README, whose gap then concerns only `autark8s cluster tofu <cluster> -- apply`, and which gains the volume left behind under [What stays possible](#what-stays-possible); a `Fixed` note, area `cli`.
- **What the adopter sees:** two plans, since the first is on the screen before sync can read it. A line between them says that the one below replaces the one above, and why.
- **Sync refuses to go on** when the second plan still uploads an ISO it does not build: OpenTofu says nothing about a `-replace` address that does not exist, and an old file would be uploaded.
- **Shown by unit tests of sync,** with the first plan's JSON taken from a real `tofu show -json`:
  - one VM's upload without its build leads to a second plan with `-replace` for that VM only, and the second plan is applied. An upload that is replaced, not created, counts too;
  - an upload with its build leads to no second plan;
  - a second plan that still lacks the build is refused, and nothing is applied.
- **`Proven live: no`:** what is new is which address our code picks from a plan's JSON. That OpenTofu and the provider then build and upload was run for this plan, on the real provider.
- **Watch:**
  - The stub `tofu` of these tests records no arguments and gives every plan the same answer. For these tests it has to record them, and answer the first and the second plan differently.
  - The checks on the plan (deleted DNS, deleted volumes) apply to the second plan.

### 2. A VM with a new disk installs the current config

- **Outcome:** a VM whose system disk a sync makes again comes up on the config the project states now.
- **Holds:** the second rule, one line in `tofu/modules/talos-vm/iso.tf`, the module's README and a `Fixed` note, area `cluster`.
- **Shown by a module test with the mocked provider,** three applies in one file ([tried](findings.md#the-module-test)): the VM is made; a changed config and a changed build folder leave the ISO's volume alone; a new system disk uploads the ISO again. The last fails on today's module.
- **Proven live by one run** ([question 1](questions.md)): one control plane VM from the module on `barn`, set up as in the spike on #1171. Install v1, apply v2, then change only `storage_pool`. The result that counts: the node runs v2 after its install. The spike saw v1 there.
- **Watch:**
  - The test applies, so it runs `build-iso.sh`, which needs `xorriso`. CI's `check` job has none, and `tofu test` can't skip. So a script test runs it, from a folder that the `tofu-test` check does not read, with a stub `xorriso`: what the ISO holds is not its subject.
  - The mocked provider gives both system disks one ID, so the test has to set another for the second (`override_resource`). Without that, it fails on the fixed module too.
  - The README's "A rebuilt VM gets a fresh ISO" becomes true. "Known gaps" gains the reset and the disk deleted under a running VM, and that `-replace` on the build now also replaces an old ISO.

## What stays possible

- **`talosctl reset` that wipes STATE:** the node reads the ISO of its last install and can stay on that config. No sync gave it a new disk, so neither rule sees it. [Question 2](questions.md) is about this. That a plan does not show it is [#1180](https://github.com/a-h-i/autark8s/issues/1180).
- **A system disk deleted on the host under a running VM:** the sync makes the disk and the ISO again but does not restart the VM. If the config changes before the VM is next started, it installs the config of that sync. A VM that is off is started by the same sync and is right.
- **A volume left on the host and not in the state:** each retry then fails, and says that the volume exists. A sync killed during the upload (about 400 KB) can leave one, and so can a lost connection: the provider deletes the volume after a failed upload, but only if libvirt still answers (by reading, `volume_resource.go:326-353`, v0.9.9). The way out is to delete that volume on the host and sync again. The README says so, and nothing is built for it.

## Calls made without the maintainer

1. The first rule is in the CLI and not in the module, so a by-hand `cluster tofu -- apply` keeps the README's way out.
2. A missing ISO is made again, though a node that has installed does not need it: libvirt does not start a VM whose ISO volume is gone.
3. The VM is not replaced together with its system disk ([why](decisions.md#the-vm-is-not-replaced-with-its-disk)).
4. Both fixes fit one v0.2 patch: neither changes a name, a setting or a running cluster.

## Left to the builder

The names in the CLI, the text of the line sync prints, and whether the module test is a file of its own.
