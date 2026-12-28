// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// DNSFileRel is the project-relative path of the cluster's dns.tf; ok is false when the root has none.
func DNSFileRel(projectRoot, cluster string) (rel string, ok bool) {
	rel = filepath.ToSlash(filepath.Join(topology.TofuDir("", cluster), "dns.tf"))
	_, err := os.Stat(filepath.Join(projectRoot, rel))
	return rel, err == nil
}

// DeletedDNS is a DNS resource a plan deletes.
type DeletedDNS struct {
	// Address is the resource's address.
	Address string
	// Zone is the zone a deleted role assignment is scoped to, or "".
	Zone string
}

// dnsResources are the resource type prefixes that make DNS: Azure DNS, Route 53 and Google Cloud DNS.
var dnsResources = []string{"azurerm_dns_", "aws_route53_", "google_dns_"}

// dnsZoneScopeMarker is the path, in lower case, a role assignment's scope carries when it is a DNS zone.
const dnsZoneScopeMarker = "/providers/microsoft.network/dnszones/"

// DeletedDNS lists the DNS resources a plan deletes.
func (p Plan) DeletedDNS() []DeletedDNS {
	var deleted []DeletedDNS
	for _, c := range p.Changes {
		if !slices.Contains(c.Actions, "delete") {
			continue
		}
		switch {
		case hasDNSPrefix(c.Type):
			deleted = append(deleted, DeletedDNS{Address: c.Address})
		case c.Type == "azurerm_role_assignment":
			if zone := dnsZoneScope(c.Scope); zone != "" {
				deleted = append(deleted, DeletedDNS{Address: c.Address, Zone: zone})
			}
		}
	}
	return deleted
}

func hasDNSPrefix(typ string) bool {
	return slices.ContainsFunc(dnsResources, func(p string) bool { return strings.HasPrefix(typ, p) })
}

// dnsZoneScope is the zone a role assignment is scoped to, as the scope writes it, or "". Azure IDs ignore case.
func dnsZoneScope(scope string) string {
	if i := strings.Index(strings.ToLower(scope), dnsZoneScopeMarker); i >= 0 {
		return scope[i+len(dnsZoneScopeMarker):]
	}
	return ""
}
