// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"strings"
	"testing"
)

const (
	settingsHead = "observability: { ingest: { url: https://ingest.example.com/acme } }\nrepo: { url: \"ssh://git@git.example.com:2222/o/p\" }\n"
	leIssuer     = "certificates: { issuers: { letsencrypt-dns01: { acme: { server: https://acme-v02.api.letsencrypt.org/directory, email: admin@example.com, challenge: dns01 } } } }\n"
	dnsVarsFile  = "kubernetes/settings/dns-vars.yaml"
	letsencrypt  = "../../autark8s/configs/letsencrypt-dns01"
	varsFile     = "kubernetes/t/cluster-vars.yaml"
)

// domainProject is the cluster t with the project's autark8s.yaml lines as given.
func domainProject(t *testing.T, dnsLines string) string {
	t.Helper()
	root := newProject(t, node)
	write(t, root, "autark8s.yaml", settingsHead+dnsLines)
	return root
}

func forError(t *testing.T, root string) string {
	t.Helper()
	_, err := For(root, "t", nil)
	if err == nil {
		t.Fatal("For refused nothing")
	}
	return err.Error()
}

func TestForWritesTheDomainAndTheACMEAddressIntoClusterVars(t *testing.T) {
	root := domainProject(t, "dns: { infra: { zone: infra.example.com } }\n"+leIssuer)
	sync(t, root)
	got := read(t, root, varsFile)
	for _, line := range []string{"  DNS_DOMAIN: infra.example.com\n", "  ACME_EMAIL: admin@example.com\n", "  CLUSTER_NAME: t\n"} {
		if !strings.Contains(got, line) {
			t.Errorf("cluster-vars.yaml lacks %q:\n%s", line, got)
		}
	}
}

func TestForWritesNoACMEAddressWhenNoneIsStatedAndTheClusterIsSelfSigned(t *testing.T) {
	root := domainProject(t, "dns: { infra: { zone: infra.example.com } }\n")
	write(t, root, "topology/clusters/t.yaml", "name: t\nid: 7\nnode_pools:\n  workers:\n    role: worker\n    nodes:\n      "+node+"\ntelemetry: { signals: [metrics, logs, audit] }\ncertificates: { issuers: [selfsigned] }\n")
	write(t, root, "kubernetes/t/configs/kustomization.yaml", "kind: Kustomization\nresources: []\n")
	sync(t, root)
	got := read(t, root, varsFile)
	if !strings.Contains(got, "  DNS_DOMAIN: infra.example.com\n") || strings.Contains(got, "ACME_EMAIL") {
		t.Errorf("cluster-vars.yaml:\n%s", got)
	}
}

func TestForRefusesRetiredSelfSignedComponent(t *testing.T) {
	root := domainProject(t, "dns: { infra: { zone: infra.example.com } }\n")
	write(t, root, "topology/clusters/t.yaml", "name: t\nid: 7\nnode_pools:\n  workers:\n    role: worker\n    nodes:\n      "+node+"\ntelemetry: { signals: [metrics, logs, audit] }\n")
	write(t, root, "kubernetes/t/configs/kustomization.yaml", "kind: Kustomization\nresources:\n  - ../../autark8s/configs/selfsigned-issuer\n")
	msg := forError(t, root)
	for _, want := range []string{"configs/selfsigned-issuer", "certificates.issuers", "topology/clusters/t.yaml", "autark8s update"} {
		if !strings.Contains(msg, want) {
			t.Errorf("refusal %q missing %q", msg, want)
		}
	}
}

func TestForRefusesAClusterInAProjectThatStatesNoInfraZone(t *testing.T) {
	root := domainProject(t, "")
	msg := forError(t, root)
	if !strings.Contains(msg, "dns.infra.zone") || !strings.Contains(msg, "autark8s.yaml") {
		t.Errorf("the message doesn't say what to state: %s", msg)
	}
}

func TestForRefusesAHandSetValueInDNSVars(t *testing.T) {
	for _, key := range []string{"DNS_DOMAIN", "ACME_EMAIL"} {
		t.Run(key, func(t *testing.T) {
			root := domainProject(t, "dns: { infra: { zone: infra.example.com } }\n"+leIssuer)
			write(t, root, dnsVarsFile, "apiVersion: v1\nkind: ConfigMap\nmetadata: { name: dns-vars }\ndata:\n  "+key+": x.example.com\n  AWS_REGION: eu-west-1\n")
			msg := forError(t, root)
			if !strings.Contains(msg, "remove "+key+" from "+dnsVarsFile) {
				t.Errorf("the message doesn't say what to remove: %s", msg)
			}
		})
	}
}

func TestForAcceptsDNSVarsThatKeepOnlyAWSRegion(t *testing.T) {
	root := domainProject(t, "dns: { infra: { zone: infra.example.com } }\n"+leIssuer)
	write(t, root, dnsVarsFile, "apiVersion: v1\nkind: ConfigMap\nmetadata: { name: dns-vars }\ndata:\n  AWS_REGION: eu-west-1\n")
	sync(t, root)
}

func TestForRefusesAnACMEIssuerWithoutAnACMEAddress(t *testing.T) {
	root := domainProject(t, "dns: { infra: { zone: infra.example.com } }\n")
	write(t, root, "kubernetes/t/configs/kustomization.yaml", "kind: Kustomization\nresources:\n  - "+letsencrypt+"\n")
	if msg := forError(t, root); !strings.Contains(msg, "certificates.issuers.letsencrypt-dns01") {
		t.Errorf("the message doesn't say what to state: %s", msg)
	}
}

func TestForRefusesLegacyClusterWithoutACMEEmailEvenWhenTopologyNamesUnknownIssuer(t *testing.T) {
	root := domainProject(t, "dns: { infra: { zone: infra.example.com } }\n")
	write(t, root, "topology/clusters/t.yaml", "name: t\nid: 7\nnode_pools:\n  workers:\n    role: worker\n    nodes:\n      "+node+"\ntelemetry: { signals: [metrics, logs, audit] }\ncertificates: { issuers: [letsencrypt-dns01] }\n")
	write(t, root, "kubernetes/t/configs/kustomization.yaml", "kind: Kustomization\nresources:\n  - "+letsencrypt+"\n")
	if msg := forError(t, root); !strings.Contains(msg, "certificates.issuers.letsencrypt-dns01.acme.email") {
		t.Errorf("expected missing ACME email refusal first, got: %s", msg)
	}
}

func TestForAllowsLegacyClusterWithACMEEmailAlongsideCustomIssuers(t *testing.T) {
	certs := "certificates:\n  issuers:\n    letsencrypt-dns01: { acme: { server: https://acme-v02.api.letsencrypt.org/directory, email: admin@example.com, challenge: dns01 } }\n    company-ca: { acme: { server: https://acme.corp.internal:8443/acme/acme/directory, challenge: dns01 } }\n"
	root := domainProject(t, "dns: { infra: { zone: infra.example.com } }\n"+certs)
	write(t, root, "kubernetes/t/configs/kustomization.yaml", "kind: Kustomization\nresources:\n  - "+letsencrypt+"\n")
	p := sync(t, root)
	if !p.HasACMEIssuers || len(p.WaitingACMEIssuers) != 0 {
		t.Errorf("HasACMEIssuers=%v WaitingACMEIssuers=%v, want true and empty on legacy v0.1 cluster", p.HasACMEIssuers, p.WaitingACMEIssuers)
	}
	if got := read(t, root, varsFile); !strings.Contains(got, "  ACME_EMAIL: admin@example.com\n") {
		t.Errorf("cluster-vars.yaml lacks ACME_EMAIL:\n%s", got)
	}
}

func TestForRefusesNonProductionServerOnHandListedCluster(t *testing.T) {
	root := domainProject(t, "dns: { infra: { zone: infra.example.com } }\ncertificates: { issuers: { letsencrypt-dns01: { acme: { server: https://acme-staging-v02.api.letsencrypt.org/directory, email: admin@example.com, challenge: dns01 } } } }\n")
	write(t, root, "kubernetes/t/configs/kustomization.yaml", "kind: Kustomization\nresources:\n  - "+letsencrypt+"\n")
	msg := forError(t, root)
	if !strings.Contains(msg, "set it to https://acme-v02.api.letsencrypt.org/directory") {
		t.Errorf("For: %s", msg)
	}
}

func TestForRefusesLeftoverACMEEmailAndInvalidCertificates(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"leftover acme_email":  {"dns: { infra: { zone: infra.example.com }, acme_email: admin@example.com }\n", "autark8s update"},
		"invalid certificates": {"dns: { infra: { zone: infra.example.com } }\ncertificates: { issuers: {} }\n", "certificates.issuers"},
	} {
		t.Run(name, func(t *testing.T) {
			root := domainProject(t, tc.body)
			if msg := forError(t, root); !strings.Contains(msg, tc.want) {
				t.Errorf("For: %s, want %q", msg, tc.want)
			}
		})
	}
}

func TestForTellsWhereToMoveAHandSetACMEAddressThatIsNotStatedYet(t *testing.T) {
	root := domainProject(t, "dns: { infra: { zone: infra.example.com } }\n")
	write(t, root, dnsVarsFile, "apiVersion: v1\nkind: ConfigMap\nmetadata: { name: dns-vars }\ndata:\n  ACME_EMAIL: ops@example.net\n")
	msg := forError(t, root)
	if !strings.Contains(msg, "certificates.issuers.letsencrypt-dns01") || !strings.Contains(msg, "ops@example.net") {
		t.Errorf("the message doesn't carry the value to move: %s", msg)
	}
}

func TestForRefusesAnAPINameOutsideTheInfraZone(t *testing.T) {
	root := domainProject(t, "dns: { infra: { zone: infra.example.com } }\n")
	write(t, root, "topology/clusters/t.yaml", "name: t\nid: 7\napi_hostname: k8s.example.org\nnode_pools:\n  workers:\n    role: worker\n    nodes:\n      "+node+"\n")
	if msg := forError(t, root); !strings.Contains(msg, "api_hostname k8s.example.org") || !strings.Contains(msg, "t.infra.example.com") {
		t.Errorf("message: %s", msg)
	}
}

func TestForTellsWhereToMoveAHandSetDomainThatIsNotStatedYet(t *testing.T) {
	root := domainProject(t, "")
	write(t, root, dnsVarsFile, "apiVersion: v1\nkind: ConfigMap\nmetadata: { name: dns-vars }\ndata:\n  DNS_DOMAIN: old.example.net\n")
	msg := forError(t, root)
	if !strings.Contains(msg, "dns: {infra: {zone: old.example.net}}") || !strings.Contains(msg, "remove DNS_DOMAIN from "+dnsVarsFile) {
		t.Errorf("the message doesn't carry the value to move: %s", msg)
	}
}

func TestForDoesNotOfferToMoveAnEmptyHandSetACMEAddress(t *testing.T) {
	root := domainProject(t, "dns: { infra: { zone: infra.example.com } }\n")
	write(t, root, dnsVarsFile, "apiVersion: v1\nkind: ConfigMap\nmetadata: { name: dns-vars }\ndata:\n  ACME_EMAIL: \"\"\n")
	msg := forError(t, root)
	if strings.Contains(msg, "email: ,") || !strings.Contains(msg, "remove ACME_EMAIL from "+dnsVarsFile) {
		t.Errorf("the message: %s", msg)
	}
}
