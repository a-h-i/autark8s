# Design

Status: draft

The problem is in [#1171](https://github.com/a-h-i/autark8s/issues/1171). Why it is built this way is in [decisions.md](decisions.md), and what was run in [findings.md](findings.md).

## Goals

- A VM that a sync gives a new system disk boots from an ISO with the config of that sync.
- A sync that has to upload an ISO builds it first, whatever the build folder holds.
- A changed machine config, or a wiped build folder, still plans nothing for a VM and its ISO.

## The two rules

```text
system disk made again ──> ISO built ──> ISO uploaded      today: stops after "built"
ISO's volume missing   ──> ISO built ──> ISO uploaded      today: skips "built"
```

1. **The upload follows the build, in the module.** `libvirt_volume.config_iso` gets `replace_triggered_by = [terraform_data.config_iso]`. The build already follows the system disk.
2. **The build follows a missing upload, in `cluster sync`.** When the plan creates a VM's ISO volume and does not build its ISO, sync plans again with `-replace` on that VM's `terraform_data.config_iso`. It shows, asks about and applies the second plan.

**Why the second rule is not in the module too:** the upload needs the build's file, so the build can't also wait for the upload: that is a cycle. A volume that is gone is known only to the plan, and sync already reads the plan (`cli/autark8s/cmd/cluster/sync.go`, `plan`).

**The missing file is not the worst case of the second rule.** With the volume gone and an older file still in the folder, today's sync uploads the old config and reports success ([run](findings.md#the-volume-is-gone)).

## An adopter who upgrades

- **A sync after the upgrade changes nothing:** no VM restarts and no ISO is made again. Run with the real provider ([findings](findings.md#the-upgrade)).
- **An ISO that is old today stays old** until its VM gets a new disk. It is then made again in the same sync.
- **When a system disk is replaced,** sync's list of replaced volumes also names the VM's config ISO. The list has a text for it already (`cli/internal/tofu/volumes.go`).
- **There is nothing to do,** and each iteration has its `Fixed` note.

## Iterations

Each is one pull request, and neither needs the other. The first comes first because its fault is silent: the node runs, on an old config.

### 1. A VM with a new disk installs the current config

- **Outcome:** a VM whose system disk a sync makes again comes up on the config the project states now.
- **Holds:** the one line in `tofu/modules/talos-vm/iso.tf`, the module's README and a `Fixed` note, area `cluster`.
- **Shown by a module test with the mocked provider,** three applies in one file ([tried](findings.md#the-module-test)): the VM is made; a changed config and a changed build folder leave the ISO's volume alone; a new system disk uploads the ISO again. The last fails on today's module.
- **Proven live by one run** ([question 1](questions.md)): one control plane VM from the module on `barn`, set up as in the spike on #1171. Install v1, apply v2, then change only `storage_pool`. The result that counts: the node runs v2 after its install. The spike saw v1 there.
- **Watch:**
  - The mocked provider gives both system disks one ID, so the test has to set another for the second (`override_resource`). Without that, it fails on the fixed module too.
  - The test runs `build-iso.sh`, so it needs `xorriso` wherever the `tofu-test` check runs. The module's tests today only plan, and need none.
  - The README's "A rebuilt VM gets a fresh ISO" becomes true. "Known gaps" gains the two cases under [What stays possible](#what-stays-possible).

### 2. A sync can be run again after it stopped before the upload

- **Outcome:** `autark8s cluster sync <cluster>` finishes what a stopped sync began, and no one has to know about `-replace`.
- **Holds:** the second rule in `cluster sync`, with one line of output that says why it plans again; the README's gap, which then concerns only `autark8s cluster tofu <cluster> -- apply`; a `Fixed` note, area `cli`.
- **Shown by a unit test of sync** with the stub `tofu` its tests already have. A plan that creates one VM's ISO volume and builds nothing leads to a second plan with `-replace` for that VM only, and the second plan is the one applied. A plan that also builds the ISO leads to no second plan.
- **`Proven live: no`:** what is new is which address our code picks from a plan's JSON. That OpenTofu and the provider then build and upload was run for this plan, on the real provider.
- **Watch:**
  - The checks on the plan (deleted DNS, deleted volumes) apply to the second plan.
  - The build shows as `no-op` in the plan's JSON when it is in the state. When it is not in the state, it is created anyway.

## What stays possible

- **`talosctl reset` that wipes STATE:** the node reads the ISO of its last install and can stay on that config. No sync gave it a new disk, so neither rule sees it. [Question 2](questions.md) is about this. That a plan does not show it is [#1180](https://github.com/a-h-i/autark8s/issues/1180).
- **A system disk deleted on the host under a running VM:** the sync makes the disk and the ISO again but does not restart the VM. If the config changes before the VM is next started, it installs the config of that sync. A VM that is off is started by the same sync and is right.
- **A sync killed during the upload itself** (about 400 KB): the volume can be left on the host and not in the state, and each retry then says that it exists. The way out is to delete that volume on the host. An upload that fails is cleaned up by the provider (by reading, `volume_resource.go:326-333`).

## Calls made without the maintainer

1. The second rule is in the CLI and not in the module, so a by-hand `cluster tofu -- apply` keeps the README's way out.
2. A missing ISO is made again, though a node that has installed does not need it: libvirt does not start a VM whose ISO volume is gone.
3. The VM is not replaced together with its system disk ([why](decisions.md#the-vm-is-not-replaced-with-its-disk)).
4. Both fixes fit a v0.2 patch: neither changes a name, a setting or a running cluster.

## Left to the builder

The names in the CLI, the text of the line sync prints, and whether the module test is a file of its own.
