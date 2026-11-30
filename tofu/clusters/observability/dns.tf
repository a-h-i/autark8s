# This Source Code Form is subject to the terms of the Mozilla Public
# License, v. 2.0. If a copy of the MPL was not distributed with this
# file, You can obtain one at https://mozilla.org/MPL/2.0/.

# This file is the root's DNS: replace it to use another DNS provider.

variable "dns_zone" {
  description = "The zone at INWX that holds the cluster's API name; it must exist."
  type        = string
  default     = "example.com"
}

# Credentials come from INWX_USERNAME, INWX_PASSWORD and, with two-factor login, INWX_SHARED_SECRET.
provider "inwx" {}

resource "inwx_nameserver_record" "cluster" {
  for_each = { for r in module.cluster.dns_records : "${r.name} ${r.type}" => r }

  domain  = var.dns_zone
  name    = each.value.name
  type    = each.value.type
  content = each.value.value
  ttl     = each.value.ttl

  lifecycle {
    precondition {
      condition     = each.value.name == var.dns_zone || endswith(each.value.name, ".${var.dns_zone}")
      error_message = "The record name ${each.value.name} is not in the zone ${var.dns_zone}: set dns_zone to the zone that holds it."
    }
  }
}
