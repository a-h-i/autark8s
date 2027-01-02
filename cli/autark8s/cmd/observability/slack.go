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
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/planrun"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/declare"
	"github.com/a-h-i/autark8s/cli/internal/effects"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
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
			"Fill in each webhook with the `sops edit` the command prints, run `autark8s cluster sync` for the ingest's cluster, and commit and push: from then on the tenant's alerts go to its webhook. Until then they are sent nowhere, and `autark8s check` fails on the empty value.\n\n" +
			"A tenant that has a place already is named and left. When one can't get a place, none does. The command refuses a name that is no tenant, and a tenant with an Alertmanager config of its own, which decides where its alerts go. It refuses every tenant until the ingest's cluster runs LGTM with its own `apps/lgtm/`.\n\n" +
			"Making the file needs no age key; adding to it needs an admin's. In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`.",
		Example:           "  autark8s observability slack add production hosts",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: completion.Repeated(completion.SlackAddable),
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeSlack(cmd, args, slackChange{entail.AddSlack, declare.SlackPlaces, declare.SlackPlacesNext})
		},
	}
	interact.AddApply(cmd)
	return cmd
}

func slackRemoveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <tenant>...",
		Short: "Stop sending tenants' alerts to Slack",
		Long: "Takes each tenant's webhook out of " + slackFileHelp + ". With the last webhook the file goes too. It also takes out the webhook of a cluster that has left the project.\n\n" +
			"Run `autark8s cluster sync` for the ingest's cluster before you push. It writes the tenant's Alertmanager config anew, so that its alerts are sent nowhere and still show in Grafana. If you push first, the tenant has no Alertmanager until you push the sync: its config still reads the webhook.\n\n" +
			"A name without a place in the file is named and left. The command refuses a tenant with an Alertmanager config of its own, which may read the webhook: change that config first, and take the webhook out with `sops edit`. When it refuses one, it changes none.\n\n" +
			"Taking out the last webhook needs no age key; any other needs an admin's. In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`.",
		Example:           "  autark8s observability slack remove production",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: completion.Repeated(completion.SlackRemovable),
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeSlack(cmd, args, slackChange{entail.RemoveSlack, declare.NoSlack, declare.NoSlackNext})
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

// slackChange is what a command does with the tenants' places in the Slack file: it makes the change in memory, states it, and says what
// is next.
type slackChange struct {
	apply func(context.Context, tool.Env, project.Ingest, []string) (entail.SlackChange, error)
	state func(string, entail.SlackChange, func(model.Saved)) syncplan.Part
	next  func(entail.SlackChange) []output.Part
}

func changeSlack(cmd *cobra.Command, names []string, c slackChange) error {
	env, err := flags.ProjectEnv(cmd)
	if err != nil {
		return err
	}
	p := model.Open(env.Root())
	ingest, err := readIngest(p)
	if err != nil {
		return err
	}
	change, err := c.apply(cmd.Context(), env, ingest, names)
	if err != nil {
		return err
	}
	saved := func(s model.Saved) { report.Saved(cmd.OutOrStdout(), env.Root(), s) }
	return planrun.Declared(cmd, p, ingest.Cluster, c.state(env.Root(), change, saved), c.next(change)...)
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
