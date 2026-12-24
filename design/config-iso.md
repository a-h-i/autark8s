# The config ISO

Why a VM's config ISO always holds the current config, and why it is written the way it is. How it works, and what to do when a write fails, is in [the talos-vm module](../tofu/modules/talos-vm/README.md#the-config-iso).

## The ISO follows every config change

- **Choice:** whenever a machine's config changes, the module writes the ISO again into the same libvirt volume, without restarting the VM.
- **Why:** the ISO has to be right at any install, and nobody can list what will cause one. If it is always current, a new disk, a `talosctl reset` and a sync that is run again need no case of their own. A node gets its config only after every ISO is written, so after a sync that ended well the ISO is never the older of the two.
- **What it costs:** one more entry per changed VM in a plan. Each change sends the node's secrets to the host again, into a volume that already holds them.
- **Turned down:**
  - **The ISO again with a new system disk only.** It leaves a node on an old config after a reset.
  - **A new volume for each change,** which the provider can do alone. QEMU keeps the old file open, so the node comes back on the old config while the plan says all is well.
  - **A new volume, then the drive ejected and inserted.** It does not work on a VM that is off, and a sync that stops between the two leaves an empty drive that no plan shows.
  - **The ISO built in a data source, on every plan.** Every plan then writes every node's secrets to the build folder.

## Over ssh to virsh on the host, with a checksum before and after

- **Choice:** the ISO is piped over `ssh` into a file in the host's memory, and `virsh vol-upload` writes the volume from there.
- **Why:** the workstation needs nothing new, and the host's `virsh` finds the volume by name in any kind of pool. `vol-upload` reports success for input that ended early, so the first checksum keeps a broken connection from touching the volume, and the second says what the volume holds.
- **Turned down:**
  - **`scp` onto the volume's file.** It needs the file's path and root, so it fails on a workstation's own libvirt.
  - **`virsh` on the workstation.** Every workstation would need a libvirt client.
  - **A script that also makes the volume.** Deleting it with its VM would need a script too, and sync's list of deleted volumes would not name it.
- **`ssh` reads no `ssh_config`,** since the libvirt provider reads none. A `HostName` there would send the secrets to another host than the one that has the volume, and a setting that sends `ssh` into the background would report a failed write as a good one.
- **A `libvirt_uri` option the step can't honour fails the plan,** also where the provider would take it. An ignored `socket` would write a node's secrets into a volume of the same name on another daemon.

## A volume deleted under a running VM fails the sync

- **Choice:** the sync fails and says that the VM must be restarted. The next sync after the restart writes the ISO.
- **Why:** only a hand on the host does this, and it is not the platform's to hide. Nothing touches a running VM's devices, and the sync does not report success for a VM that would install an old config.
- **In doubt it fails:** a failure too many costs one more sync, and a write too many hides the old ISO for good.
- **What it rests on:** libvirt sets the owner of a VM's files (`dynamic_ownership`, its default), and nothing but this VM opens the volume.
- **Turned down:** ejecting the drive and inserting the new volume. It needs no restart, but changes a running VM outside the plan.

## A sync does not read what the host holds

- **Choice:** the plan trusts the state. The module's page names [the cases where it can be wrong](../tofu/modules/talos-vm/README.md#when-the-state-is-wrong-about-an-iso) and the command that repairs them.
- **Why:** they need a crash at the wrong second, a hand on the host, or two syncs at once.
- **Turned down:** reading each ISO before every plan. It costs an `ssh` per host in every sync, and `cluster tofu -- apply` would not have it.

## The ISO stays after the install

- **Choice:** it is never removed, since an ISO that is always current has to be there.
- **What it leaves:** root and `qemu` on the host can read the secrets in it, as they can on the node's system disk.
- **Reopen when** a node's STATE is encrypted, so that the ISO is the only readable copy.
