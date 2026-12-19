# dns.tf's provider and its sops_file stay, so OpenTofu can read what the removed blocks forget.
data "sops_file" "dns" {
  source_file = "${path.module}/dns.sops.yaml"
}
provider "aws" {
  region     = "us-east-1"
  access_key = data.sops_file.dns.data["access_key_id"]
  secret_key = data.sops_file.dns.data["secret_access_key"]
}

removed {
  from = aws_route53_record.cluster

  lifecycle {
    destroy = false
  }
}
