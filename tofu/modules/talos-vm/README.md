# talos-vm

One libvirt VM for a Talos node, with its disks and its config ISO.

- **Inputs:** one element of the topology module's `vms`, the factory ISO volume (`talos_iso`), the machine config, the host's `libvirt_uri`, a build folder on tmpfs, the node bridge, the way-out libvirt network and the MTU.
- **Outputs:** `domain_id` (the domain's UUID, stable across restarts; libvirt's numeric domain `id` changes on every start), `ip`, `data_volume_ids`, and `interfaces`, what each NIC attaches to, the node NIC first.
- **Provider:** `dmacvicar/libvirt` 0.9.9. Its schema mirrors libvirt's domain XML.

## What it builds

- **Disks,** in this order:
  - `vda`, the system disk, serial `system`;
  - `vdb`, `vdc`, …, the data disks in name order, each with its name as the serial;
  - SATA CD-ROM `sda`, the Talos factory ISO;
  - SATA CD-ROM `sdb`, the config ISO.
- **Protection:** none in the module.
  - A data disk or a VM taken out of the topology loses its volumes when the plan is applied. A renamed disk or VM, or a VM moved to another host, is an old one removed and a new one made. A change of a disk's pool replaces its volume. The data never moves.
  - `autark8s cluster sync` lists every volume a plan deletes before it applies it. `autark8s cluster tofu <cluster> -- apply` doesn't.
  - A control plane's system disk, which holds etcd, is `system_controlplane`; a worker's is `system`. So a plan shows which one it deletes.
- **Boot:** BIOS on q35, `hd` then `cdrom`. On first boot the system disk is empty, so the Talos ISO boots and installs onto the disk with serial `system`.
- **Config ISO:** `<vm>-config.iso`, an ISO labelled `metal-iso` that holds `config.yaml`. It holds the current config after every sync that ended well ([below](#the-config-iso)).
- **CPU and memory:** host-passthrough CPU, `cpu_tune` shares and pinning from the topology, one I/O thread for every virtio disk, and memory allocated in full at start unless the host turns it off. Memory is never locked.
- **NICs:** two virtio NICs at `var.mtu` (the topology module sets 1400). The node NIC is on `var.bridge` (a host bridge) with `vm.mac`; the way-out NIC is on `var.network` (a libvirt network) with `vm.out_mac`. A bridge that only a libvirt network creates must be attached through that network: at boot, libvirt autostarts VMs before its network daemon has started, so the bridge isn't there yet.
- **Clean shutdown on update:** a change to the domain stops the guest first, and the provider forces it off after 30 s, so `update.shutdown` waits up to 300 s.
- **CPU pinning:** each vCPU's pin, the emulator threads and the I/O thread follow the topology. Emulator and I/O threads always go to the shared cores, so an exclusive VM's cores run nothing but its vCPUs.
- **Other devices:** the guest agent channel, a serial console and a virtio RNG. No memory balloon: libvirt adds one unless its model is `none`, and it would let the host take memory from a running node.
- **Clean shutdown on destroy:** replacing or destroying the VM first shuts the guest down through ACPI, and waits up to 300 s (`destroy.shutdown`). Talos then unmounts its volumes, so writes not yet flushed aren't lost. Without it, a replace powers the VM off hard. A guest that doesn't shut down in that time, likely for one that lost its disk, fails the run, so the VM is not replaced along with its system disk.
- **Restarts:** provider 0.9.9 restarts a running VM for any "in-place" domain change. Read every domain change in a plan as a restart.

## Provider quirks

- **`cpu_set`, not `cpuset`:** the provider names the pinning field `cpu_set`, in `cpu_tune.vcpu_pin[*]` and `cpu_tune.emulator_pin`.
- **Canonical cpusets:** libvirt stores a cpuset sorted, with consecutive cores as ranges (`0,1,2,3` becomes `0-3`), and the provider fails when the value comes back different. The module converts the topology's lists to that form.
- **ISO volumes declare format `iso`, not `raw`:** libvirt detects an ISO file's format as `iso`, and the provider fails when the declared format differs.
- **Serial console without a `source`:** the provider requires `source.pty.path` if a pty source is given, but libvirt allocates that path at boot. So the serial device sets only `target.port = 0`.

## A volume is overwritten before it is deleted

libvirt removes a logical volume and leaves what it held on the drive, where the next volume could read it. So the destroy step of each system and data volume in a volume group runs `virsh vol-wipe` on the host first, which writes zeros from start to end, over the [connection of the config ISO](#how-the-host-is-reached).

- **Only a `raw` volume,** in a volume group. The blocks of a qcow2 file, and of the config ISO, go back to the host's file system, which gives them out as zeros to new files. Their old bytes, including the cluster's CA keys in a control plane's config ISO, remain on the underlying drive until every drive is wiped (`autark8s host wipe <host> --apply`, see [retire-a-host.md](../../../docs/runbooks/retire-a-host.md)).
- **OpenTofu skips the step in two cases,** and deletes the volume without an overwrite or a message:
  - the volume is tainted: never run `tofu taint` on a disk's volume;
  - its module block is no longer in the configuration: never take the `host` module out of a cluster's root while it has VMs. Take the VMs out of the topology and sync first.
- **The time:** the volume's size at the drive's write speed. 300 GiB takes about 35 minutes on a hard disk that writes 150 MB/s. Volumes of one drive share its speed.
- **The data is lost from the moment the overwrite starts,** also when it is then interrupted or fails: a disk put back into the topology after that is a destroyed one.
- **When it fails,** the volume stays in the state and on the host, and the run fails. Run the sync again: it starts from the beginning. A broken connection doesn't stop an overwrite that has begun on the host. Until it ends, libvirt refuses another one.
- **The VM must be off.** A VM that goes is shut down before. When a VM that stays loses a data disk, or gets a disk replaced, the sync fails and says to shut the VM down and sync again.
- **How the host is known:** a destroy step sees only its own volume. `terraform_data.config_iso` records the connection in the state. It is destroyed before the volumes, and then writes the connection to `.terraform/volume-hosts/` in the cluster's root, a file for each volume.
- **"how to reach its host is not known here":** the state is from a release that did not record the connection, or another workstation ran the sync that failed. The message has the two commands that overwrite and delete the volume by hand. Before them, on the host, the VM must be gone, or `virsh domstate <vm>` must say `shut off`: nothing else stops the overwrite of a disk in use. If either command fails, run both again, since the VM may have written to the disk between them.
- **A drive that can't be written any more** never lets the overwrite pass. Delete the volume by hand with `virsh vol-delete --pool <pool> <volume>`, run the sync again, and wipe or destroy the drive.

## The config ISO

A node reads its ISO each time it installs: on a new system disk, and after a `talosctl reset` that wipes STATE. [design/config-iso.md](../../../design/config-iso.md) says why it is written this way.

- **The provider makes the volume empty,** at 512 KiB (volumes created by earlier releases keep their original size), and never replaces it for a config change.
- **`terraform_data.config_iso` fills it,** again whenever the config, the volume or the VM's set of disks changes, and the domain waits for it. `write-iso.sh` builds the ISO in a folder of its own below `build_dir`, removes that folder at the end, and refuses an ISO over 512 KiB.
- **On the host,** `host-write-iso.sh` takes the whole ISO into a file in `/dev/shm` and compares its sha256, writes the volume with `virsh vol-upload`, then reads as many bytes back and compares again. An older, longer ISO can leave bytes behind the new one.
- **No restart:** `vol-upload` writes into the file QEMU holds open.
- **A sync that stopped is run again,** with the same config or another: OpenTofu marks a failed write, and the next sync does it again.

### How the host is reached

`virsh` runs on the host, as `qemu:///system`. The workstation needs `ssh` and no libvirt client. A `libvirt_uri` in another form fails the plan:

| `libvirt_uri`                                | How                                                                        |
| -------------------------------------------- | -------------------------------------------------------------------------- |
| `qemu:///system`                             | directly on this machine                                                   |
| `qemu+ssh://[<user>@]<host>[:<port>]/system` | `ssh`, with host key checks on and no `ssh_config` read                    |
| the same with `?keyfile=`, `?knownhosts=`    | with that key and that known hosts file; a leading `~/` is the home folder |

The provider reads no `ssh_config` either, so both reach the same host: one that needs a `HostName`, a `ProxyJump` or an `IdentityFile` from `~/.ssh/config` fails the plan already. The key must be one `ssh` tries by default (such as `~/.ssh/id_ed25519`), be in the agent of `SSH_AUTH_SOCK`, or be named as `keyfile`. The provider also tries `~/.ssh/identity`, which `ssh` does not: name that one as `keyfile`.

### When an ISO can't be written

The sync fails, and its message says why.

- **What waits:** every node's change to its Talos config or version, since each waits for all VMs of the cluster.
- **What may go ahead:** the other VMs' ISOs, and those VMs made or started. One that installs then comes up on the new config. DNS changes are done before.
- **The next good sync** of the same config does the rest.
- **When you go back to the old config instead,** the next good sync writes the old config into the ISOs again. But a node that installed since the failed sync stays on the new one, and no plan shows it: on each such node, check a value that the change had set. A `talosctl reset` of a node that has the new one installs the old config from its ISO.

**"`<vm>` must be restarted":** someone deleted the ISO's volume on the host while the VM ran. QEMU still reads the deleted file, so the new volume would not be used. Shut the VM down as the message says and sync again. Until then each sync fails. An `absent` or `shut off` VM's volume is written. A `running` VM's is written only when its owner is `qemu` or `libvirt-qemu`, which libvirt sets when it starts a VM with it. Any other state, such as `paused` or unknown, is refused.

### When the state is wrong about an ISO

A sync compares the config with its state and does not look at the host. An ISO can then differ from what the state says after:

- the workstation crashed, or `tofu` was killed, after the write and before the state was saved, and git then went back to exactly the config before;
- the host lost power within seconds of a sync that ended well;
- someone wrote into the volume by hand;
- two syncs of one cluster ran at the same time.

The next change of the config repairs it, and so does:

```sh
autark8s cluster tofu <cluster> -- apply -replace='module.host["<host>"].module.vm["<vm>"].terraform_data.config_iso'
```

A host that crashes during its own copy, or a volume deleted while a sync applies, is repaired by the next sync. Neither case has been run.

## Tests

- **`tests/vm.tftest.hcl`,** with a mocked libvirt provider:
  - pinning in canonical form, the emulator and I/O threads on the shared cores, and memory preallocation;
  - the disk order and serials, the two CD-ROMs, and the config ISO's volume, made empty with the format `iso`;
  - both NICs, in order, with their sources, MACs and MTU, and the 300 s update shutdown;
  - the system disk's address for each role, and the data disk's size;
  - ACPI and APIC, the 300 s clean shutdown, `domain_id` as the UUID, and the boot order.
- **`tests/libvirt_uri.tftest.hcl`:** what `ssh` is given for each accepted `libvirt_uri`, and that the plan fails for each refused one.
- **`mise-tasks/tests/manage-clusters/build-iso`:** the ISO's label and content, a build folder with shell characters in its path, and an ISO larger than its volume. It skips without `xorriso`.
- **`mise-tasks/tests/manage-clusters/write-iso`:** the write into a real libvirt's volume, in a container, with and without a real `ssh`: an `ssh_config` that would change the connection, a wrong host key, a broken connection, a missing volume, a stopped libvirt, other bytes read back, an empty volume refused and an existing ISO written while `vm_state` reports `running`. It has no QEMU, so no VM. It needs podman, on Linux.
- **`mise-tasks/tests/manage-clusters/overwrite-volume`:** what was written to a volume can't be read once it is deleted, and each failure keeps the volume. It also applies this module there with the real provider, without the domain, and drops a disk and whole VMs. It runs in the same container, on a pool in a folder: a container can't have a volume group. `tests/e2e/run worker`, run by hand, reads the extents of deleted logical volumes again.
- **`mise-tasks/tests/manage-clusters/empty-iso-volume`:** when an empty volume may be written, by the VM's state and the volume's owner. The container test shows how both are read, except for a VM that is there.
- A mock can't know what libvirt does, so only a real apply proves the provider accepts a change.

## Known gaps

- **The config ISO stays for the VM's life.**
  - The volume `<vm>-config.iso` stays in the storage pool, attached as `sdb`.
  - It holds the node's whole machine config, secrets included. Root and `qemu` on the host can read it.
  - The node's system disk holds the same config.
- **A machine config of about 128 KiB or more** can't be written from a Linux workstation: it reaches the step in an environment variable, and the sync fails with `argument list too long`.
- **A volume file deleted with `rm`:** the plan fails until `virsh pool-refresh <iso_pool>` (`images` from `topology`) on the host. The volume is then gone as after `virsh vol-delete --pool <iso_pool> <vm>-config.iso`.
- **A volume on the host that is not in the state:** each sync fails and says that the volume exists. Delete it on the host with `virsh vol-delete --pool <iso_pool> <vm>-config.iso`.
- **A config that keeps the sync from reaching the node:** a corrected one does not reach the running node either. Its ISO is right, so a reset or a new disk is enough.
- **No Mac has run the write over `ssh`:** the container test skips there.
