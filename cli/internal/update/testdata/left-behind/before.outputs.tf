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
  description = "The DNS records the cluster needs: create them at your DNS provider."
  value       = module.cluster.dns_records
}
