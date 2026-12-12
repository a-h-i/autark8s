// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package component

import "github.com/a-h-i/autark8s/cli/internal/kustomization"

var certManagerRoute53 = Component{
	Name:    "infra:cert-manager:route53",
	Summary: "The issuer letsencrypt-dns01: Let's Encrypt certificates, proven through AWS Route 53",
	Entries: map[string][]kustomization.Entry{"configs": {
		{List: "resources", Value: "../../autark8s/configs/letsencrypt-dns01"},
		{List: "resources", Value: "cert-manager-route53.sops.yaml", Comment: "The IAM user's keys for the DNS-01 solver."},
		{List: "components", Value: "../../autark8s/configs/letsencrypt-dns01/provider/route53"},
	}},
	Secrets: []Secret{{File: "kubernetes/%s/configs/cert-manager-route53.sops.yaml", Name: "cert-manager/cert-manager-route53", Keys: "access_key_id secret_access_key"}},
}

var certManagerAzureDNS = Component{
	Name:    "infra:cert-manager:azure-dns",
	Summary: "The issuer letsencrypt-dns01: Let's Encrypt certificates, proven through Azure DNS",
	Entries: map[string][]kustomization.Entry{"configs": {
		{List: "resources", Value: "../../autark8s/configs/letsencrypt-dns01"},
		{List: "resources", Value: "cert-manager-azure-dns.sops.yaml", Comment: "The service principal's secret for the DNS-01 solver."},
		{List: "components", Value: "../../autark8s/configs/letsencrypt-dns01/provider/azure-dns"},
	}},
	Secrets: []Secret{{File: "kubernetes/%s/configs/cert-manager-azure-dns.sops.yaml", Name: "cert-manager/cert-manager-azure-dns", Keys: "client_secret"}},
}

var certManagerSelfSigned = Component{
	Name:    "infra:cert-manager:selfsigned",
	Summary: "A self-signed issuer, for a cluster that serves nothing to the outside",
	Entries: map[string][]kustomization.Entry{"configs": {
		{List: "resources", Value: "../../autark8s/configs/selfsigned-issuer"},
	}},
}
