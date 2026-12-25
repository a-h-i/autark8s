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
  description = "The VM's Talos machine config, written to its config ISO at each change."
  type        = string
  sensitive   = true
}

variable "libvirt_uri" {
  description = "How libvirt on the VM's host is reached, from the host file. The config ISO is written there."
  type        = string

  validation {
    condition     = can(regex(local.uri_forms, var.libvirt_uri))
    error_message = "The host file of ${var.vm.name}'s host has a libvirt_uri that can't be used to write the VM's config ISO. Use qemu:///system, or qemu+ssh://[<user>@]<host>[:<port>]/system with no options but keyfile=<path> and knownhosts=<path>. A path has no spaces, quotes, %, $, +, &, # or ;."
  }
}

variable "build_dir" {
  description = "Folder (on tmpfs) where the config ISO is built, in a folder of its own that is removed once the ISO is written."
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
