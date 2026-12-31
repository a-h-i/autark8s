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
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/model"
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
	return &cobra.Command{
		Use:               "add <cluster> <component>",
		Short:             "Add an optional part of the platform to a cluster",
		Long:              "Adds the component's entries to the cluster's `kustomization.yaml` files under `kubernetes/<cluster>/`, keeping what is there. An app also gets a folder of starter files under `kubernetes/<cluster>/apps/`, which the cluster owns from then on. A cluster that already has the component is left as it is.\n\nSecrets are not written: the command says which files to add and which values to change. LGTM is not added here: it comes with the project's ingest, which `autark8s observability set --cluster <cluster>` states.\n\nComponents:\n\n" + componentList(),
		Example:           "  autark8s cluster component add production infra:envoy-gateway\n  autark8s cluster component add production app:zot",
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
			guidance, err := c.AddComponent(args[1])
			if err != nil {
				return err
			}
			added := c.Files().Dirty()
			if err := c.Check(); err != nil {
				return err
			}
			warn(cmd, p)
			out := cmd.OutOrStdout()
			saved, err := c.Save()
			report.Saved(out, root, saved)
			if err != nil {
				return err
			}
			if !added {
				fmt.Fprintf(out, "%s already has %s\n", args[0], args[1])
				return nil
			}
			if len(guidance.Secrets)+len(guidance.Changes) > 0 {
				fmt.Fprintf(out, "before %s applies it:\n", args[0])
			}
			for _, s := range guidance.Secrets {
				fmt.Fprintf(out, "  add     %s: the Secret %s, with %s\n", s.File, s.Name, s.Keys)
			}
			for _, ch := range guidance.Changes {
				fmt.Fprintf(out, "  change  %s: %s\n", ch.File, ch.What)
			}
			if len(guidance.Secrets) > 0 {
				fmt.Fprintln(out, "a secret's file, with empty values to fill in: autark8s secret new <file> <key>... --k8s-secret <namespace>/<name>")
			}
			return nil
		},
	}
}

// componentList is the components as a Markdown list, one line each.
func componentList() string {
	var lines []string
	for _, c := range component.List() {
		lines = append(lines, fmt.Sprintf("- `%s`: %s", c.Name, c.Summary))
	}
	return strings.Join(lines, "\n")
}
