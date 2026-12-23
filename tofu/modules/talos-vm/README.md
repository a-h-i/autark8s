# talos-vm

One libvirt VM for a Talos node, with its disks and its first-boot config ISO.

- **Inputs:** one element of the topology module's `vms`, the factory ISO volume (`talos_iso`), the machine config, a build folder on tmpfs, the node bridge, the way-out libvirt network and the MTU.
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
- **Config ISO:** `build-iso.sh` writes `config.yaml` into an ISO labelled `metal-iso`, under `<build_dir>/<vm>/`. A `local-exec` passes the config in the environment variable `TALOS_CONFIG`. The ISO is uploaded once as `<vm>-config.iso`.
- **CPU and memory:** host-passthrough CPU, `cpu_tune` shares and pinning from the topology, one I/O thread for every virtio disk, and memory allocated in full at start unless the host turns it off. Memory is never locked.
- **NICs:** two virtio NICs at `var.mtu` (the topology module sets 1400). The node NIC is on `var.bridge` (a host bridge) with `vm.mac`; the way-out NIC is on `var.network` (a libvirt network) with `vm.out_mac`. A bridge that only a libvirt network creates must be attached through that network: at boot, libvirt autostarts VMs before its network daemon has started, so the bridge isn't there yet.
- **Clean shutdown on update:** a change to the domain stops the guest first, and the provider forces it off after 30 s, so `update.shutdown` waits up to 300 s.
- **CPU pinning:** each vCPU's pin, the emulator threads and the I/O thread follow the topology. Emulator and I/O threads always go to the shared cores, so an exclusive VM's cores run nothing but its vCPUs.
- **Other devices:** the guest agent channel, a serial console and a virtio RNG. No memory balloon: libvirt adds one unless its model is `none`, and it would let the host take memory from a running node.
- **Clean shutdown on destroy:** replacing or destroying the VM first shuts the guest down through ACPI, and waits up to 300 s (`destroy.shutdown`). Talos then unmounts its volumes, so writes not yet flushed aren't lost. Without it, a replace powers the VM off hard.
- **Restarts:** provider 0.9.9 restarts a running VM for any "in-place" domain change. Read every domain change in a plan as a restart.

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
  - the system disk's address for each role, and the data disk's size;
  - ACPI and APIC, the 300 s clean shutdown, `domain_id` as the UUID, and the boot order.
- **`mise-tasks/tests/manage-clusters/build-iso`:** the ISO's label is `metal-iso` and it holds `config.yaml`; nothing else is left behind; an empty config is refused. It skips without `xorriso`.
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
