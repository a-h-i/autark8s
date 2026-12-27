# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

variable "cluster" {
  description = "The topology module's `cluster` output."
  type        = any
}

variable "host" {
  description = "One element of the topology module's `hosts` output: the host this module builds on."
  type = object({
    name        = string
    iso_pool    = string
    libvirt_uri = string
  })
}

variable "vms" {
  description = "The topology module's `vms` output. Only the VMs on var.host are built."
  type        = any
}

variable "machine_configs" {
  description = "Each VM's machine config, keyed by VM name, from the talos-config module."
  type        = map(string)
  sensitive   = true
}

variable "factory_iso_url" {
  description = "The Image Factory ISO URL for the cluster's Talos version and extensions."
  type        = string
}

variable "build_dir" {
  description = "Folder on tmpfs for config ISOs ($XDG_RUNTIME_DIR/autark8s/<cluster>/build)."
  type        = string
}
