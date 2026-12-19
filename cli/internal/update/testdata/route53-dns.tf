variable "dns_zone_id" {
  type    = string
  default = "Z1234567890"
}

data "sops_file" "dns" {
  source_file = "${path.module}/dns.sops.yaml"
}

provider "aws" {
  region = "us-east-1"
}

resource "aws_route53_record" "cluster" {
  zone_id = var.dns_zone_id
  name    = "api.ci.example.com"
  type    = "A"
}
