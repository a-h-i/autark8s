// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Cluster is a cluster's DNS as the project states it, with the drivers of its providers open.
type Cluster struct {
	Wanted
	dns     project.DNS
	drivers map[string]*Driver
}

// For opens the drivers that the project's DNS and the cluster name, and works out what the cluster wants. It reads no
// credentials, and refuses what no driver's capability or fallback can make.
func For(ctx context.Context, env tool.Env, used *model.Resolved) (Cluster, error) {
	d, c := used.Settings.DNS, used.Cluster
	if d.Infra.Provider != "" {
		if rel, ok := tofu.DNSFileRel(env.Root(), c.Name); ok {
			return Cluster{}, fmt.Errorf("%s cannot be used alongside dns.infra.provider: autark8s no longer takes clusters off dns.tf; "+
				"projects migrating before v0.3 must move the cluster on the last v0.2 release following %s; "+
				"on v0.3, remove its resources from OpenTofu state with `autark8s cluster tofu %s -- state rm <address>` and delete %s, "+
				"or unset dns.infra.provider to keep %s", rel, entail.LegacyDNSRunbook, c.Name, rel, rel)
		}
	}
	drivers, err := openAll(ctx, env, d, c)
	if err != nil {
		return Cluster{}, err
	}
	addresses := func(host string) (string, error) {
		address := used.Hosts[host].Address
		if err := topology.CheckIPv4(address); err != nil {
			return "", fmt.Errorf("%s: %w", topology.HostFile("", host), err)
		}
		return address, nil
	}
	w, err := wantDNS(d, c, addresses, func(p, capability string) bool { return drivers[p] != nil && drivers[p].Has(capability) })
	if err != nil {
		return Cluster{}, err
	}
	return Cluster{Wanted: w, dns: d, drivers: drivers}, nil
}

// Bridge are the providers the cluster writes to, each with the zones it writes there, for its ADI bridge and external-dns.
func (c Cluster) Bridge() []entail.DNSProvider {
	byName := map[string]*entail.DNSProvider{}
	for _, z := range c.Zones {
		d := c.drivers[z.Provider]
		p := byName[z.Provider]
		if p == nil {
			settings := c.dns.Providers[z.Provider]
			p = &entail.DNSProvider{Name: z.Provider, Driver: d.Name, Version: d.Version, Image: settings.Image, Settings: settings.Settings}
			byName[z.Provider] = p
		}
		if !slices.Contains(p.Zones, z.Name) {
			p.Zones = append(p.Zones, z.Name)
		}
		if name := z.Writes(); !slices.Contains(p.Names, name) {
			p.Names = append(p.Names, name)
		}
	}
	var providers []entail.DNSProvider
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		providers = append(providers, *byName[name])
	}
	return providers
}

// Unstated are the providers the cluster writes to that can grant a writer and have no entry in dns.writers, sorted.
func (c Cluster) Unstated() []string {
	var names []string
	for _, p := range c.Bridge() {
		if c.drivers[p.Name].Has(sdk.WriterGrants) && c.Writers[p.Name] == "" {
			names = append(names, p.Name)
		}
	}
	return names
}

// Stated says the cluster has DNS to make.
func (c Cluster) Stated() bool { return len(c.Zones) > 0 || len(c.Manual) > 0 }

// MakesInfra says sync makes the cluster's infra zone and API record at the provider dns.infra.provider names.
func (c Cluster) MakesInfra() bool { return c.dns.Infra.Provider != "" }

// Plan decrypts the providers' credentials and lists what they hold.
func (c Cluster) Plan(ctx context.Context, env tool.Env) (Plan, error) {
	if err := loginAll(ctx, env, c.dns, c.drivers); err != nil {
		return Plan{}, err
	}
	return newPlan(ctx, c.Wanted, c.drivers)
}
