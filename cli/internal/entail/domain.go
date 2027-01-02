// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// DNSVars is the v0.1 settings file that may still set DNS_DOMAIN or ACME_EMAIL.
const DNSVars = "kubernetes/settings/dns-vars.yaml"

// selfSignedIssuer is the retired platform self-signed issuer entry.
const selfSignedIssuer = "../../autark8s/configs/selfsigned-issuer"

// domain is what autark8s.yaml states for every cluster's cluster-vars.yaml and issuers.
type domain struct {
	zone, acmeEmail, issuer string
	certs                   project.Certificates
}

// readDomain takes dns.infra.zone and certificates.issuers.letsencrypt-dns01.acme.email from the settings, and refuses a
// project that states no zone, or whose dns-vars.yaml still sets what they state.
func readDomain(root string, c topology.Cluster, settings model.UsedSettings) (domain, error) {
	d, certs := settings.DNS, settings.Certificates
	handSet, err := readDNSVars(root)
	if err != nil {
		return domain{}, err
	}
	if _, ok := handSet["CLUSTER_ISSUER"]; ok {
		return domain{}, fmt.Errorf("remove CLUSTER_ISSUER from %s and choose the issuer under certificates in topology/clusters/%s.yaml", DNSVars, c.Name)
	}
	issuer, err := c.ClusterIssuer()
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
	return domain{issuer: issuer, zone: d.Infra.Zone, acmeEmail: acmeEmail, certs: certs}, nil
}

// statedAs is where autark8s.yaml states what dns-vars.yaml used to set.
var statedAs = map[string]string{
	"DNS_DOMAIN": "dns.infra.zone",
	"ACME_EMAIL": "certificates.issuers." + project.LetsEncryptDNS01 + ".acme.email",
}

// HandSetDNSVars returns the DNS_DOMAIN and ACME_EMAIL keys set in dns-vars.yaml; it may be absent.
func HandSetDNSVars(root string) (map[string]string, error) {
	data, err := readDNSVars(root)
	if err != nil {
		return nil, err
	}
	set := map[string]string{}
	for key := range statedAs {
		if v, ok := data[key]; ok {
			set[key] = v
		}
	}
	return set, nil
}

// SelfSignsIngest says that selfsigned becomes the default issuer, which was another, of the cluster that receives the telemetry.
func SelfSignsIngest(cluster string, ingest project.Ingest, was, is string) bool {
	return cluster == ingest.Cluster && was != project.ReservedIssuer && is == project.ReservedIssuer
}

// writtenIssuer is the default issuer in the cluster-vars file, or "" where the file, which the plan writes anew, has none to read.
func (p *Plan) writtenIssuer(vars string) (string, error) {
	raw, err := p.text(vars)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	var m struct {
		Data struct {
			Issuer string `yaml:"CLUSTER_ISSUER"`
		} `yaml:"data"`
	}
	if decode(raw, &m) != nil {
		return "", nil
	}
	return m.Data.Issuer, nil
}

func readDNSVars(root string) (map[string]string, error) {
	raw, err := os.ReadFile(filepath.Join(root, DNSVars))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var m struct {
		Data map[string]string `yaml:"data"`
	}
	if err := decode(raw, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", DNSVars, err)
	}
	return m.Data, nil
}

// refuseSelfSignedComponent refuses the retired configs/selfsigned-issuer entry in a cluster's configs kustomization.
func (p *Plan) refuseSelfSignedComponent(cluster, ownConfigs string) error {
	listed, err := p.listed(ownConfigs, "resources", selfSignedIssuer)
	if err != nil || !listed {
		return err
	}
	return fmt.Errorf("%s lists %s, which was retired: remove it there, run `autark8s cluster issuer add %[3]s %[4]s`, which lists it under certificates.issuers in topology/clusters/%[3]s.yaml (or run `autark8s update`), and run `autark8s cluster sync %[3]s --files-only`",
		ownConfigs, selfSignedIssuer, cluster, project.ReservedIssuer)
}
