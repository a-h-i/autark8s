# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

variable "project_dir" {
  description = "The project's root folder, which holds topology/, talos/ and autark8s.yaml."
  type        = string
}

variable "cluster" {
  description = "Name of the cluster: reads topology/clusters/<cluster>.yaml and talos/<cluster>/ under project_dir."
  type        = string
}

variable "talos_client" {
  description = "Short-lived Talos client certificate from autark8s-talosconfig --print-client-json."
  type = object({
    ca_certificate     = string
    client_certificate = string
    client_key         = string
  })
  ephemeral = true
}

variable "vm_ids" {
  description = "The VMs' domain UUIDs, keyed by VM name, from every cluster-host module: Talos waits for the VMs."
  type        = map(string)
}
