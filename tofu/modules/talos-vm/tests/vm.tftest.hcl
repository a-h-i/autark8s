# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# Unit tests for the talos-vm module, with a mocked libvirt provider. VM objects
# are shaped like the topology module's `vms` output.

mock_provider "libvirt" {
  # A running domain's numeric id changes on every start; its uuid doesn't.
  mock_resource "libvirt_domain" {
    defaults = {
      id   = 42
      uuid = "6f1c0a8e-0000-4000-8000-000000000001"
    }
  }
}

variables {
  talos_iso      = { pool = "p1", name = "talos-t.iso" }
  machine_config = "version: v1alpha1\n"
  libvirt_uri    = "qemu:///system"
  build_dir      = "/nonexistent/build"
  bridge         = "br-t"
  network        = "t-out"
  mtu            = 1400
}

run "worker" {
  command = plan

  variables {
    vm = {
      name         = "t-w-1", host = "h1", role = "worker", ip = "10.99.0.21", mac = "52:54:00:99:00:21", out_mac = "52:54:00:98:00:21"
      vcpu         = 2, memory_mib = 4096, cpu_shares = 1024, preallocate_memory = false
      vcpu_pins    = ["4,5,6,7", "4,5,6,7"], emulator_cpuset = "4,5,6,7"
      storage_pool = "p1", system_disk_gib = 20, data_disks = { data = { gib = 20, storage_pool = "p1", format = "qcow2" } }
      labels       = {}, taints = []
      disk_format  = "qcow2", iso_pool = "p1"
    }
  }

  # 2. A shared VM floats every vCPU over the shared cores.
  assert {
    condition     = [for p in libvirt_domain.this.cpu_tune.vcpu_pin : p.cpu_set] == ["4-7", "4-7"]
    error_message = "Every vCPU of a shared VM must be pinned to the shared cpuset, in libvirt's canonical form."
  }

  assert {
    condition = alltrue([
      for d in libvirt_domain.this.devices.disks : d.driver.type == "qcow2" && d.driver.cache == null if d.device == "disk"
    ]) && libvirt_volume.system[0].name == "t-w-1-system.qcow2"
    error_message = "qcow2 disks keep their driver and their .qcow2 name."
  }

  # 3. Without preallocation the VM has no memory backing, so nothing is locked or allocated at start.
  assert {
    condition     = libvirt_domain.this.memory_backing == null
    error_message = "A VM without preallocate_memory must have no memory backing."
  }

  # 4. Disks: system, then data disks by name; then the Talos ISO and the config ISO.
  assert {
    condition     = [for d in libvirt_domain.this.devices.disks : d.serial if d.serial != null] == ["system", "data"]
    error_message = "The disk serials must be system, then data."
  }
  assert {
    condition = [
      for d in libvirt_domain.this.devices.disks : d.source.volume.volume if d.device == "cdrom"
    ] == ["talos-t.iso", "t-w-1-config.iso"]
    error_message = "There must be two CD-ROMs: the Talos ISO, then t-w-1-config.iso."
  }

  # libvirt reports an ISO file's format as `iso`; declaring `raw` makes the
  # provider see an inconsistent result after apply.
  assert {
    condition     = libvirt_volume.config_iso.target.format.type == "iso"
    error_message = "The config ISO volume must declare format iso."
  }
  # A volume the provider fills is replaced when its content changes, and a running VM keeps the old file.
  assert {
    condition     = libvirt_volume.config_iso.create == null && libvirt_volume.config_iso.capacity == 512 * 1024
    error_message = "The config ISO volume must be made empty, with 512 KiB."
  }

  # 5. The NIC.
  assert {
    condition = (
      length(libvirt_domain.this.devices.interfaces) == 2 &&
      libvirt_domain.this.devices.interfaces[0].mac.address == "52:54:00:99:00:21" &&
      libvirt_domain.this.devices.interfaces[0].source.bridge.bridge == "br-t" &&
      libvirt_domain.this.devices.interfaces[0].source.network == null &&
      libvirt_domain.this.devices.interfaces[0].mtu.size == 1400
    )
    error_message = "The first interface is the node NIC: the VM's MAC, the host bridge and MTU 1400."
  }
  assert {
    condition = (
      libvirt_domain.this.devices.interfaces[1].mac.address == "52:54:00:98:00:21" &&
      libvirt_domain.this.devices.interfaces[1].source.network.network == "t-out" &&
      libvirt_domain.this.devices.interfaces[1].source.bridge == null &&
      libvirt_domain.this.devices.interfaces[1].mtu.size == 1400
    )
    error_message = "The second interface is the way-out NIC: the VM's way-out MAC, the libvirt network and MTU 1400."
  }
  assert {
    condition     = output.interfaces == [{ bridge = "br-t", network = null }, { bridge = null, network = "t-out" }]
    error_message = "output.interfaces lists the node NIC's bridge, then the way-out NIC's libvirt network."
  }

  # 6. A worker's system disk is libvirt_volume.system.
  assert {
    condition     = length(libvirt_volume.system) == 1 && length(libvirt_volume.system_controlplane) == 0
    error_message = "A worker gets libvirt_volume.system, not system_controlplane."
  }

  # 7. Data disk size.
  assert {
    condition     = libvirt_volume.data["data"].capacity == 20 * 1073741824
    error_message = "The data volume must be 20 GiB."
  }

  # Without ACPI, q35's PCIe root ports don't work, and the virtio NIC and
  # guest agent channel behind them never appear in the guest.
  assert {
    condition     = libvirt_domain.this.features.acpi == true && libvirt_domain.this.features.apic != null
    error_message = "The domain must enable ACPI and APIC."
  }

  # Replacing a VM shuts the guest down first, so Talos unmounts its volumes and
  # nothing written but not yet flushed is lost.
  assert {
    condition     = libvirt_domain.this.destroy.shutdown.timeout == 300
    error_message = "Destroying the domain must shut the guest down first, waiting up to 300 s."
  }
  assert {
    condition     = libvirt_domain.this.update.shutdown.timeout == 300
    error_message = "Updating the domain must shut the guest down first, waiting up to 300 s."
  }

  # The VM's identity for other modules is its uuid, which survives restarts.
  # The numeric id changes on every start, so a plan after a restart would
  # show a change.
  assert {
    condition     = output.domain_id == "6f1c0a8e-0000-4000-8000-000000000001"
    error_message = "domain_id must be the domain's uuid, not its runtime id."
  }

  # No memory balloon. libvirt adds a virtio one unless told not to, and
  # it would let the host take memory from a running node.
  assert {
    condition     = try(libvirt_domain.this.devices.mem_balloon.model, null) == "none"
    error_message = "The domain must have no memory balloon (model none)."
  }

  # 8. BIOS boot on q35: the empty system disk first, then the Talos ISO.
  assert {
    condition     = [for b in libvirt_domain.this.os.boot_devices : b.dev] == ["hd", "cdrom"] && libvirt_domain.this.os.type_machine == "q35"
    error_message = "Boot order must be hd, cdrom on q35."
  }
}

run "controlplane" {
  command = plan

  variables {
    vm = {
      name         = "t-cp-1", host = "h1", role = "controlplane", ip = "10.99.0.10", mac = "52:54:00:99:00:10", out_mac = "52:54:00:98:00:10"
      vcpu         = 2, memory_mib = 4096, cpu_shares = 2048, preallocate_memory = true
      vcpu_pins    = ["2", "3"], emulator_cpuset = "4,5,6,7"
      storage_pool = "p1", system_disk_gib = 20, data_disks = {}
      labels       = {}, taints = []
      disk_format  = "qcow2", iso_pool = "p1"
    }
  }

  # 1. An exclusive VM: one core per vCPU; emulator threads on the shared cores.
  assert {
    condition = [
      for p in libvirt_domain.this.cpu_tune.vcpu_pin : { vcpu = p.vcpu, cpuset = p.cpu_set }
    ] == [{ vcpu = 0, cpuset = "2" }, { vcpu = 1, cpuset = "3" }]
    error_message = "vCPU 0 and 1 must be pinned to cores 2 and 3."
  }
  assert {
    condition     = libvirt_domain.this.cpu_tune.emulator_pin.cpu_set == "4-7"
    error_message = "The emulator threads must run on the shared cpuset, in libvirt's canonical form."
  }

  # Emulator and I/O threads run on the shared pool, so an exclusive
  # VM's cores run nothing but its vCPUs. Unpinned, libvirt lets the I/O thread
  # run on any host CPU, including another VM's exclusive cores.
  assert {
    condition = [
      for p in libvirt_domain.this.cpu_tune.io_thread_pin : { io_thread = p.io_thread, cpuset = p.cpu_set }
    ] == [{ io_thread = 1, cpuset = "4-7" }]
    error_message = "The I/O thread must be pinned to the shared cpuset."
  }

  # 3. Preallocation follows the host, and the memory is never locked.
  assert {
    condition     = libvirt_domain.this.memory_backing.memory_allocation.mode == "immediate"
    error_message = "A VM with preallocate_memory must allocate its memory at start."
  }
  assert {
    condition     = libvirt_domain.this.memory_backing.memory_locked == null
    error_message = "A VM's memory must not be locked."
  }

  # 6. A control plane's system disk is libvirt_volume.system_controlplane.
  assert {
    condition     = length(libvirt_volume.system_controlplane) == 1 && length(libvirt_volume.system) == 0
    error_message = "A control plane gets libvirt_volume.system_controlplane, not system."
  }
}

# libvirt rewrites a cpuset into sorted ranges ("0,1,2,3" becomes "0-3"), and the
# provider rejects a value that comes back different. The module hands libvirt
# the canonical form.
run "canonical_cpusets" {
  command = plan

  variables {
    vm = {
      name         = "t-w-2", host = "h1", role = "worker", ip = "10.99.0.22", mac = "52:54:00:99:00:22", out_mac = "52:54:00:98:00:22"
      vcpu         = 2, memory_mib = 2048, cpu_shares = 1024, preallocate_memory = false
      vcpu_pins    = ["5,0,2,1", "7"], emulator_cpuset = "0,1,2,5,6,9"
      storage_pool = "p1", system_disk_gib = 20, data_disks = {}
      labels       = {}, taints = []
      disk_format  = "qcow2", iso_pool = "p1"
    }
  }

  assert {
    condition     = [for p in libvirt_domain.this.cpu_tune.vcpu_pin : p.cpu_set] == ["0-2,5", "7"]
    error_message = "vCPU cpusets must be sorted, with consecutive cores as ranges."
  }
  assert {
    condition     = libvirt_domain.this.cpu_tune.emulator_pin.cpu_set == "0-2,5-6,9"
    error_message = "The emulator cpuset must be sorted, with consecutive cores as ranges."
  }
}

# On a logical pool the disks are raw LVM volumes; the config ISO goes in the
# host's ISO pool.
run "raw_disks" {
  command = plan

  variables {
    vm = {
      name         = "t-w-1", host = "h1", role = "worker", ip = "10.99.0.21", mac = "52:54:00:99:00:21", out_mac = "52:54:00:98:00:21"
      vcpu         = 2, memory_mib = 4096, cpu_shares = 1024, preallocate_memory = false
      vcpu_pins    = ["4,5,6,7", "4,5,6,7"], emulator_cpuset = "4,5,6,7"
      storage_pool = "vms", system_disk_gib = 20, data_disks = { data = { gib = 20, storage_pool = "vms", format = "raw" } }
      labels       = {}, taints = []
      disk_format  = "raw", iso_pool = "images"
    }
  }

  assert {
    condition = (
      libvirt_volume.system[0].name == "t-w-1-system" && libvirt_volume.system[0].target.format.type == "raw" &&
      libvirt_volume.data["data"].name == "t-w-1-data" && libvirt_volume.data["data"].target.format.type == "raw"
    )
    error_message = "Raw volumes are named <vm>-system and <vm>-<disk>, with format raw."
  }
  assert {
    condition = alltrue([
      for d in libvirt_domain.this.devices.disks : (
        d.driver.type == "raw" && d.driver.cache == "none" && d.driver.io == "native" && d.driver.discard == "unmap"
      ) if d.device == "disk"
    ])
    error_message = "Raw disks attach with cache=none, io=native and discard=unmap."
  }
  assert {
    condition     = libvirt_volume.config_iso.pool == "images"
    error_message = "The config ISO goes in the host's ISO pool."
  }
}
