// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// DNSVars is the v0.1 settings file that may still set DNS_DOMAIN or ACME_EMAIL.
const DNSVars = "kubernetes/settings/dns-vars.yaml"

// letsencryptDNS01 is the platform's DNS-01 issuer, as a cluster's configs list it.
const letsencryptDNS01 = "../../autark8s/configs/letsencrypt-dns01"

// selfSignedIssuer is the retired platform self-signed issuer entry.
const selfSignedIssuer = "../../autark8s/configs/selfsigned-issuer"

// domain is what autark8s.yaml states for every cluster's cluster-vars.yaml and issuers.
type domain struct {
	zone, acmeEmail string
	certs           project.Certificates
}

// readDomain reads dns.infra.zone and certificates.issuers.letsencrypt-dns01.acme.email, and refuses a project that
// states no zone, has invalid certificates, or whose dns-vars.yaml still sets what they state.
func readDomain(root string, c topology.Cluster) (domain, error) {
	d, err := project.ReadDNS(root)
	if err != nil {
		return domain{}, err
	}
	certs, err := project.ReadCertificates(root)
	if err != nil {
		return domain{}, err
	}
	handSet, err := handSetVars(root)
	if err != nil {
		return domain{}, err
	}
	if d.Infra.Zone == "" {
		if old := handSet["DNS_DOMAIN"]; old != "" {
			return domain{}, fmt.Errorf("%s states no dns.infra.zone: add `dns: {infra: {zone: %s}}` to it, and remove DNS_DOMAIN from %s", project.File, old, DNSVars)
		}
	}
	if c.APIHostname != "" || d.Infra.Zone == "" {
		if err := d.CheckInfraName(c.Name, c.APIHostname); err != nil {
			return domain{}, err
		}
	}
	var acmeEmail string
	if le, ok := certs.Issuers[project.LetsEncryptDNS01]; ok && le.ACME != nil {
		acmeEmail = le.ACME.Email
	}
	if old := handSet["ACME_EMAIL"]; old != "" && acmeEmail == "" {
		return domain{}, fmt.Errorf("%s sets ACME_EMAIL, which cluster-vars.yaml gets from certificates.issuers.%s.acme.email: add `certificates: {issuers: {%s: {acme: {server: %s, email: %s, challenge: dns01}}}}` to %s, and remove ACME_EMAIL from %s",
			DNSVars, project.LetsEncryptDNS01, project.LetsEncryptDNS01, project.LetsEncryptProductionServer, old, project.File, DNSVars)
	}
	for _, key := range []string{"DNS_DOMAIN", "ACME_EMAIL"} {
		if _, ok := handSet[key]; ok {
			return domain{}, fmt.Errorf("%s sets %s, which cluster-vars.yaml gets from %s: remove %s from %s", DNSVars, key, statedAs[key], key, DNSVars)
		}
	}
	return domain{zone: d.Infra.Zone, acmeEmail: acmeEmail, certs: certs}, nil
}

// statedAs is where autark8s.yaml states what dns-vars.yaml used to set.
var statedAs = map[string]string{
	"DNS_DOMAIN": "dns.infra.zone",
	"ACME_EMAIL": "certificates.issuers." + project.LetsEncryptDNS01 + ".acme.email",
}

// handSetVars are the DNS_DOMAIN and ACME_EMAIL that dns-vars.yaml sets; it may be absent.
func handSetVars(root string) (map[string]string, error) {
	raw, err := os.ReadFile(filepath.Join(root, DNSVars))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var m struct {
		Data map[string]string `yaml:"data"`
	}
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", DNSVars, err)
	}
	set := map[string]string{}
	for key := range statedAs {
		if v, ok := m.Data[key]; ok {
			set[key] = v
		}
	}
	return set, nil
}

// refuseMissingACMEEmail refuses a legacy v0.1 cluster listing configs/letsencrypt-dns01 when
// certificates.issuers.letsencrypt-dns01.acme.email is unset or its server is not Let's Encrypt production.
func (p *Plan) refuseMissingACMEEmail(d domain, ownConfigs string) error {
	listed, err := lists(filepath.Join(p.root, ownConfigs), "resources", letsencryptDNS01)
	if err != nil || !listed {
		return err
	}
	if le, ok := d.certs.Issuers[project.LetsEncryptDNS01]; ok && le.ACME != nil && le.ACME.Server != project.LetsEncryptProductionServer {
		return fmt.Errorf("certificates.issuers.%s.acme.server %q is not supported: set it to %s", project.LetsEncryptDNS01, le.ACME.Server, project.LetsEncryptProductionServer)
	}
	if d.acmeEmail != "" {
		return nil
	}
	return fmt.Errorf("the cluster lists %s and %s states no certificates.issuers.%s.acme.email: add `certificates: {issuers: {%s: {acme: {server: %s, email: <an address Let's Encrypt writes to>, challenge: dns01}}}}` to it",
		letsencryptDNS01, project.File, project.LetsEncryptDNS01, project.LetsEncryptDNS01, project.LetsEncryptProductionServer)
}

// refuseSelfSignedComponent refuses the retired configs/selfsigned-issuer entry in a cluster's configs kustomization.
func (p *Plan) refuseSelfSignedComponent(cluster, ownConfigs string) error {
	listed, err := lists(filepath.Join(p.root, ownConfigs), "resources", selfSignedIssuer)
	if err != nil || !listed {
		return err
	}
	return fmt.Errorf("%s lists %s, which was retired: remove it there, list %q under certificates.issuers in topology/clusters/%s.yaml (or run `autark8s update`), and run `autark8s cluster sync %s --files-only`",
		ownConfigs, selfSignedIssuer, project.ReservedIssuer, cluster, cluster)
}
