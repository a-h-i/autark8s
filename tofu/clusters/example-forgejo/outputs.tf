# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

output "api_endpoint" {
  description = "The Kubernetes API endpoint."
  value       = module.cluster.api_endpoint
}

output "node_ips" {
  description = "Each node's address, keyed by VM name."
  value       = module.cluster.node_ips
}

output "schematic_id" {
  description = "The Image Factory schematic ID."
  value       = module.cluster.schematic_id
}

output "installer_image" {
  description = "The installer image for upgrades."
  value       = module.cluster.installer_image
}

output "dns_records" {
  description = "The DNS records the cluster needs."
  value       = module.cluster.dns_records
}
