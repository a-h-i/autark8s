# Decisions

Proposed with the plan. None is the maintainer's yet.

## A missing ISO file

### The folder's name holds the config's hash

- **Proposed:** the build and the upload both use a folder named after the config.
- **Why:** an old ISO can't be uploaded, by the shape of the path and not by a check. It is one line in the module, the first sync after the upgrade plans nothing, and a sync that stopped can still use its own file.
- **Rejected:**
  - **Remove the file once the volume is created.** [Run](findings.md#an-old-file-in-the-folder): it closes the case of a volume that vanished, but not that of an upload that failed. The file then stays, and the next sync uploads it whatever the config is by then. It also fails a retry that the hash lets pass.

### Sync reads the state and builds the ISO again in its one plan

- **Proposed:** a VM with its build in the state, and without its ISO volume or its domain, gets a `-replace` on the build. The maintainer decides ([question 1](questions.md)).
- **Why:** the state says before the plan which VMs a sync did not finish. It is the only option here that also covers a VM whose ISO was uploaded and whose start failed, which gives no error.
- **What it costs:** one read of the state per sync, from the project's bucket.
- **Rejected:**
  - **Plan twice:** read the first plan, then plan again with `-replace`. An adopter sees two plans and waits for both. It would also find a volume deleted on the host, which the state does not show; with the folder named by the hash, that case fails and uploads nothing old.
  - **Print the command after the apply fails.** It covers only what fails. With several VMs it has to be one command for all: the first of two separate ones ended with the other VM's error ([run](findings.md#a-vm-whose-first-start-failed)).
  - **Build when the file is missing** (`fileexists` in a trigger). [Run](findings.md#a-trigger-on-the-file): it plans a change after the first install, and twice after each logout. With the upload following the build, each of those also uploads the ISO of every VM again. An old file counts as present.
  - **Build the ISO in a data source, on every plan.** It needs no trigger and is always current. But every plan then writes every node's secrets to the build folder, state holds one more copy of each config, each project gets a provider more, and the first sync after the upgrade shows one entry destroyed per VM.
  - **Build and upload in one provisioner.** One event makes both, which is the cleanest shape. But OpenTofu then no longer manages the volume, deleting it needs a provisioner too, and the workstation needs a libvirt client.
  - **A hook before the upload.** Terraform has actions for this. OpenTofu 1.13 has none.

## An old ISO

### The VM is not replaced with its disk

- **Proposed:** `libvirt_domain` does not follow the system disk.
- **Why:** it would close the case of a disk deleted under a running VM. But a replace waits for the guest to shut down, and fails when it does not answer, which is likely for a guest that lost its disk. [Run](findings.md#a-domain-that-follows-its-disk): the sync stopped with `Timeout Waiting for Domain Shutdown`. Today's update forces the VM off instead.

### The ISO does not follow every config change

- **Proposed:** a changed config still does not build the ISO again.
- **Why:** each config change would write each node's secrets to the host once more, and every cluster would have changes in its first sync after the upgrade. It would not help the case it is for: a node that is reset reboots inside the same QEMU process, which still has the old file open (by reading, not run).

### The ISO stays after the first boot

- **Proposed:** no, with the maintainer to decide ([question 3](questions.md)).
- **What it would give:** a node whose STATE is wiped finds no config and does not come up, where today it comes up on an old one. The README's gap closes that root and `qemu` on the host can read the secrets in the ISO.
- **What it costs:**
  - One restart of every VM at the upgrade: an empty drive or `startupPolicy` is a change to the domain, and the provider restarts a VM for any.
  - A second apply for each new VM, with another restart: attached for the install, then taken out.
  - A node that is wiped, or gets a new disk by hand, waits for an ISO that someone has to attach. `metal-iso` fails closed (`design/research/talos.md`).
- **Why not:** the secrets stay readable to the same two, since the system disk holds the same config. What is left is the reset, which no page tells an adopter to do on a node they keep.
- **A live eject** needs no restart, but OpenTofu does not see it. The next change to the VM would attach the ISO again, and the VM would not start if its volume was deleted.
- **Reopen when** a node's STATE is encrypted, so that the ISO is the only readable copy; or a page needs `talosctl reset` on a node that stays; or a VM change that restarts every node ships anyway and can carry it.
