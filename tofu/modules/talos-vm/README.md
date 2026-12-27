# talos-vm

One libvirt VM for a Talos node, with its disks and its first-boot config ISO.

- **Inputs:** one element of the topology module's `vms`, the factory ISO volume (`talos_iso`), the machine config, the host's `libvirt_uri`, a build folder on tmpfs, the node bridge, the way-out libvirt network and the MTU.
- **Outputs:** `domain_id` (the domain's UUID, stable across restarts; libvirt's numeric domain `id` changes on every start), `ip`, `data_volume_ids`, and `interfaces`, what each NIC attaches to, the node NIC first.
- **Provider:** `dmacvicar/libvirt` 0.9.9. Its schema mirrors libvirt's domain XML.

## What it builds

- **Disks,** in this order:
  - `vda`, the system disk, serial `system`;
  - `vdb`, `vdc`, …, the data disks in name order, each with its name as the serial;
  - SATA CD-ROM `sda`, the Talos factory ISO;
  - SATA CD-ROM `sdb`, the config ISO.
- **Protection:**
  - Data disks always carry `prevent_destroy`.
  - A control plane's system disk does too (`system_controlplane`), because it holds etcd. A worker's (`system`) doesn't.
- **Boot:** BIOS on q35, `hd` then `cdrom`. On first boot the system disk is empty, so the Talos ISO boots and installs onto the disk with serial `system`.
- **Config ISO:** `build-iso.sh` writes `config.yaml` into an ISO labelled `metal-iso`, under `<build_dir>/<vm>/`. A `local-exec` passes the config in the environment variable `TALOS_CONFIG`. The ISO is uploaded once as `<vm>-config.iso`.
- **CPU and memory:** host-passthrough CPU, `cpu_tune` shares and pinning from the topology, one I/O thread for every virtio disk, and memory allocated in full at start unless the host turns it off. Memory is never locked.
- **NICs:** two virtio NICs at `var.mtu` (the topology module sets 1400). The node NIC is on `var.bridge` (a host bridge) with `vm.mac`; the way-out NIC is on `var.network` (a libvirt network) with `vm.out_mac`. A bridge that only a libvirt network creates must be attached through that network: at boot, libvirt autostarts VMs before its network daemon has started, so the bridge isn't there yet.
- **Clean shutdown on update:** a change to the domain stops the guest first, and the provider forces it off after 30 s, so `update.shutdown` waits up to 300 s.
- **CPU pinning:** each vCPU's pin, the emulator threads and the I/O thread follow the topology. Emulator and I/O threads always go to the shared cores, so an exclusive VM's cores run nothing but its vCPUs.
- **Other devices:** the guest agent channel, a serial console and a virtio RNG. No memory balloon: libvirt adds one unless its model is `none`, and it would let the host take memory from a running node.
- **Clean shutdown on destroy:** replacing or destroying the VM first shuts the guest down through ACPI, and waits up to 300 s (`destroy.shutdown`). Talos then unmounts its volumes, so writes not yet flushed aren't lost. Without it, a replace powers the VM off hard.
- **Restarts:** provider 0.9.9 restarts a running VM for any "in-place" domain change. Read every domain change in a plan as a restart.

## A worker's system disk is overwritten before it is deleted

libvirt removes a logical volume and leaves what it held on the drive, where the next volume could read it. So the destroy step of a worker's system disk in a volume group runs `virsh vol-wipe` on the host first, which writes zeros from start to end.

- **It is the only disk OpenTofu deletes while the `host` module is in the root.** `prevent_destroy` makes it refuse to delete a data disk or a control plane's system disk. Before you delete one of those by hand, or a disk you took out of the state, overwrite it on its host, as root and with its VM shut off: `virsh vol-wipe --pool <pool> <volume> && virsh vol-delete --pool <pool> <volume>`.
- **Only a `raw` volume,** in a volume group. The blocks of a qcow2 file, and of the config ISO, go back to the host's file system, which gives them out as zeros.
- **OpenTofu skips the step in two cases,** and deletes the volume without an overwrite or a message:
  - the volume is tainted: never run `tofu taint` on a disk's volume;
  - its module block is no longer in the configuration. `prevent_destroy` goes with the block, so data disks and control planes' disks are then deleted too, and none is overwritten: never take the `host` module out of a cluster's root while it has VMs. Take the VMs out of the topology and apply first.
- **How the host is reached:** by the host file's `libvirt_uri`: on this machine for `qemu:///system`, and over ssh for `qemu+ssh://`. ssh reads no `ssh_config`, asks nothing, and refuses a host whose key is not in `known_hosts`. It takes `keyfile` and `knownhosts` from the URI. With any other option in the URI, the disk is kept and the apply fails.
- **The time:** the volume's size at the drive's write speed. 300 GiB takes about 35 minutes on a hard disk that writes 150 MB/s.
- **The data is lost from the moment the overwrite starts,** also when it is then interrupted or fails.
- **When it fails,** the volume stays in the state and on the host, and the apply fails. Run it again: it starts from the beginning. A broken connection doesn't stop an overwrite that has begun on the host. Until it ends, libvirt refuses another one.
- **The VM must be off.** A VM that goes is shut down before. When a VM that stays gets its system disk replaced, the apply fails and says to shut the VM down and apply again.
- **How the host is known:** a destroy step sees only its own volume. `terraform_data.config_iso` records the connection in the state. It is destroyed before the disk, and then writes the connection to `.terraform/volume-hosts/` in the cluster's root.
- **"how to reach its host is not known here":** the state is from a release that did not record the connection, the `libvirt_uri` has another option, or another workstation ran the apply that failed. The message has the two commands that overwrite and delete the volume by hand. Before them, on the host, the VM must be gone, or `virsh domstate <vm>` must say `shut off`: nothing else stops the overwrite of a disk in use. If either command fails, run both again.
- **A drive that can't be written any more** never lets the overwrite pass. Delete the volume by hand with `virsh vol-delete --pool <pool> <volume>`, apply again, and wipe or destroy the drive.

## Provider quirks

- **`cpu_set`, not `cpuset`:** the provider names the pinning field `cpu_set`, in `cpu_tune.vcpu_pin[*]` and `cpu_tune.emulator_pin`.
- **Canonical cpusets:** libvirt stores a cpuset sorted, with consecutive cores as ranges (`0,1,2,3` becomes `0-3`), and the provider fails when the value comes back different. The module converts the topology's lists to that form.
- **ISO volumes declare format `iso`, not `raw`:** libvirt detects an ISO file's format as `iso`, and the provider fails when the declared format differs.
- **Serial console without a `source`:** the provider requires `source.pty.path` if a pty source is given, but libvirt allocates that path at boot. So the serial device sets only `target.port = 0`.
- **The config ISO is built once:** `terraform_data.config_iso` ignores changes to its `triggers_replace` (a hash of the config). A config change then reaches the node only through `talos_machine`, and leaves the VM and its ISO alone. A rebuilt VM gets a fresh ISO: the `terraform_data` is replaced whenever the VM's system disk is created again (`replace_triggered_by`, through `terraform_data.system_disk`, which follows the disk's id), so a VM that lost its volumes, as on a reinstalled host, has its ISO's file built again before the upload.

## Tests

- **`tests/vm.tftest.hcl`,** with a mocked libvirt provider:
  - pinning in canonical form, the emulator and I/O threads on the shared cores, and memory preallocation;
  - the disk order and serials, the two CD-ROMs, and the ISO volume's format `iso`;
  - both NICs, in order, with their sources, MACs and MTU, and the 300 s update shutdown;
  - `prevent_destroy` on the right volumes, and the data disk's size;
  - ACPI and APIC, the 300 s clean shutdown, `domain_id` as the UUID, and the boot order.
- **`tests/scripts/build-iso.bats`:** the ISO's label is `metal-iso` and it holds `config.yaml`; nothing else is left behind; an empty config is refused. It skips without `xorriso`.
- **`tests/libvirt_uri.tftest.hcl`:** what ssh is given for each form of `libvirt_uri`, and which forms it can't follow.
- **`tests/scripts/overwrite-volume.bats`:** what was written to a volume can't be read once it is deleted, and each failure keeps the volume. It also applies the `cluster-host` module with the real provider, without the domain, and removes and replaces a worker. It runs a real ssh and libvirt in an AlmaLinux container with podman, on a pool in a folder: a container can't have a volume group.
- A mock can't know what libvirt does, so only a real apply proves the provider accepts a change.

## Known gaps

- **The config ISO stays after first boot.**
  - The volume `<vm>-config.iso` stays in the storage pool, attached as `sdb`, for the VM's life.
  - It holds the node's whole machine config, secrets included. Root and `qemu` on the host can read it.
  - The node's system disk holds the same config.
- **Re-creating only a config ISO volume after the build folder is gone:**
  - The build folder is on tmpfs, so it's empty after a reboot.
  - A VM that is rebuilt gets its ISO's file again, with its system disk. If only `libvirt_volume.config_iso` must be created again, while the system disk stays, nothing rebuilds the file and the upload fails.
  - Then replace the build with the volume: `-replace` on that VM's `terraform_data.config_iso`. This worked on a real cluster.
