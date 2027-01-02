// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package observability

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/effects"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

const slackFileHelp = "the Slack file, `kubernetes/<ingest>/apps/lgtm/" + entail.SlackFile + "`"

func slackCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "slack",
		Short: "Change which tenants' alerts go to Slack",
	}
	cmd.AddCommand(slackAddCommand(), slackRemoveCommand(), slackListCommand())
	return cmd
}

func slackAddCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add <tenant>...",
		Short: "Give tenants a place for their Slack webhook",
		Long: "Gives each tenant of the project's ingest an empty place in " + slackFileHelp + ", and makes and lists the file when there is none. A tenant is a cluster that sends, the ingest's own cluster, or `hosts`.\n\n" +
			"Fill in each webhook with the `sops edit` the command prints, and sync the ingest's cluster: from then on the tenant's alerts go to its webhook. Until then they are sent nowhere, and `autark8s check` fails on the empty value.\n\n" +
			"A tenant that has a place already is named and left. When one can't get a place, none does. The command refuses a name that is no tenant, and a tenant with an Alertmanager config of its own, which decides where its alerts go. It refuses every tenant until the ingest's cluster runs LGTM with its own `apps/lgtm/`.\n\n" +
			"Making the file needs no age key; adding to it needs an admin's. In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`.",
		Example:           "  autark8s observability slack add production hosts",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: completion.Repeated(completion.SlackAddable),
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeSlack(cmd, args, slackChange{entail.ForSlackAdd, "would give an empty place for its Slack webhook to: %s\n", "%s has a place for its Slack webhook already\n"})
		},
	}
	interact.AddApply(cmd)
	return cmd
}

func slackRemoveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <tenant>...",
		Short: "Stop sending tenants' alerts to Slack",
		Long: "Takes each tenant's webhook out of " + slackFileHelp + ", and writes the tenants' Alertmanager configs that follow, so its alerts are sent nowhere and still show in Grafana. With the last webhook the file goes too. It also takes out the webhook of a cluster that has left the project.\n\n" +
			"A name without a place in the file is named and left. The command refuses a tenant with an Alertmanager config of its own, which may read the webhook: change that config first, and take the webhook out with `sops edit`. When it refuses one, it changes none.\n\n" +
			"Taking out the last webhook needs no age key; any other needs an admin's. In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Commit and push the files, and Flux applies them.",
		Example:           "  autark8s observability slack remove production",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: completion.Repeated(completion.SlackRemovable),
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeSlack(cmd, args, slackChange{entail.ForSlackRemove, "would take out the Slack webhook of: %s\n", "%s has no place in the Slack webhooks\n"})
		},
	}
	interact.AddApply(cmd)
	return cmd
}

func slackListCommand() *cobra.Command {
	return &cobra.Command{
		Use:               "list [tenant]",
		Short:             "Show which tenants' alerts go to Slack",
		Long:              "Shows whether the alerts of each tenant of the project's ingest go to Slack, or those of one tenant, and why not. It names a webhook that is no tenant's. It reads the project's files and no cluster, needs no age key, prints no webhook, and changes nothing.",
		Example:           "  autark8s observability slack list\n  autark8s observability slack list production",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completion.Names(completion.SlackListed),
		RunE:              listSlack,
	}
}

// slackChange is what a command does with the tenants' places in the Slack file. The formats take the names: those it would change,
// and one that it leaves.
type slackChange struct {
	plan         func(context.Context, tool.Env, project.Ingest, []string) (entail.SlackPlan, error)
	would, leave string
}

func changeSlack(cmd *cobra.Command, names []string, change slackChange) error {
	env, err := flags.ProjectEnv(cmd)
	if err != nil {
		return err
	}
	out, p := cmd.OutOrStdout(), model.Open(env.Root())
	ingest, err := readIngest(p)
	if err != nil {
		return err
	}
	files, err := change.plan(cmd.Context(), env, ingest, names)
	if err != nil {
		return err
	}
	report.Elsewhere(cmd.ErrOrStderr(), p)
	for _, name := range files.Unchanged {
		fmt.Fprintf(out, change.leave, printable.Name(name))
	}
	if len(files.Changed) > 0 {
		fmt.Fprintf(out, change.would, strings.Join(files.Changed, ", "))
	}
	for _, c := range files.Changes {
		fmt.Fprintf(out, "would %s %s\n", c.Action, c.Path)
	}
	now, toFill := files.Tenants, files.Tenants
	now.Unfilled, toFill.Unknown = nil, nil
	for _, line := range effects.Tenants(now) {
		fmt.Fprintln(out, line)
	}
	if len(files.Changes) == 0 {
		fmt.Fprintln(out, "nothing changed")
		leftToFill(cmd, toFill)
		return nil
	}
	yes, err := interact.New(cmd).Confirm("make these changes?", "nothing changed")
	if err != nil || !yes {
		return err
	}
	if err := report.Save(cmd.Context(), out, env, files.Plan); err != nil {
		return err
	}
	if len(toFill.Unfilled) > 0 {
		leftToFill(cmd, toFill)
		return nil
	}
	fmt.Fprintln(out, "commit and push these files: Flux applies them")
	return nil
}

// leftToFill names the tenants whose webhook a person still has to fill in.
func leftToFill(cmd *cobra.Command, t entail.Tenants) {
	if len(t.Unfilled) == 0 {
		return
	}
	out := cmd.OutOrStdout()
	fmt.Fprintln(out, "left for you:")
	fmt.Fprintf(out, "  the alerts of %s go nowhere yet: fill in each webhook with `sops edit %s`\n", strings.Join(t.Unfilled, ", "), t.Slack)
	fmt.Fprintf(out, "  then run `autark8s cluster sync %s`, and commit and push. `autark8s check` fails until each is filled in\n", t.Ingest)
}

func readIngest(p *model.Project) (project.Ingest, error) {
	settings, err := p.Settings()
	if err != nil {
		return project.Ingest{}, err
	}
	return settings.Ingest()
}

func listSlack(cmd *cobra.Command, args []string) error {
	root, err := flags.ProjectRoot(cmd)
	if err != nil {
		return err
	}
	p := model.Open(root)
	ingest, err := readIngest(p)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	slack, err := entail.ReadSlack(root, ingest)
	var none *entail.NoSlackError
	if errors.As(err, &none) {
		fmt.Fprintln(out, none)
		return nil
	}
	if err != nil {
		return err
	}
	names := slack.Names()
	if len(args) > 0 {
		if !slices.Contains(names, args[0]) {
			return fmt.Errorf("%s is no tenant of the ingest, whose tenants are %s", printable.Name(args[0]), strings.Join(slack.Tenants.All, ", "))
		}
		names = args
	}
	report.Elsewhere(cmd.ErrOrStderr(), p)
	for _, name := range names {
		fmt.Fprintf(out, "%s: %s\n", printable.Name(name), slackState(slack, name))
	}
	return nil
}

// slackState says where the alerts of a name in the list go.
func slackState(s entail.Slack, name string) string {
	own := s.OwnConfig(name)
	switch {
	case own != "":
		return "its own config decides, " + own
	case !slices.Contains(s.Tenants.All, name):
		return fmt.Sprintf("no tenant of the ingest, with a place in the Slack webhooks: `%s` takes it out", effects.TakesOut(s.File, name))
	case !s.HasPlace(name):
		return "does not send to Slack"
	case !s.Keys[name]:
		return fmt.Sprintf("sends nowhere until its webhook is filled in, with `sops edit %s`", s.File)
	}
	return "sends to Slack"
}
