# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

locals {
  gib = 1073741824

  # A qcow2 file is named for its format; an LVM volume has no extension.
  suffix        = { qcow2 = ".qcow2", raw = "" }
  system_volume = "${var.vm.name}-system${local.suffix[var.vm.disk_format]}"
  # Raw LVM volumes bypass the host's page cache.
  drivers = {
    qcow2 = { name = "qemu", type = "qcow2", io_thread = 1 }
    raw   = { name = "qemu", type = "raw", io_thread = 1, cache = "none", io = "native", discard = "unmap" }
  }
  data_names = sort(keys(var.vm.data_disks))

  # virtio targets: vda is the system disk, data disks follow in name order.
  data_targets = { for i, d in local.data_names : d => "vd${substr("bcdefghijklmnopqrstuvwxyz", i, 1)}" }

  volume_ids = [
    for v in concat(libvirt_volume.system, libvirt_volume.system_controlplane, values(libvirt_volume.data)) : sha256(v.key)
  ]

  # libvirt stores a cpuset in canonical form: sorted, consecutive cores as
  # ranges ("0,1,2,3" becomes "0-3"). The provider rejects a value that comes
  # back different, so hand libvirt the canonical form. Cores are sorted as
  # zero-padded strings, because sort() compares strings.
  cpusets = distinct(concat(var.vm.vcpu_pins, [var.vm.emulator_cpuset]))
  cpuset_cores = {
    for s in local.cpusets : s => [
      for c in sort([for x in split(",", s) : format("%05d", tonumber(trimspace(x)))]) : tonumber(c)
    ]
  }
  # For each core that starts a run, the last core of that run.
  cpuset_canonical = {
    for s, cores in local.cpuset_cores : s => join(",", [
      for i, c in cores : (
        c == [for j in range(i, length(cores)) : cores[j] if try(cores[j + 1], -2) != cores[j] + 1][0]
        ? tostring(c)
        : "${c}-${[for j in range(i, length(cores)) : cores[j] if try(cores[j + 1], -2) != cores[j] + 1][0]}"
      ) if try(cores[i - 1], -2) != c - 1
    ])
  }
}

# Each disk's volume is overwritten before it is deleted, since the next volume on its extents could read it.

# The system disk. A control plane's carries etcd, and has its own address, so a
# plan shows which of the two it deletes.
resource "libvirt_volume" "system" {
  count = var.vm.role == "worker" ? 1 : 0

  name     = local.system_volume
  pool     = var.vm.storage_pool
  capacity = var.vm.system_disk_gib * local.gib
  target = {
    format = { type = var.vm.disk_format }
  }

  provisioner "local-exec" {
    when    = destroy
    command = "\"$OVERWRITE_VOLUME\" overwrite"
    environment = {
      OVERWRITE_VOLUME = "${path.module}/overwrite-volume.sh"
      HOST_FILE        = "${path.root}/.terraform/volume-hosts/${sha256(self.key)}"
      KEY              = self.key
      POOL             = self.pool
      VOLUME           = self.name
      FORMAT           = self.target.format.type
    }
  }
}

resource "libvirt_volume" "system_controlplane" {
  count = var.vm.role == "controlplane" ? 1 : 0

  name     = local.system_volume
  pool     = var.vm.storage_pool
  capacity = var.vm.system_disk_gib * local.gib
  target = {
    format = { type = var.vm.disk_format }
  }

  provisioner "local-exec" {
    when    = destroy
    command = "\"$OVERWRITE_VOLUME\" overwrite"
    environment = {
      OVERWRITE_VOLUME = "${path.module}/overwrite-volume.sh"
      HOST_FILE        = "${path.root}/.terraform/volume-hosts/${sha256(self.key)}"
      KEY              = self.key
      POOL             = self.pool
      VOLUME           = self.name
      FORMAT           = self.target.format.type
    }
  }
}

# Data disks survive VM recreation.
resource "libvirt_volume" "data" {
  for_each = var.vm.data_disks

  name     = "${var.vm.name}-${each.key}${local.suffix[each.value.format]}"
  pool     = each.value.storage_pool
  capacity = each.value.gib * local.gib
  target = {
    format = { type = each.value.format }
  }

  provisioner "local-exec" {
    when    = destroy
    command = "\"$OVERWRITE_VOLUME\" overwrite"
    environment = {
      OVERWRITE_VOLUME = "${path.module}/overwrite-volume.sh"
      HOST_FILE        = "${path.root}/.terraform/volume-hosts/${sha256(self.key)}"
      KEY              = self.key
      POOL             = self.pool
      VOLUME           = self.name
      FORMAT           = self.target.format.type
    }
  }
}

resource "libvirt_domain" "this" {
  name        = var.vm.name
  type        = "kvm"
  vcpu        = var.vm.vcpu
  memory      = var.vm.memory_mib
  memory_unit = "MiB"
  io_threads  = 1
  autostart   = true
  running     = true

  # Replacing, updating or destroying the VM shuts the guest down first (ACPI),
  # so Talos unmounts its volumes cleanly. A hard power-off loses writes still in
  # the page cache. Experimental in provider 0.9.9.
  destroy = {
    shutdown = {
      timeout = 300
    }
  }
  update = {
    shutdown = {
      timeout = 300
    }
  }

  # The provider adds no default features. Without ACPI, q35's PCIe root ports
  # don't work, and the virtio NIC and guest agent channel never appear.
  features = {
    acpi = true
    apic = {}
  }

  # The guest's memory is allocated in full at start, and never locked: a lock also
  # keeps every stack QEMU maps resident in full.
  memory_backing = var.vm.preallocate_memory ? {
    memory_allocation = { mode = "immediate" }
  } : null

  cpu = {
    mode = "host-passthrough"
  }

  cpu_tune = {
    shares       = var.vm.cpu_shares
    vcpu_pin     = [for i, set in var.vm.vcpu_pins : { vcpu = i, cpu_set = local.cpuset_canonical[set] }]
    emulator_pin = { cpu_set = local.cpuset_canonical[var.vm.emulator_cpuset] }
    # The I/O thread runs on the shared pool with the emulator.
    io_thread_pin = [{ io_thread = 1, cpu_set = local.cpuset_canonical[var.vm.emulator_cpuset] }]
  }

  # BIOS boot (no EFI firmware): the empty system disk first, so the Talos ISO
  # boots once and installs onto it.
  os = {
    type         = "hvm"
    type_machine = "q35"
    boot_devices = [{ dev = "hd" }, { dev = "cdrom" }]
  }

  devices = {
    disks = concat(
      [{
        device = "disk"
        serial = "system"
        target = { dev = "vda", bus = "virtio" }
        driver = local.drivers[var.vm.disk_format]
        source = { volume = { pool = var.vm.storage_pool, volume = local.system_volume } }
      }],
      [for d in local.data_names : {
        device = "disk"
        serial = d
        target = { dev = local.data_targets[d], bus = "virtio" }
        driver = local.drivers[var.vm.data_disks[d].format]
        source = { volume = { pool = var.vm.data_disks[d].storage_pool, volume = libvirt_volume.data[d].name } }
      }],
      [{
        device    = "cdrom"
        read_only = true
        target    = { dev = "sda", bus = "sata" }
        source    = { volume = { pool = var.talos_iso.pool, volume = var.talos_iso.name } }
      }],
      [{
        device    = "cdrom"
        read_only = true
        target    = { dev = "sdb", bus = "sata" }
        source    = { volume = { pool = var.vm.iso_pool, volume = libvirt_volume.config_iso.name } }
      }],
    )

    interfaces = [
      {
        source = { bridge = { bridge = var.bridge } }
        mac    = { address = var.vm.mac }
        model  = { type = "virtio" }
        mtu    = { size = var.mtu }
      },
      {
        source = { network = { network = var.network } }
        mac    = { address = var.vm.out_mac }
        model  = { type = "virtio" }
        mtu    = { size = var.mtu }
      },
    ]

    channels = [{
      source = { unix = { mode = "bind" } }
      target = { virt_io = { name = "org.qemu.guest_agent.0" } }
    }]

    # Serial console: libvirt allocates the pty itself, and the provider wants a
    # pty path if a source is given, so none is.
    serials = [{
      target = { port = 0 }
    }]

    # No memory balloon, so the host can't take memory from a running
    # node. libvirt adds a virtio balloon unless the model is `none`.
    mem_balloon = {
      model = "none"
    }

    rngs = [{
      model   = "virtio"
      backend = { random = "/dev/urandom" }
    }]
  }

  # The VM never starts before its config ISO is written.
  depends_on = [libvirt_volume.system, libvirt_volume.system_controlplane, terraform_data.config_iso]
}
