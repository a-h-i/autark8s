# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# This file is the root's DNS: replace it to use another DNS provider.

variable "dns_zone_name" {
  description = "The Azure DNS zone that holds the cluster's API name; it must exist."
  type        = string
  default     = "infra.example.com"
}

variable "dns_resource_group" {
  description = "The resource group of that zone."
  type        = string
  default     = "example-dns"
}

# The service principal that may change the zone, in this root's dns.sops.yaml.
data "sops_file" "dns" {
  source_file = "${path.module}/dns.sops.yaml"
}

# It registers no resource providers: the service principal only changes DNS records.
provider "azurerm" {
  features {}
  resource_provider_registrations = "none"
  tenant_id                       = data.sops_file.dns.data["tenant_id"]
  subscription_id                 = data.sops_file.dns.data["subscription_id"]
  client_id                       = data.sops_file.dns.data["client_id"]
  client_secret                   = data.sops_file.dns.data["client_secret"]
}

# One A record per name, with the values of every entry that shares it.
resource "azurerm_dns_a_record" "cluster" {
  for_each = { for r in module.cluster.dns_records : "${r.name} ${r.type}" => r... }

  # Azure names a record relative to its zone.
  name                = trimsuffix(each.value[0].name, ".${var.dns_zone_name}")
  zone_name           = var.dns_zone_name
  resource_group_name = var.dns_resource_group
  ttl                 = each.value[0].ttl
  records             = sort([for r in each.value : r.value])

  lifecycle {
    precondition {
      condition     = each.value[0].type == "A" && endswith(each.value[0].name, ".${var.dns_zone_name}")
      error_message = "${each.value[0].name} (${each.value[0].type}) must be an A record under ${var.dns_zone_name}."
    }
  }
}
