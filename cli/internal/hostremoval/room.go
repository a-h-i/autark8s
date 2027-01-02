// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremoval

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/capacity"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// CheckRoom refuses a plan that moves a VM to a host without room for it, or apart from a VM of its cluster that no vSwitch joins it with.
// The room is read from a copy of the topology with the plan made.
func (p Plan) CheckRoom(ctx context.Context, env tool.Env) error {
	if !slices.ContainsFunc(p.Clusters, func(c Change) bool { return len(c.Moves) > 0 }) {
		return nil
	}
	clusters, err := p.topology()
	if err != nil {
		return err
	}
	if err := p.refuseSplit(env.Root(), clusters); err != nil {
		return err
	}
	copied, err := os.MkdirTemp("", "autark8s-host-remove.")
	if err != nil {
		return err
	}
	defer os.RemoveAll(copied)
	if err := p.copyTopology(copied); err != nil {
		return err
	}
	rooms, err := capacity.Rooms(ctx, env, filepath.Join(copied, "topology"))
	if err != nil {
		return err
	}
	return p.refuseFull(rooms, p.pinned(clusters))
}

// topology is every cluster of the project as the plan leaves it.
func (p Plan) topology() ([]topology.Cluster, error) {
	var clusters []topology.Cluster
	for _, name := range slices.Sorted(maps.Keys(p.clusters)) {
		c, err := topology.ParseCluster(topology.ClusterFile("", name), p.clusters[name].Topology())
		if err != nil {
			return nil, err
		}
		clusters = append(clusters, c)
	}
	return clusters, nil
}

// refuseSplit refuses moves that put a cluster on no vSwitch on two hosts. One that was on two before may go on.
func (p Plan) refuseSplit(root string, clusters []topology.Cluster) error {
	// Where they can't be read, a cluster that the moves put on two hosts can't be judged, and no other is stopped.
	switches, unread := topology.VSwitchClusters(os.ReadFile, root)
	for _, split := range topology.CheckVMs(nil, clusters, switches, true) {
		name := split.Clusters[0]
		before, err := topology.ReadCluster(root, name)
		if err != nil {
			return err
		}
		if len(topology.CheckVMs(nil, []topology.Cluster{before}, switches, true)) > 0 {
			continue
		}
		if unread != nil {
			return unread
		}
		return fmt.Errorf("%s would have VMs on two hosts and is on no vSwitch, which `autark8s cluster sync` refuses: move all its VMs to one host, or first join a vSwitch (`autark8s vswitch cluster add <vswitch> %s`)", name, name)
	}
	return nil
}

// pinned is, for each destination, the clusters with exclusive VMs there once the plan is made.
func (p Plan) pinned(clusters []topology.Cluster) map[string][]string {
	pinned := map[string][]string{}
	for _, c := range p.Clusters {
		for _, m := range c.Moves {
			pinned[m.To] = topology.Pinned(m.To, clusters)
		}
	}
	return pinned
}

// copyTopology writes under dir what the room is worked out from: the destinations' host files and the cluster files, as the plan leaves them.
func (p Plan) copyTopology(dir string) error {
	files := map[string][]byte{}
	for name, held := range p.clusters {
		files[topology.ClusterFile("", name)] = held.Topology()
	}
	for _, c := range p.Clusters {
		for _, m := range c.Moves {
			destination, err := p.project.Host(m.To)
			if err != nil {
				return err
			}
			files[topology.HostFile("", m.To)] = destination.Topology()
		}
	}
	for path, content := range files {
		to := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(to, content, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (p Plan) refuseFull(rooms map[string]capacity.Room, pinned map[string][]string) error {
	var full []string
	add := func(format string, args ...any) {
		if line := fmt.Sprintf(format, args...); !slices.Contains(full, line) {
			full = append(full, line)
		}
	}
	for _, c := range p.Clusters {
		for _, m := range c.Moves {
			room, known := rooms[m.To]
			if !known {
				return fmt.Errorf("can't tell whether %s has room for %s: topology/hosts/%s.yaml gives no capacity", m.To, m.VM, m.To)
			}
			if room.MemoryMiB < 0 {
				add("%s: memory would be over by %g MiB", m.To, -room.MemoryMiB)
			}
			if room.ExclusiveCPUs < 0 {
				add("%s: exclusive CPUs would be over by %g", m.To, -room.ExclusiveCPUs)
			}
			for _, other := range pinned[m.To] {
				if m.Exclusive && other != c.Cluster {
					add("%s: no room for the exclusive VM %s, as the cluster %s has exclusive VMs there; cpu_pool: shared is the other way", m.To, m.VM, other)
				}
			}
			for _, name := range m.Pools {
				gib, offered := room.PoolGiB[name]
				switch {
				case !offered:
					add("%s: it has no storage pool %s, which %s uses", m.To, name, m.VM)
				case gib < 0:
					add("%s: the storage pool %s would be over by %g GiB", m.To, name, -gib)
				}
			}
		}
	}
	if len(full) == 0 {
		return nil
	}
	return fmt.Errorf("there is no room for these moves:\n  %s\nmove a VM elsewhere, or drop a worker; `autark8s host capacity` shows what each host has\na cluster in no vSwitch file keeps all its VMs on one host\nto keep a control plane that has no room, add a server first: %s", strings.Join(full, "\n  "), addServerFirst)
}
