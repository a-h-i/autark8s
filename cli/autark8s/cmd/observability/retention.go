// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package observability

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

const (
	retentionScope = "The scope is `clusters` for every cluster of the project, `hosts` for its hosts, or the name of one cluster, whose own periods win over those of `clusters`. " +
		"The signals are `metrics`, `logs`, `audit` and `traces`; the hosts have no traces."
	retentionWrites = "It also writes the files that follow for every cluster of the project that runs LGTM, and nothing else `autark8s cluster sync` would bring. Where none runs it, the command says that the periods have no effect yet.\n\n" +
		"A period that becomes shorter is named first: once the change has reached the cluster, what is older is deleted for good. " +
		"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Commit and push the files, and Flux applies them."
)

func retentionCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "retention",
		Short: "Change how long telemetry is kept",
	}
	cmd.AddCommand(retentionSetCommand(), retentionUnsetCommand(), retentionListCommand())
	return cmd
}

func retentionSetCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set <scope> <signal>=<period>...",
		Short: "State how long signals are kept",
		Long: "States how long LGTM keeps the signals: in `observability.retention` of `" + project.File + "` for `clusters` and `hosts`, and in `telemetry.retention` of its topology file for one cluster, whose comments and layout may change. " + retentionScope + "\n\n" +
			"A period is a Prometheus duration of `24h` or more, such as `48h`, `30d`, `4w` or `1y`. The scope's other periods stay. A period the scope states already is named and left. When one can't be set, none is.\n\n" +
			retentionWrites,
		Example: "  autark8s observability retention set clusters metrics=60d traces=4w\n" +
			"  autark8s observability retention set hosts logs=2y\n" +
			"  autark8s observability retention set ci logs=14d --apply",
		Args:              cobra.MinimumNArgs(2),
		ValidArgsFunction: completion.SetRetention,
		RunE: func(cmd *cobra.Command, args []string) error {
			periods, err := givenPeriods(args[1:])
			if err != nil {
				return err
			}
			return changeRetention(cmd, args[0], "%s: states this period for %s already\n", func(p *model.Project) (model.RetentionChange, error) {
				return p.SetRetention(args[0], periods)
			})
		},
	}
	interact.AddApply(cmd)
	return cmd
}

func retentionUnsetCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "unset <scope> <signal>...",
		Short: "Take out how long signals are kept",
		Long: "Takes the periods the scope states for the signals out, so that the next one holds: for one cluster that of `clusters`, and otherwise the platform's. " + retentionScope + "\n\n" +
			"A signal the scope states no period for is named and left.\n\n" +
			retentionWrites,
		Example:           "  autark8s observability retention unset ci logs",
		Args:              cobra.MinimumNArgs(2),
		ValidArgsFunction: completion.UnsetRetention,
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeRetention(cmd, args[0], "%s: states no period for %s\n", func(p *model.Project) (model.RetentionChange, error) {
				return p.UnsetRetention(args[0], args[1:]...)
			})
		},
	}
	interact.AddApply(cmd)
	return cmd
}

func retentionListCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "list [scope]",
		Short: "Show how long each tenant's signals are kept, and who says so",
		Long: "Shows how long each signal of every cluster and of the hosts is kept, or of one of them, and who states it: the `cluster` in its topology file, the `project` in `" + project.File + "`, or else the `platform`. " +
			"The line `clusters` has the periods of every tenant without its own, such as a writer from another project.\n\n" +
			"It shows what the project's files state. A patch of your own of Mimir, Loki or Tempo that sets a period wins over that, and is not shown. `autark8s check` names the files of an LGTM that do not follow yet. The command reads no cluster, and changes nothing.",
		Example:           "  autark8s observability retention list\n  autark8s observability retention list ci",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completion.Names(completion.RetentionScope),
		RunE:              listRetention,
	}
}

// givenPeriods reads `<signal>=<period>` arguments, each signal once.
func givenPeriods(args []string) (topology.Retention, error) {
	periods := topology.Retention{}
	for _, arg := range args {
		signal, period, both := strings.Cut(arg, "=")
		if !both {
			return nil, fmt.Errorf("%s is no period: give <signal>=<period>, such as logs=30d", printable.Name(arg))
		}
		if _, twice := periods[signal]; twice {
			return nil, fmt.Errorf("%s has two periods: give one", printable.Name(signal))
		}
		periods[signal] = period
	}
	return periods, nil
}

// changeRetention applies the change to the scope's periods, and brings every LGTM's files in line. The format unchanged takes the
// scope and the signals that change nothing.
func changeRetention(cmd *cobra.Command, scope, unchanged string, apply func(*model.Project) (model.RetentionChange, error)) error {
	env, err := flags.ProjectEnv(cmd)
	if err != nil {
		return err
	}
	out, p := cmd.OutOrStdout(), model.Open(env.Root())
	ingest, err := readIngest(p)
	if err != nil {
		return err
	}
	change, err := apply(p)
	if err != nil {
		return err
	}
	files, err := entail.ForStatedRetention(env.Root(), change.Files, ingest)
	if err != nil {
		return err
	}
	report.Elsewhere(cmd.ErrOrStderr(), p)
	for _, line := range report.Retention(files.Retention) {
		fmt.Fprintln(out, line)
	}
	if len(change.NoChange) > 0 {
		fmt.Fprintf(out, unchanged, scope, strings.Join(change.NoChange, ", "))
	}
	if len(change.Changed) > 0 {
		fmt.Fprintf(out, "%s: states %s, and would state %s\n", scope, statedPeriods(change.Was), statedPeriods(change.Is))
	}
	for _, c := range files.Changes {
		fmt.Fprintf(out, "would %s %s\n", c.Action, c.Path)
	}
	for _, line := range report.Tenants(files.Tenants) {
		fmt.Fprintln(out, line)
	}
	if len(files.Changes) == 0 {
		fmt.Fprintln(out, "nothing changed")
		return nil
	}
	yes, err := interact.New(cmd).Confirm("make these changes?", "nothing changed")
	if err != nil || !yes {
		return err
	}
	if err := report.Save(cmd.Context(), out, env, files); err != nil {
		return err
	}
	fmt.Fprintln(out, "commit and push these files: Flux applies them")
	return nil
}

// statedPeriods is the periods for a person, as they are written.
func statedPeriods(periods topology.Retention) string {
	var stated []string
	for _, signal := range topology.SignalNames() {
		if periods[signal] != "" {
			stated = append(stated, signal+"="+periods[signal])
		}
	}
	if len(stated) == 0 {
		return "no period"
	}
	return strings.Join(stated, " ")
}

func listRetention(cmd *cobra.Command, args []string) error {
	root, err := flags.ProjectRoot(cmd)
	if err != nil {
		return err
	}
	p := model.Open(root)
	if len(args) > 0 {
		if err := p.CheckRetentionScope(args[0]); err != nil {
			return err
		}
	}
	stated, err := entail.ReadPeriods(root)
	if err != nil {
		return err
	}
	clusters, err := p.Clusters()
	if err != nil {
		return err
	}
	// A cluster that has the name of a scope is no scope of its own.
	clusters = slices.DeleteFunc(clusters, func(c string) bool { return c == topology.AllClusters || c == topology.HostsTenant })
	stacks, _, err := entail.LGTMStacks(root)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	for _, scope := range append([]string{topology.AllClusters, topology.HostsTenant}, clusters...) {
		if len(args) > 0 && args[0] != scope {
			continue
		}
		tenant := scope
		if scope == topology.AllClusters {
			tenant = ""
		}
		fmt.Fprintf(out, "%s: %s\n", scope, periodsInForce(stated, tenant))
	}
	if len(stacks) == 0 {
		fmt.Fprintln(out, "no cluster of this project runs LGTM: these periods have no effect yet")
	}
	return nil
}

// periodsInForce is each signal's period of the tenant, or of every cluster without its own for an empty one, with who states it.
func periodsInForce(stated entail.Periods, tenant string) string {
	signals := topology.SignalNames()
	if tenant == topology.HostsTenant {
		signals = topology.HostSignals()
	}
	var all []string
	for _, signal := range signals {
		period, by := stated.StatedBy(tenant, signal)
		all = append(all, fmt.Sprintf("%s %s (%s)", signal, report.Period(period), by))
	}
	return strings.Join(all, ", ")
}
