// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/planrun"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/declare"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

// strategy states a change that was made to the cluster in memory.
type strategy[Change any] func(c *model.Cluster, change Change, used *model.Resolved, saved func(model.Saved)) syncplan.Part

// changeTopology states what apply changes in the cluster's topology file, and nothing that follows from it.
func changeTopology[Change any](cmd *cobra.Command, cluster string, state strategy[Change], apply func(*model.Cluster) (Change, error)) error {
	root, err := flags.ProjectRoot(cmd)
	if err != nil {
		return err
	}
	p := model.Open(root)
	c, err := p.WholeCluster(cluster)
	if err != nil {
		return err
	}
	change, err := apply(c)
	if err != nil {
		return err
	}
	used, err := c.ResolveToEdit()
	if err != nil {
		return err
	}
	plan, err := syncplan.New(state(c, change, used, func(s model.Saved) { report.Saved(cmd.OutOrStdout(), root, s) }))
	if err != nil {
		return err
	}
	warn(cmd, p)
	return planrun.Run{
		Plan: plan, Subject: cluster, Nothing: "nothing changed",
		Question: "make this change to " + cluster + "?", Unchanged: "nothing changed",
		Closing: func(ended syncplan.Results) []output.Part {
			if ended.Err() != nil {
				return nil
			}
			return planrun.Messages(declare.Next(cluster))
		},
	}.Do(cmd)
}
