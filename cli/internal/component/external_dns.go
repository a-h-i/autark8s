// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package component

import "github.com/a-h-i/autark8s/cli/internal/kustomization"

var externalDNSRoute53 = Component{
	Name:    "infra:external-dns:route53",
	Summary: "external-dns writes the cluster's DNS records to AWS Route 53",
	Entries: map[string][]kustomization.Entry{"controllers": {
		{List: "resources", Value: "../../autark8s/controllers/external-dns"},
		{List: "resources", Value: "external-dns-aws.sops.yaml", Comment: "The IAM user's keys external-dns writes records with."},
		{List: "components", Value: "../../autark8s/controllers/external-dns/provider/route53"},
	}},
	Secrets: []Secret{{File: "kubernetes/%s/controllers/external-dns-aws.sops.yaml", Name: "external-dns/external-dns-aws", Keys: "access_key_id secret_access_key"}},
}

var externalDNSAzureDNS = Component{
	Name:    "infra:external-dns:azure-dns",
	Summary: "external-dns writes the cluster's DNS records to Azure DNS",
	Entries: map[string][]kustomization.Entry{"controllers": {
		{List: "resources", Value: "../../autark8s/controllers/external-dns"},
		{List: "resources", Value: "external-dns-azure.sops.yaml", Comment: "Azure's config file for external-dns (azure.json)."},
		{List: "components", Value: "../../autark8s/controllers/external-dns/provider/azure-dns"},
	}},
	Secrets: []Secret{{File: "kubernetes/%s/controllers/external-dns-azure.sops.yaml", Name: "external-dns/external-dns-azure", Keys: "azure.json"}},
}
