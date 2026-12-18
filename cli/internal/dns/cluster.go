// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns

import (
	"context"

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
// wants. It reads no credentials, and refuses what no driver's capability or fallback can make.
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
	return Cluster{Wanted: w, dns: d, drivers: drivers}, err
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
