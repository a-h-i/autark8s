// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// InfraChange is dns.infra before and after a change, and the clusters whose files follow from it.
type InfraChange struct {
	WasZone, Zone         string
	WasProvider, Provider string
	Clusters              []string
	// Resent is what the ingest's address is sent, when the zone moves it.
	Resent Resent
}

// Changes says whether the change changes anything.
func (c InfraChange) Changes() bool { return c.WasZone != c.Zone || c.WasProvider != c.Provider }

// DNSProviders are the names under dns.providers, sorted. Nothing of the file is judged.
func (s *Settings) DNSProviders() []string {
	return slices.Sorted(slices.Values(s.root.Get("dns", "providers").Keys()))
}

// SetInfra states the domain and its provider, keeping what is empty, and refuses a change that a cluster's API name, writers or own zone name do not fit.
func (s *Settings) SetInfra(zone, provider string) (InfraChange, error) {
	var change InfraChange
	if err := s.known(); err != nil {
		return change, err
	}
	change.WasZone, _ = s.root.Get("dns", "infra", "zone").Text()
	change.WasProvider, _ = s.root.Get("dns", "infra", "provider").Text()
	change.Zone, change.Provider = change.WasZone, change.WasProvider
	if zone != "" {
		change.Zone = zone
	}
	if provider != "" {
		if err := s.hasProvider("dns.infra.provider", provider); err != nil {
			return change, err
		}
		change.Provider = provider
	}
	if !change.Changes() {
		return change, nil
	}
	if change.Zone != change.WasZone {
		s.set("dns", change.Zone, "infra", "zone")
	}
	if change.Provider != change.WasProvider {
		s.set("dns", change.Provider, "infra", "provider")
	}
	dns, err := project.ParseDNS(s.root)
	if err != nil {
		return change, err
	}
	if err := s.uses("dns"); err != nil {
		return change, err
	}
	if change.Clusters, err = s.project.checkInfra(dns); err != nil {
		return change, err
	}
	if change.Zone != change.WasZone {
		err = s.movedIngest(&change)
	}
	return change, err
}

// movedIngest notes what is resent when the zone moves the address of an ingest that is named by its cluster.
func (s *Settings) movedIngest(change *InfraChange) error {
	ingest, err := project.ParseIngest(s.root)
	if err != nil {
		return fmt.Errorf("%s: %w", project.File, err)
	}
	if ingest.Cluster == "" || ingest.URL != "" {
		return nil
	}
	address, err := ingest.Address(change.Zone)
	if err != nil {
		return err
	}
	change.Resent, err = s.project.ResentTo(ingest, address)
	return err
}

// DNS is what the settings state of the project's DNS, with the changes that are not saved yet.
func (s *Settings) DNS() (project.DNS, error) {
	dns, err := project.ParseDNS(s.root)
	if err != nil {
		return dns, err
	}
	return dns, s.uses("dns")
}

// hasProvider refuses a name that is not under dns.providers; what says where it was given.
func (s *Settings) hasProvider(what, name string) error {
	has := s.DNSProviders()
	if slices.Contains(has, name) {
		return nil
	}
	known := "the project has no provider: state one under dns.providers first"
	if len(has) > 0 {
		for i := range has {
			has[i] = topology.Printable(has[i])
		}
		known = "the project has " + strings.Join(has, ", ")
	}
	return fmt.Errorf("%s: %s: %q is not in dns.providers: %s", project.File, what, name, known)
}

// checkInfra checks the API name, writers and own zone name of every cluster, naming each that fails, and gives the clusters' names.
func (p *Project) checkInfra(dns project.DNS) ([]string, error) {
	names, err := p.Clusters()
	if err != nil {
		return nil, err
	}
	var stops []error
	for _, name := range names {
		c, err := p.Cluster(name)
		if err != nil {
			stops = append(stops, err)
			continue
		}
		stated, err := c.Read("api_hostname", "dns")
		if err != nil {
			stops = append(stops, err)
			continue
		}
		if err := dns.CheckInfraName(name, stated.APIHostname); err != nil {
			stops = append(stops, fmt.Errorf("%s: %w", c.rel, err))
		}
		if err := checkOwnZoneName(dns, name, stated.DNS.AppZones); err != nil {
			stops = append(stops, fmt.Errorf("%s: %w", c.rel, err))
		}
		written := dns.WrittenProviders(stated.DNS.AppZones)
		for _, writer := range slices.Sorted(maps.Keys(stated.DNS.Writers)) {
			if !slices.Contains(written, writer) {
				stops = append(stops, fmt.Errorf("%s: dns.writers.%s: the cluster would write to no zone of %s: take the entry out first", c.rel, writer, writer))
			}
		}
	}
	return names, errors.Join(stops...)
}

// checkOwnZoneName refuses an app zone that is the cluster's own zone name at a provider other than the infra zone's.
func checkOwnZoneName(dns project.DNS, cluster string, appZones []string) error {
	if dns.Infra.Provider == "" {
		return nil
	}
	own := cluster + "." + dns.Infra.Zone
	held := []project.Held{{Name: own, Writes: own, Provider: dns.Infra.Provider}}
	for _, name := range appZones {
		if zone, ok := dns.Zones[name]; ok {
			held = append(held, project.Held{Name: name, Writes: name, Provider: zone.Provider})
		}
	}
	return project.CheckSharedNames(held)
}
