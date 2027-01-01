// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"cmp"
	"errors"
	"maps"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// DNSUse is what the project states of its DNS, and what its clusters have of it.
type DNSUse struct {
	DNS project.DNS
	// Zones are the domain, then the zones of dns.zones by name.
	Zones    []ZoneUse
	Clusters []ClusterUse
	// Broken are the refusals of the clusters that a read of all of them left out for their name.
	Broken []error
}

// ZoneUse is a zone of the project, and what uses it.
type ZoneUse struct {
	Name, Provider, Parent string
	// Domain says the zone is dns.infra.zone, and DomainParent that it is dns.infra.parent.
	Domain, DomainParent bool
	// Clusters name it in dns.app_zones, and Children have it as their parent.
	Clusters, Children []string
}

// ClusterUse is what a cluster writes of the project's DNS.
type ClusterUse struct {
	Cluster  string
	AppZones []string
	// Zones are the cluster's own name under the domain, then its app zones.
	Zones []WrittenZone
	// Writers are one per provider that the cluster writes a zone at or has a writer for.
	Writers []ProviderWriter
}

// WrittenZone is a zone a cluster writes names in.
type WrittenZone struct {
	Name, Provider string
	// Infra says it is the cluster's own name under the project's domain.
	Infra bool
}

// ProviderWriter is a cluster's writer at a provider, and the zones it covers.
type ProviderWriter struct {
	Provider string
	StatedWriter
	Zones []string
}

// DNSUse reads the project's DNS and the named clusters, or every cluster when none is named. A zone's Clusters are those read.
func (p *Project) DNSUse(clusters ...string) (DNSUse, error) {
	var use DNSUse
	settings, err := p.Settings()
	if err != nil {
		return use, err
	}
	if use.DNS, err = settings.DNS(); err != nil {
		return use, err
	}
	names := clusters
	if len(names) == 0 {
		if names, err = p.Clusters(); err != nil {
			return use, err
		}
	}
	for _, name := range names {
		c, err := p.clusterUse(use.DNS, name)
		var refused *topology.NameError
		if len(clusters) == 0 && errors.As(err, &refused) {
			use.Broken = append(use.Broken, refused)
			continue
		}
		if err != nil {
			return use, err
		}
		use.Clusters = append(use.Clusters, c)
	}
	use.Zones = zonesUse(use.DNS, use.Clusters)
	return use, nil
}

// clusterUse reads what the cluster writes, and what it has of each writer.
func (p *Project) clusterUse(dns project.DNS, name string) (ClusterUse, error) {
	use := ClusterUse{Cluster: name}
	c, err := p.Cluster(name)
	if err != nil {
		return use, err
	}
	stated, err := c.Read("dns")
	if err != nil {
		return use, err
	}
	use.AppZones = stated.DNS.AppZones
	if dns.Infra.Zone != "" && dns.Infra.Provider != "" {
		use.Zones = append(use.Zones, WrittenZone{Name: name + "." + dns.Infra.Zone, Provider: dns.Infra.Provider, Infra: true})
	}
	for _, zone := range use.AppZones {
		use.Zones = append(use.Zones, WrittenZone{Name: zone, Provider: dns.Zones[zone].Provider})
	}

	var providers []string
	covers := map[string][]string{}
	for _, zone := range use.Zones {
		if zone.Provider == "" {
			continue
		}
		if covers[zone.Provider] == nil {
			providers = append(providers, zone.Provider)
		}
		covers[zone.Provider] = append(covers[zone.Provider], zone.Name)
	}
	for _, provider := range slices.Sorted(maps.Keys(dns.Providers)) {
		if covers[provider] == nil {
			providers = append(providers, provider)
		}
	}
	for _, provider := range providers {
		writer, err := c.writer(provider)
		if err != nil {
			return use, err
		}
		// A provider the cluster writes nothing at is listed only for what is left of a writer there.
		if covers[provider] != nil || writer.HasFile || writer.Identity != "" {
			use.Writers = append(use.Writers, ProviderWriter{Provider: provider, StatedWriter: writer, Zones: covers[provider]})
		}
	}
	return use, nil
}

// zonesUse is every zone of the project with what uses it.
func zonesUse(dns project.DNS, clusters []ClusterUse) []ZoneUse {
	names := slices.Sorted(maps.Keys(dns.Zones))
	if domain := dns.Infra.Zone; domain != "" {
		names = append([]string{domain}, slices.DeleteFunc(names, func(name string) bool { return name == domain })...)
	}
	zones := make([]ZoneUse, len(names))
	for i, name := range names {
		zone := ZoneUse{
			Name: name, Provider: dns.Zones[name].Provider, Parent: dns.Zones[name].Parent,
			Domain: name == dns.Infra.Zone, DomainParent: name == dns.Infra.Parent, Children: childZones(dns, name),
		}
		if zone.Domain {
			zone.Provider = cmp.Or(dns.Infra.Provider, zone.Provider)
			zone.Parent = cmp.Or(dns.Infra.Parent, zone.Parent)
		}
		for _, c := range clusters {
			if slices.Contains(c.AppZones, name) {
				zone.Clusters = append(zone.Clusters, c.Cluster)
			}
		}
		zones[i] = zone
	}
	return zones
}

// childZones are the zones of dns.zones that have the zone as their parent, sorted.
func childZones(dns project.DNS, zone string) []string {
	var children []string
	for _, child := range slices.Sorted(maps.Keys(dns.Zones)) {
		if dns.Zones[child].Parent == zone {
			children = append(children, child)
		}
	}
	return children
}
