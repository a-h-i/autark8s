// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clustersync

import (
	"context"
	"fmt"

	"filippo.io/age"

	"github.com/a-h-i/autark8s/cli/internal/etcdtake"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Snapshot saves etcd to the current folder for the project's admins.
type Snapshot struct {
	Env        tool.Env
	Cluster    topology.Cluster
	Folder     string
	Recipients []age.Recipient
	Tell       func(syncplan.Message)
	saved      string
}

func (s *Snapshot) part() syncplan.Part {
	return syncplan.Part{Name: SnapshotStep, Steps: []syncplan.Step{{
		Title: "etcd snapshot, saved encrypted in the current folder", Lines: []string{"create " + s.Cluster.Name + "-<time>.snap.zst.age"},
		Run: func(ctx context.Context) error {
			taken, err := etcdtake.Take(ctx, s.Env, s.Cluster, "", s.Folder, s.Recipients)
			if err != nil {
				return err
			}
			s.saved = taken.Path
			s.Tell(syncplan.Message{Text: fmt.Sprintf("saved an etcd snapshot from %s in %s", taken.Node, taken.Path)})
			return nil
		},
	}}}
}
