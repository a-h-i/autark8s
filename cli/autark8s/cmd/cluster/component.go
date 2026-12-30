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
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/model"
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
		Long:              "Adds the component's entries to the cluster's `kustomization.yaml` files under `kubernetes/<cluster>/`, keeping what is there. An app also gets a folder of starter files under `kubernetes/<cluster>/apps/`, which the cluster owns from then on. A cluster that already has the component is left as it is.\n\nSecrets are not written: the command says which files to add and which values to change. The exception is the list of users that the ingest accepts, which comes with `app:lgtm`: it has every cluster and the hosts that have a password already.\n\nWith `app:lgtm` the command also writes the files that follow from it, as `autark8s cluster sync <cluster> --files-only` does: the cluster's own Alloy, and what the ingest knows of its tenants, in `apps/lgtm/generated/`.\n\nComponents:\n\n" + componentList(),
		Example:           "  autark8s cluster component add production infra:envoy-gateway\n  autark8s cluster component add production app:zot",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completion.Names(completion.Cluster, completion.Component),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			env, files := tool.Env{}, entail.Plan{}
			lgtm := args[1] == "app:lgtm"
			p := model.Open(root)
			read := p.Cluster
			if lgtm {
				read = p.WholeCluster
			}
			c, err := read(args[0])
			if err != nil {
				return err
			}
			var ingest project.Ingest
			if lgtm {
				if ingest, err = entailingIngest(p); err != nil {
					return err
				}
			}
			guidance, err := c.AddComponent(args[1])
			if err != nil {
				return err
			}
			if lgtm {
				if env, files, err = planReceiver(cmd, root, args[0], ingest); err != nil {
					return err
				}
			}
			if err := c.Check(); err != nil {
				return err
			}
			warn(cmd, p)
			nameRetention(cmd, files)
			saved, err := c.Save()
			report.Created(cmd.OutOrStdout(), root, saved.Created...)
			report.Changed(cmd.OutOrStdout(), root, saved.Changed...)
			if err != nil {
				return err
			}
			var notes []string
			var unwritten error
			if lgtm {
				if err := files.Write(cmd.Context(), env); err != nil {
					unwritten = fmt.Errorf("%s is not made, the users the ingest accepts, nor the files that follow from LGTM: `autark8s cluster sync %s` makes them: %w", files.Passwords.List, args[0], err)
				} else {
					guidance.Secrets = slices.DeleteFunc(guidance.Secrets, func(s component.Secret) bool { return s.File == files.Passwords.List })
					report.Plan(cmd.OutOrStdout(), files)
					notes = append(listNotes(files.Passwords), slackNote(files.Tenants)...)
				}
				if len(saved.Changed)+len(saved.Created) == 0 && len(files.Changes) > 0 {
					return unwritten
				}
			}
			if len(saved.Changed)+len(saved.Created) == 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "%s already has %s\n", args[0], args[1])
				return nil
			}
			out := cmd.OutOrStdout()
			for _, line := range notes {
				fmt.Fprintln(out, line)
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
			return unwritten
		},
	}
}

// planReceiver plans what follows from LGTM on the ingest's cluster. It is empty for another cluster, which can't have LGTM.
func planReceiver(cmd *cobra.Command, root, cluster string, ingest project.Ingest) (tool.Env, entail.Plan, error) {
	env, err := tool.For(root)
	if err != nil || ingest.Cluster != cluster {
		return env, entail.Plan{}, err
	}
	c, err := dns.Read(cmd.Context(), env, cluster)
	if err != nil {
		return env, entail.Plan{}, err
	}
	files, err := entail.ForReceiver(cmd.Context(), env, ingest, c.Bridge())
	return env, files, err
}

// slackNote says how the tenants' alerts get to Slack, for a project without the file of its webhooks.
func slackNote(t entail.Tenants) []string {
	if len(t.Known) == 0 {
		return nil
	}
	return []string{fmt.Sprintf("no tenant's alerts are sent anywhere yet. To send them to Slack, make the file of the webhooks with `autark8s secret new --k8s-secret lgtm/alertmanager-slack %s %s`, fill it in with `sops edit`, and run `autark8s cluster sync %s`", t.Slack, strings.Join(t.Known, " "), t.Ingest)}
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
