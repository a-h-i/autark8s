// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremoval

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/capacity"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// CheckRoom refuses a plan that moves a VM to a host without room for it, reading the capacity of a copy of the topology with the plan made.
func (p Plan) CheckRoom(ctx context.Context, env tool.Env) error {
	if !slices.ContainsFunc(p.Clusters, func(c Change) bool { return len(c.Moves) > 0 }) {
		return nil
	}
	copied, err := os.MkdirTemp("", "autark8s-host-remove.")
	if err != nil {
		return err
	}
	defer os.RemoveAll(copied)
	if err := p.copyTopology(env.Root(), copied); err != nil {
		return err
	}
	rooms, err := capacity.Rooms(ctx, env, filepath.Join(copied, "topology"))
	if err != nil {
		return err
	}
	return p.refuseFull(rooms)
}

// copyTopology writes under dir what the room is worked out from: the destinations' host files and the cluster files, as the plan leaves them.
func (p Plan) copyTopology(root, dir string) error {
	edited := map[string][]byte{}
	var paths []string
	for _, c := range p.Clusters {
		if c.EditsFile {
			edited[topology.ClusterFile("", c.Cluster)] = c.file
		}
		for _, m := range c.Moves {
			if path := topology.HostFile("", m.To); !slices.Contains(paths, path) {
				paths = append(paths, path)
			}
		}
	}
	clusters, err := topology.Clusters(root)
	if err != nil {
		return err
	}
	for _, c := range clusters {
		paths = append(paths, topology.ClusterFile("", c))
	}
	for _, path := range paths {
		content, planned := edited[path]
		if !planned {
			content, planned = p.read[path]
		}
		if !planned {
			if content, err = os.ReadFile(filepath.Join(root, path)); err != nil {
				return err
			}
		}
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

func (p Plan) refuseFull(rooms map[string]capacity.Room) error {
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
	return fmt.Errorf("there is no room for these moves:\n  %s\nmove a VM elsewhere, or drop it; `autark8s host capacity` shows what each host has", strings.Join(full, "\n  "))
}
