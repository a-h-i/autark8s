// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/planrun"
	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/declare"
	"github.com/a-h-i/autark8s/cli/internal/filechange"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

func componentCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "component",
		Short: "Add the platform's optional parts to a cluster",
	}
	cmd.AddCommand(componentAddCommand())
	return cmd
}

func componentAddCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add <cluster> <component>",
		Short: "Add an optional part of the platform to a cluster",
		Long: "Adds the component's entries to the cluster's `kustomization.yaml` files under `kubernetes/<cluster>/`, keeping what is there. An app also gets a folder of starter files under `kubernetes/<cluster>/apps/`, which the cluster owns from then on. A cluster that already has the component is left as it is.\n\n" +
			"Secrets are not written: the command says which files to add and which values to change before you push. LGTM is not added here: it comes with the project's ingest, which `autark8s observability set --cluster <cluster>` states.\n\n" +
			"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`.\n\nComponents:\n\n" + componentList(),
		Example:           "  autark8s cluster component add production infra:envoy-gateway\n  autark8s cluster component add production app:zot --apply",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completion.Names(completion.Cluster, completion.Component),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			p := model.Open(root)
			c, err := p.Cluster(args[0])
			if err != nil {
				return err
			}
			todo, err := c.AddComponent(args[1])
			if err != nil {
				return err
			}
			var saved model.Saved
			plan, err := syncplan.New(declare.Component(root, c, args[1], func(written model.Saved) { saved = written }))
			if err != nil {
				return err
			}
			// A fault that Check refuses gets no warning that the command does not use it.
			if err := c.Check(); err != nil {
				return err
			}
			warn(cmd, p)
			return planrun.Run{
				Plan: plan, Subject: args[0], Nothing: args[0] + " already has " + args[1],
				Question: "add " + args[1] + " to " + args[0] + "?", Unchanged: "nothing changed",
				Closing: func(ended syncplan.Results) []output.Part {
					if ended.Err() != nil {
						return filechange.Results(root, saved)
					}
					parts := filechange.Results(root, saved, declare.StarterFolders(args[0], args[1])...)
					return append(parts, declare.NextForComponent(todo))
				},
			}.Do(cmd)
		},
	}
	interact.AddApply(cmd)
	return cmd
}

// componentList is the components as a Markdown list, one line each.
func componentList() string {
	var lines []string
	for _, c := range component.List() {
		lines = append(lines, fmt.Sprintf("- `%s`: %s", c.Name, c.Summary))
	}
	return strings.Join(lines, "\n")
}
