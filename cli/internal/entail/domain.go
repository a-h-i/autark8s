// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// DNSVars is the v0.1 settings file that may still set DNS_DOMAIN or ACME_EMAIL.
const DNSVars = "kubernetes/settings/dns-vars.yaml"

// letsencryptDNS01 is the platform's DNS-01 issuer, as a cluster's configs list it.
const letsencryptDNS01 = "../../autark8s/configs/letsencrypt-dns01"

// domain is what autark8s.yaml states for every cluster's cluster-vars.yaml.
type domain struct{ zone, acmeEmail string }

// readDomain reads dns.infra.zone and dns.acme_email, and refuses a project that states no zone or whose dns-vars.yaml
// still sets what they state.
func readDomain(root string, c topology.Cluster) (domain, error) {
	d, err := project.ReadDNS(root)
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
		return domain{}, fmt.Errorf("%s states no dns.infra.zone: add `dns: {infra: {zone: <the domain your clusters' names are under>}}` to it", project.File)
	}
	if zone := c.Name + "." + d.Infra.Zone; c.APIHostname != "" && !strings.HasSuffix(strings.ToLower(c.APIHostname), "."+zone) {
		return domain{}, fmt.Errorf("api_hostname %s is not below the cluster's infra zone %s: give the cluster an api_hostname below it, or change dns.infra.zone in %s", c.APIHostname, zone, project.File)
	}
	if old, ok := handSet["ACME_EMAIL"]; ok && d.ACMEEmail == "" {
		return domain{}, fmt.Errorf("%s sets ACME_EMAIL, which cluster-vars.yaml gets from dns.acme_email: add `dns: {acme_email: %s}` to %s, and remove ACME_EMAIL from %s", DNSVars, old, project.File, DNSVars)
	}
	for _, key := range []string{"DNS_DOMAIN", "ACME_EMAIL"} {
		if _, ok := handSet[key]; ok {
			return domain{}, fmt.Errorf("%s sets %s, which cluster-vars.yaml gets from %s: remove %s from %s", DNSVars, key, statedAs[key], key, DNSVars)
		}
	}
	return domain{zone: d.Infra.Zone, acmeEmail: d.ACMEEmail}, nil
}

// statedAs is where autark8s.yaml states what dns-vars.yaml used to set.
var statedAs = map[string]string{"DNS_DOMAIN": "dns.infra.zone", "ACME_EMAIL": "dns.acme_email"}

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

// refuseMissingACMEEmail refuses a cluster that has an ACME issuer, rendered by sync or listed by its own configs, when
// the project states no dns.acme_email.
func (p *Plan) refuseMissingACMEEmail(d domain, ownConfigs string, b bridged) error {
	if d.acmeEmail != "" {
		return nil
	}
	listed, err := lists(filepath.Join(p.root, ownConfigs), "resources", letsencryptDNS01)
	if err != nil {
		return err
	}
	if listed || len(b.providers) > 0 {
		return fmt.Errorf("the cluster has a Let's Encrypt issuer and %s states no dns.acme_email: add `dns: {acme_email: <an address Let's Encrypt writes to>}` to it", project.File)
	}
	return nil
}
