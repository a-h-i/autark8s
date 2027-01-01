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
	WasParent, Parent     string
	// ParentAdded says the parent is stated in dns.zones too, at the domain's provider.
	ParentAdded bool
	// ZoneWasProvider is the provider of the domain's entry in dns.zones, when the change moves that entry too.
	ZoneWasProvider string
	Clusters        []string
	// Resent is what the ingest's address is sent, when the zone moves it.
	Resent Resent
}

// Changes says whether the change changes anything.
func (c InfraChange) Changes() bool {
	return c.WasZone != c.Zone || c.WasProvider != c.Provider || c.WasParent != c.Parent
}

// ZoneChange is what adding a zone states.
type ZoneChange struct {
	Name string
	Zone project.DNSZone
	// Added is false when the project states the zone so already.
	Added bool
	// ParentAdded says the parent is stated too, at the zone's provider.
	ParentAdded bool
	// OnlyProvider says no provider was given and the project's only one was taken.
	OnlyProvider bool
}

// DNSProviders are the names under dns.providers, sorted. Nothing of the file is judged.
func (s *Settings) DNSProviders() []string {
	return slices.Sorted(slices.Values(s.root.Get("dns", "providers").Keys()))
}

// ZoneProvider is the provider a new zone gets: the one given, which the project must have, or else its only one, which only says.
func (s *Settings) ZoneProvider(zone, given string) (provider string, only bool, err error) {
	providers := s.DNSProviders()
	switch {
	case len(providers) == 0:
		return "", false, fmt.Errorf("%s: the project has no DNS provider: run `autark8s dns provider add <name> --driver <driver>` first", project.File)
	case given == "" && len(providers) > 1:
		return "", false, fmt.Errorf("%s: the project has several DNS providers, %s: say which one serves %s", project.File, printable(providers), topology.Printable(zone))
	case given == "":
		return providers[0], true, nil
	case !slices.Contains(providers, given):
		shown := topology.Printable(given)
		return "", false, fmt.Errorf("dns provider %q does not exist: run `autark8s dns provider add %s --driver <driver>` first", shown, shown)
	}
	return given, false, nil
}

// AddZone states a zone, and its parent when dns.zones lacks it. A zone without a provider takes the project's only one.
func (s *Settings) AddZone(name string, zone project.DNSZone) (ZoneChange, error) {
	change := ZoneChange{Name: name, Zone: zone}
	if err := s.known(); err != nil {
		return change, err
	}
	provider, only, err := s.ZoneProvider(name, zone.Provider)
	if err != nil {
		return change, err
	}
	change.Zone.Provider, change.OnlyProvider = provider, only
	dns, err := s.DNS()
	if err != nil {
		return change, err
	}
	if stated, ok := dns.Zones[name]; ok {
		if stated.Provider != change.Zone.Provider || (zone.Parent != "" && stated.Parent != zone.Parent) {
			is := "provider: " + stated.Provider
			if stated.Parent != "" {
				is += ", parent: " + stated.Parent
			}
			return change, fmt.Errorf("%s: dns.zones.%s is stated already (%s): to move it, edit that entry", project.File, name, is)
		}
		change.Zone = stated
		return change, nil
	}
	if zone.Parent != "" {
		change.ParentAdded = s.addParent(dns, zone.Parent, change.Zone.Provider)
	}
	s.set("dns", change.Zone.Provider, "zones", name, "provider")
	if zone.Parent != "" {
		s.set("dns", zone.Parent, "zones", name, "parent")
	}
	change.Added = true
	_, err = s.DNS()
	return change, err
}

// RemoveZone takes the zone out of dns.zones, and gives what stated it, and whether it was there. It refuses a zone that a cluster, a child zone or dns.infra.parent uses.
func (s *Settings) RemoveZone(name string) (project.DNSZone, bool, error) {
	if err := s.known(); err != nil {
		return project.DNSZone{}, false, err
	}
	dns, err := s.DNS()
	if err != nil {
		return project.DNSZone{}, false, err
	}
	zone, stated := dns.Zones[name]
	if !stated {
		return zone, false, nil
	}
	uses, err := s.project.zoneUses(dns, name)
	if err != nil {
		return zone, false, err
	}
	if len(uses) > 0 {
		return zone, false, fmt.Errorf("%s: dns.zones.%s is used:\n  %s", project.File, name, strings.Join(uses, "\n  "))
	}
	s.root.Get("dns", "zones", name).Remove()
	s.changed = append(s.changed, "dns")
	_, err = s.DNS()
	return zone, true, err
}

// zoneUses names what uses the zone, each with how to free it.
func (p *Project) zoneUses(dns project.DNS, zone string) ([]string, error) {
	clusters, err := p.Clusters()
	if err != nil {
		return nil, err
	}
	var uses []string
	for _, name := range clusters {
		c, err := p.Cluster(name)
		if err != nil {
			return nil, err
		}
		stated, err := c.Read("dns")
		if err != nil {
			return nil, err
		}
		if slices.Contains(stated.DNS.AppZones, zone) {
			shown := topology.Printable(name)
			uses = append(uses, fmt.Sprintf("%s names it in dns.app_zones: `autark8s cluster dns remove %s %s`", shown, shown, zone))
		}
	}
	for _, child := range slices.Sorted(maps.Keys(dns.Zones)) {
		if dns.Zones[child].Parent == zone {
			uses = append(uses, fmt.Sprintf("%s has it as its parent: `autark8s dns zone remove %s`", child, child))
		}
	}
	if dns.Infra.Parent == zone {
		uses = append(uses, fmt.Sprintf("dns.infra.parent names it: if `cluster sync` should no longer manage that delegation, take the line dns.infra.parent out of %s; "+
			"the delegation at the provider stays as it is. To choose another parent: `autark8s dns infra set --parent <zone>`", project.File))
	}
	return uses, nil
}

// addParent states the parent at the provider, unless dns.zones has it, and says whether it did.
func (s *Settings) addParent(dns project.DNS, parent, provider string) bool {
	if _, ok := dns.Zones[parent]; ok {
		return false
	}
	s.set("dns", provider, "zones", parent, "provider")
	return true
}

// SetInfra states the domain, its provider and its parent, keeping what is empty, adds a parent that dns.zones lacks, and refuses a change that a cluster's API name, writers or own zone name do not fit.
func (s *Settings) SetInfra(zone, provider, parent string) (InfraChange, error) {
	var change InfraChange
	if err := s.known(); err != nil {
		return change, err
	}
	change.WasZone, _ = s.root.Get("dns", "infra", "zone").Text()
	change.WasProvider, _ = s.root.Get("dns", "infra", "provider").Text()
	change.WasParent, _ = s.root.Get("dns", "infra", "parent").Text()
	change.Zone, change.Provider, change.Parent = change.WasZone, change.WasProvider, change.WasParent
	if parent != "" {
		change.Parent = parent
	}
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
	if change.Parent != change.WasParent {
		before, err := s.DNS()
		if err != nil {
			return change, err
		}
		change.ParentAdded = s.addParent(before, change.Parent, change.Provider)
		s.set("dns", change.Parent, "infra", "parent")
	}
	if change.Zone != change.WasZone {
		s.set("dns", change.Zone, "infra", "zone")
	}
	if change.Provider != change.WasProvider {
		s.set("dns", change.Provider, "infra", "provider")
		was, ok := s.root.Get("dns", "zones", change.Zone, "provider").Text()
		if ok && was != change.Provider {
			change.ZoneWasProvider = was
			s.set("dns", change.Provider, "zones", change.Zone, "provider")
		}
	}
	dns, err := s.DNS()
	if err != nil {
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
		known = "the project has " + printable(has)
	}
	return fmt.Errorf("%s: %s: %q is not in dns.providers: %s", project.File, what, name, known)
}

// printable lists names from the project file for a message.
func printable(names []string) string {
	shown := make([]string, len(names))
	for i, name := range names {
		shown[i] = topology.Printable(name)
	}
	return strings.Join(shown, ", ")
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
