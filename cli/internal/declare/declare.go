// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package declare holds the strategies of the commands that declare: each changes what the project states and nothing that follows
// from it, which a sync carries out.
package declare

import (
	"context"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

// stated is the change of one cluster's topology file, in the words of its strategy.
type stated struct {
	title string
	lines []string
	// refuse is what the strategy refuses before the question, beside what the file itself breaks; nil refuses nothing.
	refuse func() error
}

// clusterTopology is the part, named after the cluster, that saves the change the cluster holds of its topology file. It has no step
// where the cluster holds none. saved gets what was written.
func clusterTopology(c *model.Cluster, s stated, saved func(model.Saved)) syncplan.Part {
	part := syncplan.Part{Name: c.Name()}
	if !c.Files().Dirty() {
		return part
	}
	part.Steps = []syncplan.Step{{
		Title: s.title, Lines: s.lines,
		Preview: func(context.Context) error {
			if s.refuse != nil {
				if err := s.refuse(); err != nil {
					return err
				}
			}
			return c.Check()
		},
		Run: func(context.Context) error {
			written, err := c.Save()
			saved(written)
			return err
		},
	}}
	return part
}
