// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/entail"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Cluster is a cluster's DNS as the project states it, with the drivers of its providers open.
type Cluster struct {
	Wanted
	dns     project.DNS
	drivers map[string]*Driver
}

// Read reads the project's DNS and the cluster's topology, opens the drivers they name and works out what the cluster
// wants. It reads no credentials, and refuses what no driver's capability or fallback can make, or a root that still makes the DNS.
func Read(ctx context.Context, env tool.Env, cluster string) (Cluster, error) {
	root := env.Root()
	d, err := project.ReadDNS(root)
	if err != nil {
		return Cluster{}, err
	}
	c, err := topology.ReadCluster(root, cluster)
	if err != nil {
		return Cluster{}, err
	}
	drivers, err := openAll(ctx, env, d, c)
	if err != nil {
		return Cluster{}, err
	}
	addresses := func(host string) (string, error) { return topology.ReadHostAddress(root, host) }
	w, err := wantDNS(d, c, addresses, func(p, capability string) bool { return drivers[p] != nil && drivers[p].Has(capability) })
	if err != nil {
		return Cluster{}, err
	}
	cl := Cluster{Wanted: w, dns: d, drivers: drivers}
	if !cl.Stated() {
		return cl, nil
	}
	if err := refuseTofuDNS(root, cluster); err != nil {
		return Cluster{}, err
	}
	return cl, nil
}

// refuseTofuDNS refuses a cluster whose OpenTofu root still makes its DNS, which would give its records two owners.
func refuseTofuDNS(root, cluster string) error {
	rel := filepath.Join(topology.TofuDir("", cluster), "dns.tf")
	switch _, err := os.Stat(filepath.Join(root, rel)); {
	case err == nil:
		return fmt.Errorf("%s makes %s's DNS, and autark8s.yaml states it too: run `autark8s update` to v0.2.0 first, which moves it to sync, or don't state dns yet", rel, cluster)
	case errors.Is(err, os.ErrNotExist):
		return nil
	default:
		return err
	}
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
		if name := cmp.Or(z.Below, z.Name); !slices.Contains(p.Names, name) {
			p.Names = append(p.Names, name)
		}
	}
	var providers []entail.DNSProvider
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		providers = append(providers, *byName[name])
	}
	return providers
}

// Stated says the cluster has DNS to make.
func (c Cluster) Stated() bool { return len(c.Zones) > 0 || len(c.Manual) > 0 }

// Plan decrypts the providers' credentials and lists what they hold.
func (c Cluster) Plan(ctx context.Context, env tool.Env) (Plan, error) {
	if err := loginAll(ctx, env, c.dns, c.drivers); err != nil {
		return Plan{}, err
	}
	return newPlan(ctx, c.Wanted, c.drivers)
}
