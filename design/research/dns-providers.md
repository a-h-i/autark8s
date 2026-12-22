# DNS providers

What Azure DNS and Route 53 return that the DNS code relies on. Checked on 2026-12-19.

- **A zone's name servers come as FQDNs with a trailing dot,** the form the OpenTofu resources' `name_servers` carry: Azure DNS gives `ns1-01.azure-dns.com.` and its three sisters, Route 53 `ns-<n>.awsdns-<m>.<tld>.`. The drivers pass them through (`describe` in `adi/drivers/azure/zones.go` and `adi/drivers/route53/zones.go`), so a delegation an adopter's `dns.tf` wrote from `name_servers` equals what the driver lists, and sync marks it. V (as built): `adi/drivers/azure/cloud_test.go` and `adi/drivers/route53/cloud_test.go` fixtures, and the live takeover tests `cli/internal/dns/live_azure_takeover_test.go` and `live_route53_test.go`
