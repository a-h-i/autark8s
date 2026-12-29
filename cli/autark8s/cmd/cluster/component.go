// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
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
		Long:              "Adds the component's entries to the cluster's `kustomization.yaml` files under `kubernetes/<cluster>/`, keeping what is there. An app also gets a folder of starter files under `kubernetes/<cluster>/apps/`, which the cluster owns from then on. A cluster that already has the component is left as it is.\n\nSecrets are not written: the command says which files to add and which values to change. The exception is the list of users that the ingest accepts, which comes with `app:lgtm`: it has every cluster and the hosts that have a password already.\n\nComponents:\n\n" + componentList(),
		Example:           "  autark8s cluster component add production infra:envoy-gateway\n  autark8s cluster component add production app:zot",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completion.Names(completion.Cluster, completion.Component),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			lgtm := args[1] == "app:lgtm"
			env, list, err := tool.Env{}, entail.Plan{}, error(nil)
			if lgtm {
				if env, err = tool.For(root); err != nil {
					return err
				}
				if list, err = entail.ForReceiver(cmd.Context(), env); err != nil {
					return err
				}
			}
			added, err := project.AddComponent(root, args[0], args[1])
			report.Created(cmd.OutOrStdout(), root, added.Created...)
			report.Changed(cmd.OutOrStdout(), root, added.Changed...)
			if err != nil {
				return err
			}
			var notes []string
			var unlisted error
			if lgtm {
				if err := list.Write(cmd.Context(), env); err != nil {
					unlisted = fmt.Errorf("%s is not made, the users the ingest accepts: `autark8s cluster sync %s` makes it: %w", list.Passwords.List, args[0], err)
				} else {
					added.Secrets = slices.DeleteFunc(added.Secrets, func(s component.Secret) bool { return s.File == list.Passwords.List })
					report.Plan(cmd.OutOrStdout(), list)
					notes = listNotes(list.Passwords)
				}
				if len(added.Changed)+len(added.Created) == 0 && len(list.Changes) > 0 {
					return unlisted
				}
			}
			if len(added.Changed)+len(added.Created) == 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "%s already has %s\n", args[0], args[1])
				return nil
			}
			out := cmd.OutOrStdout()
			for _, line := range notes {
				fmt.Fprintln(out, line)
			}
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
				fmt.Fprintln(out, "a secret's file, with empty values to fill in: autark8s secret new <file> <key>... --k8s-secret <namespace>/<name>")
			}
			return unlisted
		},
	}
}

// listNotes say what is left of the ingest's list, for a command that was to make it.
func listNotes(p entail.Passwords) []string {
	notes := report.Passwords(p)
	switch {
	case p.NoList && len(p.Unopened) == 0:
		notes = append(notes, fmt.Sprintf("%s, the users the ingest accepts, is made with the first password: by `autark8s cluster sync` or `cluster add` of a cluster that sends, or by `autark8s host configure`", p.List))
	case p.NoList || slices.Contains(p.Unopened, p.List):
		notes = append(notes, fmt.Sprintf("left %s, the users the ingest accepts, as no key here opens %s: an admin makes it with `autark8s cluster sync %s`", p.List, strings.Join(p.Unopened, ", "), p.Ingest))
	}
	return notes
}

// componentList is the components as a Markdown list, one line each.
func componentList() string {
	var lines []string
	for _, c := range component.List() {
		lines = append(lines, fmt.Sprintf("- `%s`: %s", c.Name, c.Summary))
	}
	return strings.Join(lines, "\n")
}
