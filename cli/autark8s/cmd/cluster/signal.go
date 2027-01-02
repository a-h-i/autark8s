// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/planrun"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/declare"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/printable"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

const (
	signalNames = "The signals are `metrics`, `logs`, `audit` and `traces`."
	// signalsNext is the end of the help of a command that changes them.
	signalsNext = "In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Then run `autark8s cluster sync <cluster>`, which writes the files that follow and says what they do, and commit and push. Until then the cluster stays as it was, and `autark8s check` names the files that don't follow yet."
)

func signalCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "signal",
		Short: "Change what a cluster sends as telemetry",
	}
	cmd.AddCommand(signalAddCommand(), signalRemoveCommand(), signalListCommand())
	return cmd
}

func signalAddCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add <cluster> <signal>...",
		Short: "Send more signals from a cluster",
		Long: "Adds the signals to `telemetry.signals` in the cluster's topology file, after those it lists, and writes no other file. The other settings of the topology file stay as they are; its comments and layout may change. " + signalNames + "\n\n" +
			"A signal the file lists already is named and left. The cluster runs Alloy once the project states an ingest, and the command says when it states none. " +
			"It refuses to change the list of a cluster whose own kustomization lists Alloy, since the list decides nothing there.\n\n" +
			signalsNext,
		Example:           "  autark8s cluster signal add ci traces\n  autark8s cluster signal add ci metrics logs --apply",
		Args:              cobra.MinimumNArgs(2),
		ValidArgsFunction: completion.AddSignals,
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeSignals(cmd, args[0], func(c *model.Cluster) (model.SignalChange, error) { return c.AddSignals(args[1:]...) })
		},
	}
	interact.AddApply(cmd)
	return cmd
}

func signalRemoveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <cluster> <signal>...",
		Short: "Stop sending signals from a cluster",
		Long: "Takes the signals out of `telemetry.signals` in the cluster's topology file, and writes no other file. The other settings of the topology file stay as they are; its comments and layout may change. " + signalNames + "\n\n" +
			"A signal the file does not list is named and left. Without its last signal the cluster runs no Alloy after the sync, and its alert rules are no longer synced; the list stays as `[]`, and the credential file stays in the project. " +
			"The command stops before it asks when an addition of the cluster's own needs what would go: anything of its own for Alloy with the last signal, or a filter in a `traces-drop.alloy` file of its own with `traces`. `autark8s check` finds a filter it does not see, such as one in a patch. " +
			"It refuses to change the list of a cluster whose own kustomization lists Alloy, since the list decides nothing there.\n\n" +
			signalsNext,
		Example:           "  autark8s cluster signal remove ci audit",
		Args:              cobra.MinimumNArgs(2),
		ValidArgsFunction: completion.RemoveSignals,
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeSignals(cmd, args[0], func(c *model.Cluster) (model.SignalChange, error) { return c.RemoveSignals(args[1:]...) })
		},
	}
	interact.AddApply(cmd)
	return cmd
}

func signalListCommand() *cobra.Command {
	return &cobra.Command{
		Use:               "list [cluster]",
		Short:             "Show what each cluster states that it sends as telemetry",
		Long:              "Shows what is stated: the signals each cluster lists in `telemetry.signals` of its topology file, or those of one cluster, and why a cluster sends nothing. After a change that no sync has carried out yet, `autark8s check` names the files that don't follow. It reads the project's files and no cluster, and changes nothing.",
		Example:           "  autark8s cluster signal list\n  autark8s cluster signal list ci",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completion.Names(completion.Cluster),
		RunE:              listSignals,
	}
}

// changeSignals states the change of the cluster's list of signals, and nothing that follows from it.
func changeSignals(cmd *cobra.Command, cluster string, apply func(*model.Cluster) (model.SignalChange, error)) error {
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
	plan, err := syncplan.New(declare.Signals(c, change, used, func(s model.Saved) { report.Saved(cmd.OutOrStdout(), root, s) }))
	if err != nil {
		return err
	}
	warn(cmd, p)
	return planrun.Run{
		Plan: plan, Subject: cluster, Nothing: "nothing changed",
		Question: "make this change to " + cluster + "?", Unchanged: "nothing changed",
		Closing: func(ended syncplan.Results) []syncplan.Message {
			if ended.Err() != nil {
				return nil
			}
			return []syncplan.Message{declare.Next(cluster)}
		},
	}.Do(cmd)
}

// readSignals is what the cluster's topology file states of its signals.
func readSignals(p *model.Project, name string) (topology.Cluster, error) {
	c, err := p.Cluster(name)
	if err != nil {
		return topology.Cluster{}, err
	}
	return c.Read("telemetry")
}

func listSignals(cmd *cobra.Command, args []string) error {
	root, err := flags.ProjectRoot(cmd)
	if err != nil {
		return err
	}
	p := model.Open(root)
	settings, err := p.Settings()
	if err != nil {
		return err
	}
	ingest, err := settings.Ingest()
	if err != nil {
		return err
	}
	clusters := args
	if len(clusters) == 0 {
		if clusters, err = topology.Clusters(root); err != nil {
			return err
		}
	}
	var lines []string
	var broken []error
	for _, name := range clusters {
		c, err := readSignals(p, name)
		var refused *topology.NameError
		if len(args) == 0 && errors.As(err, &refused) {
			lines, broken = append(lines, printable.Text(name)+": broken"), append(broken, refused)
			continue
		}
		if err != nil {
			return err
		}
		signals, err := c.Signals()
		if err != nil {
			return err
		}
		alloy, err := entail.AlloyOf(root, c, ingest)
		if err != nil {
			return err
		}
		line := declare.Listed(signals)
		switch {
		case alloy.ByHand:
			line = "its own files decide: " + project.OwnControllers(name) + " lists Alloy itself"
		case !c.StatesSignals():
			line += ": it states no signals"
		case len(signals) == 0:
			line += ", as stated: its list is empty"
		case alloy.NoLGTM:
			line += ": none is sent until " + name + " runs LGTM"
		case alloy.Lacks != "":
			line += ": none is sent without its credential, " + alloy.Lacks
		}
		lines = append(lines, name+": "+line)
	}
	if !ingest.Stated() {
		lines = append(lines, "nothing is sent: "+declare.NoIngest)
	}
	warn(cmd, p)
	for _, line := range lines {
		fmt.Fprintln(cmd.OutOrStdout(), line)
	}
	if len(broken) > 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "\nBroken clusters:\n%v\n", errors.Join(broken...))
	}
	return nil
}
