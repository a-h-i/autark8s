output "kubeconfig_path" {
  value = module.cluster.kubeconfig_path
}

output "talosconfig_path" {
  value = module.cluster.talosconfig_path
}

output "control_plane_ips" {
  value = module.cluster.control_plane_ips
}

output "worker_ips" {
  value = module.cluster.worker_ips
}

output "cluster_name" {
  value = module.cluster.name
}

output "api_fqdn" {
  description = "The cluster's API name."
  value       = azurerm_dns_a_record.api.fqdn
}
