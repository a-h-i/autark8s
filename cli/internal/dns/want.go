// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package dns makes a cluster's DNS through ADI drivers. Want works out what the cluster needs from the project's dns
// and its topology; Plan lists what the providers hold and finds the changes, which it prints and applies. The markers
// beside each record say which records are autark8s's, and whose: a cluster touches only its own.
package dns

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Record is one set autark8s writes.
type Record struct {
	Name, Type string
	Values     []string
}

func (r Record) String() string { return r.Name + " " + r.Type + " " + strings.Join(r.Values, ", ") }

// Zone is a zone the cluster writes records to.
type Zone struct {
	Name, Provider string
	// Make says sync makes the zone; it then has a delegation from Parent, at ParentProvider, owned by DelegationOwner.
	Make                   bool
	Parent, ParentProvider string
	DelegationOwner        string
	// Below is the name the cluster's records stay under in a zone it shares with other clusters; "" for a zone of its own.
	Below   string
	Records []Record
}

// Writes is the name the cluster's records stay under at the provider: Below in a shared zone, else the zone.
func (z Zone) Writes() string { return cmp.Or(z.Below, z.Name) }

// Wanted is a cluster's DNS.
type Wanted struct {
	Cluster string
	// Zones are in the order sync makes them.
	Zones []Zone
	// Manual are the infra records the operator makes, when the project names no infra provider.
	Manual []Record
	// Writers are the principals, by provider, that sync grants the cluster's zones to.
	Writers map[string]string
}

// Capable says whether a provider's driver declares a capability.
type Capable func(provider, capability string) bool

// wantDNS works out the cluster's DNS. addresses gives a host's public address. It refuses what no driver capability or
// fallback can make.
func wantDNS(d project.DNS, c topology.Cluster, addresses func(host string) (string, error), has Capable) (Wanted, error) {
	w := Wanted{Cluster: c.Name, Writers: map[string]string{}}
	if !d.Stated() {
		if len(c.DNS.AppZones) > 0 || len(c.DNS.Writers) > 0 {
			return w, fmt.Errorf("the cluster states dns.app_zones or dns.writers, and %s states no dns.providers", project.File)
		}
		return w, nil
	}
	if d.Infra.Zone != "" {
		if err := w.wantInfra(d, c, addresses, has); err != nil {
			return w, err
		}
	}
	// A parent before its children, so a zone exists before its delegation is written into it.
	appZones := slices.Clone(c.DNS.AppZones)
	slices.SortStableFunc(appZones, func(a, b string) int { return strings.Count(a, ".") - strings.Count(b, ".") })
	for _, name := range appZones {
		z, ok := d.Zones[name]
		if !ok {
			return w, fmt.Errorf("dns.app_zones: %s is not in %s's dns.zones", name, project.File)
		}
		zone := Zone{Name: name, Provider: z.Provider}
		if z.Parent != "" {
			if _, err := markerName(name, "NS"); err != nil {
				return w, err
			}
			if !has(z.Provider, sdk.Zones) {
				return w, fmt.Errorf("dns.zones.%s has a parent, so autark8s makes it, and the driver of %s can't make zones: make the zone and remove its parent", name, z.Provider)
			}
			zone.Make, zone.Parent, zone.ParentProvider, zone.DelegationOwner = true, z.Parent, d.Zones[z.Parent].Provider, projectOwner
		}
		w.Zones = append(w.Zones, zone)
	}
	if err := w.refuseSharedNames(); err != nil {
		return w, err
	}
	if err := w.refuseSandwiches(); err != nil {
		return w, err
	}
	providers := w.writtenProviders()
	for _, p := range slices.Sorted(maps.Keys(c.DNS.Writers)) {
		switch {
		case !slices.Contains(providers, p):
			return w, fmt.Errorf("dns.writers.%s: the cluster writes to no zone of %s", p, p)
		case !has(p, sdk.WriterGrants):
			return w, fmt.Errorf("dns.writers.%s: the driver of %s can't grant a writer its zones: grant them by hand and remove dns.writers.%s", p, p, p)
		}
		w.Writers[p] = c.DNS.Writers[p]
	}
	return w, nil
}

// refuseSharedNames refuses two providers that hold one name, as a zone or as the cluster's part of a shared zone: both
// external-dns would write every name under it.
func (w Wanted) refuseSharedNames() error {
	for i, a := range w.Zones {
		for _, b := range w.Zones[i+1:] {
			if a.Provider == b.Provider {
				continue
			}
			for _, n := range []string{a.Name, a.Writes()} {
				if n == b.Name || n == b.Writes() {
					return fmt.Errorf("dns.zones: %s at %s and %s at %s hold the same name %s: each name needs one provider", a.Name, a.Provider, b.Name, b.Provider, n)
				}
			}
		}
	}
	return nil
}

// refuseSandwiches refuses a zone below a zone of another provider that is itself below the names a zone of the first
// writes under: no external-dns can write the inner one.
func (w Wanted) refuseSandwiches() error {
	below := func(a, b string) bool { return strings.HasSuffix(a, "."+b) }
	for _, inner := range w.Zones {
		for _, middle := range w.Zones {
			for _, outer := range w.Zones {
				if inner.Provider == outer.Provider && middle.Provider != inner.Provider && below(inner.Name, middle.Name) && below(middle.Name, outer.Writes()) {
					return fmt.Errorf("dns.zones: %s is below %s at %s, which is below %s at %s: a name in %s can't be written to the right zone", inner.Name, middle.Name, middle.Provider, outer.Writes(), outer.Provider, inner.Name)
				}
			}
		}
	}
	return nil
}

// wantInfra adds the cluster's infra zone with its API record, or the records for the operator.
func (w *Wanted) wantInfra(d project.DNS, c topology.Cluster, addresses func(string) (string, error), has Capable) error {
	zone := c.Name + "." + d.Infra.Zone
	c.APIHostname = strings.ToLower(c.APIHostname)
	if !strings.HasSuffix(c.APIHostname, "."+zone) {
		return fmt.Errorf("api_hostname %s is not below the cluster's infra zone %s", c.APIHostname, zone)
	}
	api, err := apiRecord(c, addresses)
	if err != nil {
		return err
	}
	if _, err := markerName(api.Name, api.Type); err != nil {
		return err
	}
	if d.Infra.Provider == "" {
		w.Manual = append(w.Manual, api)
		return nil
	}
	// A driver that can't make zones gives the cluster no zone of its own: its records go into the infra zone.
	z := Zone{Name: d.Infra.Zone, Provider: d.Infra.Provider, Below: zone, Records: []Record{api}}
	if has(d.Infra.Provider, sdk.Zones) {
		if _, err := markerName(zone, "NS"); err != nil {
			return err
		}
		z = Zone{Name: zone, Provider: d.Infra.Provider, Records: []Record{api}, Make: true, Parent: d.Infra.Zone, ParentProvider: d.Infra.Provider, DelegationOwner: clusterOwner(c.Name)}
	}
	w.Zones = append(w.Zones, z)
	return nil
}

// apiRecord is the API's name with the public address of each host that runs a control plane.
func apiRecord(c topology.Cluster, addresses func(string) (string, error)) (Record, error) {
	r := Record{Name: c.APIHostname, Type: "A"}
	for _, n := range c.Nodes {
		if !n.ControlPlane {
			continue
		}
		address, err := addresses(n.Host)
		if err != nil {
			return r, err
		}
		r.Values = append(r.Values, address)
	}
	slices.Sort(r.Values)
	r.Values = slices.Compact(r.Values)
	if len(r.Values) == 0 {
		return r, fmt.Errorf("the cluster %s has no control plane, so its API name %s has no address", c.Name, c.APIHostname)
	}
	return r, nil
}

// writtenProviders are the providers of the zones the cluster's apps write, sorted.
func (w Wanted) writtenProviders() []string {
	var names []string
	for _, z := range w.Zones {
		names = append(names, z.Provider)
	}
	slices.Sort(names)
	return slices.Compact(names)
}
