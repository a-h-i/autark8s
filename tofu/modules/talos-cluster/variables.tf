# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

variable "cluster" {
  description = "The topology module's `cluster` output."
  type        = any
}

variable "vms" {
  description = "The topology module's `vms` output."
  type        = any
}

variable "machine_configs" {
  description = "Each VM's machine config, from the talos-config module."
  type        = map(string)
  sensitive   = true
}

variable "machine_secrets" {
  description = "The cluster's secrets in the provider's machine_secrets shape, from the talos-config module."
  type        = any
  sensitive   = true
}

variable "installer_image" {
  description = "The Image Factory installer image for the running Talos version."
  type        = string
}

variable "client_configuration" {
  description = "A short-lived Talos client certificate (autark8s-talosconfig --print-client-json). Never stored."
  type = object({
    ca_certificate     = string
    client_certificate = string
    client_key         = string
  })
  ephemeral = true
}

variable "vm_ids" {
  description = "The VMs' domain UUIDs (talos-vm's domain_id), keyed by name: talos_machine waits for the VMs. UUIDs survive restarts, so a restart doesn't show up in a plan."
  type        = map(string)
}
