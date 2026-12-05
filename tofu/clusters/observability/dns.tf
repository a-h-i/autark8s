# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# This file is the root's DNS: replace it to use another DNS provider.

variable "dns_zone_id" {
  description = "The ID of the Route 53 hosted zone that holds the cluster's API name; it must exist."
  type        = string
  default     = "Z0123456789EXAMPLE"

  validation {
    condition     = can(regex("^Z[A-Z0-9]+$", var.dns_zone_id))
    error_message = "dns_zone_id is the hosted zone's ID (it starts with Z), not its name."
  }
}

# The Route 53 credentials, in this root's dns.sops.yaml.
data "sops_file" "dns" {
  source_file = "${path.module}/dns.sops.yaml"
}

# Route 53 is global; us-east-1 is the region its API is served from.
provider "aws" {
  region     = "us-east-1"
  access_key = data.sops_file.dns.data["access_key_id"]
  secret_key = data.sops_file.dns.data["secret_access_key"]
}

# One record set per name and type, with the values of every entry that shares them.
resource "aws_route53_record" "cluster" {
  for_each = { for r in module.cluster.dns_records : "${r.name} ${r.type}" => r... }

  zone_id = var.dns_zone_id
  name    = each.value[0].name
  type    = each.value[0].type
  ttl     = each.value[0].ttl
  records = sort([for r in each.value : r.value])
}
