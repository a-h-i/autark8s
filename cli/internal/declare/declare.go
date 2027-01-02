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
	title    string
	lines    []string
	messages []syncplan.Message
	// refuse is what the strategy refuses before the question, beside what the file itself breaks; nil refuses nothing.
	refuse func() error
}

// Next says what to do once a change of the cluster is stated.
func Next(cluster string) syncplan.Message {
	return syncplan.Message{Text: "next: `autark8s cluster sync " + cluster + "`, which makes the files that follow, then commit and push"}
}

// clusterTopology is the part, named after the cluster, that saves the change the cluster holds of its topology file. Where it holds
// none, the part has the messages alone. saved gets what was written.
func clusterTopology(c *model.Cluster, s stated, saved func(model.Saved)) syncplan.Part {
	part := syncplan.Part{Name: c.Name()}
	if !c.Files().Dirty() {
		if len(s.messages) > 0 {
			part.Steps = []syncplan.Step{{Messages: s.messages}}
		}
		return part
	}
	part.Steps = []syncplan.Step{{
		Title: s.title, Lines: s.lines, Messages: s.messages,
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
