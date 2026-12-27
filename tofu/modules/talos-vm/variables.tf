# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

variable "vm" {
  description = "One element of the topology module's `vms` output. Extra attributes are ignored."
  type = object({
    name               = string
    role               = string
    ip                 = string
    mac                = string
    out_mac            = string
    vcpu               = number
    memory_mib         = number
    cpu_shares         = number
    preallocate_memory = bool
    vcpu_pins          = list(string)
    emulator_cpuset    = string
    storage_pool       = string
    iso_pool           = string
    disk_format        = string
    system_disk_gib    = number
    data_disks = map(object({
      gib          = number
      storage_pool = string
      format       = string
    }))
  })
}

variable "talos_iso" {
  description = "The factory ISO volume on the VM's host."
  type = object({
    pool = string
    name = string
  })
}

variable "machine_config" {
  description = "The VM's Talos machine config, written to its config ISO for first boot."
  type        = string
  sensitive   = true
}

variable "libvirt_uri" {
  description = "How libvirt on the VM's host is reached, from the host file. A worker's system disk is overwritten over it before it is deleted."
  type        = string
}

variable "build_dir" {
  description = "Folder (on tmpfs) where the config ISO is built, in <build_dir>/<vm>/."
  type        = string
}

variable "bridge" {
  description = "Host bridge for the VM's node NIC (for example br-local-2 or br-vlan4000, built by Ansible)."
  type        = string
}

variable "network" {
  description = "Name of the libvirt network for the VM's way-out NIC. Pass the network resource's name, so OpenTofu creates it before the domains and removes it after them."
  type        = string
}

variable "mtu" {
  description = "MTU of both NICs."
  type        = number
}
