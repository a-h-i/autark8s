# Decisions

## When the ISO is written

### The ISO follows every config change

- **Decided (maintainer, 2026-12-24):** whenever a machine's config changes, the module writes the ISO again into the same libvirt volume, without restarting the VM.
- **Why:** the ISO has to be right at any install, and nobody can list what will cause one. If it is always current, a new disk, a reset and a retried sync all need no case of their own.
- **What it costs:** one more entry per changed VM in a plan, and each change writes the node's secrets to the host again, into a volume that already holds them. [#1171](https://github.com/a-h-i/autark8s/issues/1171) asked that a config change does not build the ISO again; this decision replaces that. Its other limit, no restart, holds.
- **Rejected:**
  - **Make the ISO again with a new system disk only.** It leaves a node on an old config after `talosctl reset`, and needs code in `cluster sync` for a VM whose first start failed.
  - **Replace the volume on each change,** which the provider can do alone. QEMU keeps the old file open, so the node came back on the old config, while the plan said all was well ([run](findings.md#ways-to-give-a-running-vm-a-new-iso)).
  - **Replace the volume, then eject and insert it.** It works, but not on a VM that is off, and a sync that stops between the two leaves an empty drive that no plan shows.
  - **Build the ISO in a data source, on every plan.** Every plan then writes every node's secrets to the build folder, and it still does not write them into the volume.

### A sync repairs a VM it did not finish, in its one plan

- **Decided (maintainer, 2026-12-24):** an adopter runs the sync again and nothing else.
- **How:** the module does it. A failed write is done again, a changed config is written again, and the domain waits for both ([run](findings.md#a-sync-that-stopped)).
- **Rejected:**
  - **`cluster sync` reads the state and passes `-replace` for such a VM.** It was the plan while the ISO was made once. Nothing is left for it to find.
  - **Plan twice, or print a command after the failure.** Both give the adopter more to read or do, for what the module now does by itself.

### A volume deleted under a running VM fails the sync

- **Decided (maintainer, 2026-12-24):** the sync fails and says that the VM must be restarted. The next sync after the restart writes the ISO.
- **Why:** someone deleted a volume by hand, which is rare and not the platform's to hide. Nothing touches a running VM's devices, and the sync does not report success for a VM that would install an old config.
- **What it costs:** until that VM is restarted, every sync fails, and changes to the config or Talos version of the cluster's nodes wait. The other VMs' ISOs and starts may go ahead ([design](design.md#a-step-that-fails-holds-back-the-nodes)).
- **In doubt it fails:** only a VM that is not there or `shut off` counts as off. A paused VM, a failed lookup and an owner that is not known fail the sync ([design](design.md#a-volume-that-is-gone-under-a-running-vm)). A failure too many costs one more sync; a write too many hides the old ISO for good.
- **Rejected:**
  - **Eject the drive and insert the new volume.** It needs no restart and was run. But it changes a running VM outside the plan, with a forced eject, for a case that only a hand on the host makes.
  - **Look only at whether the volume is empty.** It still is after the restart, so the sync would fail for ever. The volume's owner tells the two apart.

### A sync does not read what the host holds

- **Decided (maintainer, 2026-12-24):** the plan trusts the state. [The cases where it can be wrong](design.md#what-the-plan-does-not-promise) are named, each with what repairs it.
- **Why:** they need a crash at the wrong second, most of them a revert after it, or two syncs at once. They matter only when the node installs before its next config change, and one command repairs them.
- **Rejected:** `cluster sync` reads each ISO before its plan and builds again what differs. It is a second iteration, a read of the state and one ssh per host in every sync ([measured](findings.md#the-cost-of-asking-the-host)), and `cluster tofu -- apply` would not have it. The module can't do it alone: a trigger that sees a difference once also changes back, and shows a second change in the next plan.

## How the ISO is written

### Over ssh to `virsh` on the host, with a checksum before and after

- **Decided (maintainer, 2026-12-24):** the ISO is piped over ssh to `virsh vol-upload` on the host. Then the sha256 of what the volume holds is compared with the ISO's, and a mismatch fails the apply. The host first holds the whole ISO in a file that only its user can read, and writes the volume from there.
- **Why:** the workstation needs nothing new. The host's `virsh` finds the volume by its name, whatever kind of pool it is in, and the same command without ssh serves a `qemu:///system` host. `vol-upload` reports success for input that ended early, so both checksums are needed: the first keeps a broken connection from touching the volume, the second says what the volume holds.
- **What it does not cover:** a host that crashes during its own copy ([design](design.md#what-the-plan-does-not-promise)).
- **Rejected:**
  - **scp onto the volume's file, with a check as a second step.** It works on a real host. But it needs the file's path and root, so it fails on a workstation's own libvirt, where the user can't write to the pool's folder.
  - **`virsh` on the workstation.** Every workstation would need a libvirt client, which on macOS is one more thing to install for a tool that is otherwise used on the host only.

### The provider keeps the volume

- **Proposed:** OpenTofu makes and deletes the volume, and the script only fills it.
- **Why:** it is deleted with its VM as today, and sync's list of deleted volumes still names it.
- **Rejected:** the script makes the volume too. Deleting it would then need a script as well, sync's list would not name it, and today's volume would first have to leave the state.

## What stays as it is

### The ISO stays after the first boot

- **Decided by the first decision above:** an ISO that is always current has to be there. The earlier question, whether it should leave after the first boot, is closed with no.
- **What it leaves:** root and `qemu` on the host can read the secrets in it, as they can on the node's system disk.
- **Reopen when** a node's STATE is encrypted, so that the ISO is the only readable copy.

### The VM is not replaced with its disk

- **Proposed:** `libvirt_domain` does not follow the system disk.
- **Why:** a replace waits for the guest to shut down, and fails when it does not answer, which is likely for a guest that lost its disk. Run with a guest that never answers: the sync stopped with `Timeout Waiting for Domain Shutdown`. Today's update forces the VM off instead.

### The step is tested in a container, not with stubs

- **Decided (maintainer, 2026-12-24),** with his approval of the plan: "Approved, instead of stubs consider tests in podman containers that are generally lightweight and more accurate. https://github.com/a-h-i/autark8s/pull/1263 is starting that principle".
- **How it is read here:** every case that had a stub `ssh` or `virsh` runs against the real ones in a container ([design](design.md#1-the-config-iso-follows-every-config-change)). What is a pure function, or fails at the plan, needs neither.
- **Why it works:** writing a volume needs no VM. The whole step ran in rootless podman within three seconds ([run](findings.md#the-step-in-a-container)).
- **What it costs:** the tests need podman and skip on macOS, so no Mac runs the step's ssh part. The stubs would have.

### The live proof is two runs on the dev platform

- **Decided (maintainer, 2026-12-24):** one VM that installs, resets and gets a new disk, and `tests/e2e/run cluster` next to it. Live runs go on the dev platform.
- **How it is read here:** the one VM runs on an AlmaLinux server of the dev platform and no longer on `barn`'s own libvirt. That run then uses ssh and a host set up by our playbook, which `barn` could not show.
- **Why two:** no end-to-end stage resets a node or changes its disk, and one VM from a scratch root does not show the real `cluster sync`.
- **What it costs:** about 25 minutes for the servers and the time of the VM run, then about 35 for the cluster stage.

### Two syncs at the same time are not guarded

- **Proposed:** the plan states it as a limit.
- **Why:** the CLI has no state lock, since not every S3 store supports one (`cli/internal/project/tofu/versions.tf.tmpl`). That holds for everything a sync applies, and a lock on the host would not order who saves the state last.
