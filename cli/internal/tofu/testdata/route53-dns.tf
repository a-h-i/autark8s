# This file is the root's DNS: replace it to use another DNS provider.

variable "dns_zone_id" {
  description = "The ID of the Route 53 hosted zone that holds the cluster's API name; it must exist."
  type        = string
  default     = "Z1234567890"
}

data "sops_file" "dns" {
  source_file = "${path.module}/dns.sops.yaml"
}

provider "aws" {
  region     = "us-east-1"
  access_key = data.sops_file.dns.data["access_key_id"]
  secret_key = data.sops_file.dns.data["secret_access_key"]
}

resource "aws_route53_record" "cluster" {
  for_each = { for r in module.cluster.dns_records : "${r.name} ${r.type}" => r... }

  zone_id = var.dns_zone_id
  name    = each.value[0].name
  type    = each.value[0].type
  ttl     = each.value[0].ttl
  records = sort([for r in each.value : r.value])
}
