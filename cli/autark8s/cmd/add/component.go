// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package add

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

func componentCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "component <cluster> <component>",
		Short:   "Add an optional part of the platform to a cluster",
		Long:    "Adds the component's entries to the cluster's `kustomization.yaml` files under `kubernetes/<cluster>/`, keeping what is there. An app also gets a folder of starter files under `kubernetes/<cluster>/apps/`, which the cluster owns from then on. A cluster that already has the component is left as it is.\n\nSecrets are not written: the command says which files to add and which values to change.\n\nComponents:\n\n" + componentList(),
		Example: "  autark8s add component production infra:envoy-gateway\n  autark8s add component production app:zot",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			added, err := project.AddComponent(root, args[0], args[1])
			for _, path := range added.Created {
				fmt.Fprintf(cmd.OutOrStdout(), "created %s\n", path)
			}
			for _, path := range added.Changed {
				fmt.Fprintf(cmd.OutOrStdout(), "changed %s\n", path)
			}
			if err != nil {
				return err
			}
			if len(added.Changed)+len(added.Created) == 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "%s already has %s\n", args[0], args[1])
				return nil
			}
			out := cmd.OutOrStdout()
			if len(added.Secrets)+len(added.Changes) > 0 {
				fmt.Fprintf(out, "before %s applies it:\n", args[0])
			}
			for _, s := range added.Secrets {
				fmt.Fprintf(out, "  add     %s: the Secret %s, with %s\n", s.File, s.Name, s.Keys)
			}
			for _, ch := range added.Changes {
				fmt.Fprintf(out, "  change  %s: %s\n", ch.File, ch.What)
			}
			if len(added.Secrets) > 0 {
				fmt.Fprintln(out, "a secret's file, with empty values to fill in: autark8s-secret-skeleton --secret <namespace/name> <file> <key>...")
			}
			if added.Next != "" {
				fmt.Fprintf(out, "next: %s\n", added.Next)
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
