// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/atomicfile"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

const (
	signalNames = "The signals are `metrics`, `logs`, `audit` and `traces`."
	noIngest    = "the project states no ingest: state one with `autark8s observability set`"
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
		Long: "Adds the signals to `telemetry.signals` in the cluster's topology file, after those it lists, and writes the cluster's files that follow, as `autark8s cluster sync <cluster> --files-only` does. The rest of the topology file stays as it is. " + signalNames + "\n\n" +
			"A signal the cluster sends already is named and left. The cluster runs Alloy once the project states an ingest. Its credential is made as the sync makes it; for an ingest outside the project the command names the file you make. " +
			"It refuses a cluster whose own kustomization lists Alloy, since the list decides nothing there.\n\n" +
			"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Commit and push the files, and Flux applies them.",
		Example:           "  autark8s cluster signal add ci traces\n  autark8s cluster signal add ci metrics logs --apply",
		Args:              cobra.MinimumNArgs(2),
		ValidArgsFunction: completion.AddSignals,
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeSignals(cmd, args[0], args[1:], nil)
		},
	}
	interact.AddApply(cmd)
	return cmd
}

func signalRemoveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove <cluster> <signal>...",
		Short: "Stop sending signals from a cluster",
		Long: "Takes the signals out of `telemetry.signals` in the cluster's topology file, and writes the cluster's files that follow, as `autark8s cluster sync <cluster> --files-only` does. The rest of the topology file stays as it is, but a comment on a removed signal's own line goes with it. " + signalNames + "\n\n" +
			"A signal the cluster does not send is named and left. Without its last signal the cluster runs no Alloy, and its alert rules are no longer synced; the list stays as `[]`, and the credential file stays in the project. " +
			"The command stops before it changes a file when an addition of the cluster's own needs what would go: anything of its own for Alloy with the last signal, or a filter in a `traces-drop.alloy` file of its own with `traces`. `autark8s check` finds a filter it does not see, such as one in a patch. " +
			"It refuses a cluster whose own kustomization lists Alloy, since the list decides nothing there.\n\n" +
			"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. Commit and push the files, and Flux applies them.",
		Example:           "  autark8s cluster signal remove ci audit",
		Args:              cobra.MinimumNArgs(2),
		ValidArgsFunction: completion.RemoveSignals,
		RunE: func(cmd *cobra.Command, args []string) error {
			return changeSignals(cmd, args[0], nil, args[1:])
		},
	}
	interact.AddApply(cmd)
	return cmd
}

func signalListCommand() *cobra.Command {
	return &cobra.Command{
		Use:               "list [cluster]",
		Short:             "Show what each cluster sends as telemetry",
		Long:              "Shows the signals each cluster lists in `telemetry.signals` of its topology file, or those of one cluster, and why a cluster sends nothing. It reads the project's files and no cluster, and changes nothing.",
		Example:           "  autark8s cluster signal list\n  autark8s cluster signal list ci",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completion.Names(completion.Cluster),
		RunE:              listSignals,
	}
}

// changeSignals adds signals to the cluster's list or removes them from it, and brings the cluster's files in line.
func changeSignals(cmd *cobra.Command, cluster string, add, remove []string) error {
	if err := topology.CheckSignals(slices.Concat(add, remove)); err != nil {
		return err
	}
	env, err := open(cmd, cluster)
	if err != nil {
		return err
	}
	root, out := env.Root(), cmd.OutOrStdout()
	ingest, err := project.ReadIngest(root)
	if err != nil {
		return err
	}
	file := topology.ClusterFile(root, cluster)
	info, err := os.Stat(file)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	from, err := topology.ParseCluster(file, raw)
	if err != nil {
		return err
	}
	was, err := from.Signals()
	if err != nil {
		return err
	}
	add, sentAlready := split(add, func(s string) bool { return !slices.Contains(was, s) })
	remove, notSent := split(remove, func(s string) bool { return slices.Contains(was, s) })
	edited, err := topology.EditSignals(raw, add, remove)
	if err != nil {
		return fmt.Errorf("%s: %w", report.Path(root, file), err)
	}
	d, err := dns.Read(cmd.Context(), env, cluster)
	if err != nil {
		return err
	}
	files, err := entail.ForTopology(root, cluster, edited, d.Bridge())
	if err != nil {
		return err
	}
	if err := files.WithIngestList(cmd.Context(), env); err != nil {
		return err
	}
	if files.Alloy.ByHand {
		return errors.New("telemetry.signals decides nothing here: " + strings.Join(report.Alloy(cluster, files.Alloy), "\n"))
	}

	nameRetention(cmd, files)
	if len(sentAlready) > 0 {
		fmt.Fprintf(out, "%s lists %s already\n", cluster, strings.Join(sentAlready, ", "))
	}
	if len(notSent) > 0 {
		fmt.Fprintf(out, "%s does not list %s\n", cluster, strings.Join(notSent, ", "))
	}
	listChanges := !bytes.Equal(raw, edited)
	if listChanges {
		to, err := topology.ParseCluster(file, edited)
		if err != nil {
			return err
		}
		is, err := to.Signals()
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%s lists %s; it would list %s\nwould change %s\n", cluster, listed(was), listed(is), report.Path(root, file))
	}
	for _, c := range files.Changes {
		fmt.Fprintf(out, "would %s %s\n", c.Action, c.Path)
	}
	nameEffects(cmd, cluster, files)
	if !ingest.Stated() {
		fmt.Fprintf(out, "%s runs no Alloy: %s\n", cluster, noIngest)
	}
	if !listChanges && len(files.Changes) == 0 {
		fmt.Fprintln(out, "nothing changed")
		return nil
	}
	yes, err := interact.New(cmd).Confirm("make these changes to "+cluster+"?", "nothing changed")
	if err != nil || !yes {
		return err
	}
	if listChanges {
		target, err := filepath.EvalSymlinks(file)
		if err != nil {
			return err
		}
		if err := atomicfile.Write(target, edited, info.Mode().Perm()); err != nil {
			return err
		}
		report.Changed(out, root, file)
	}
	if err := write(cmd, env, files); err != nil {
		return err
	}
	fmt.Fprintln(out, "commit and push these files: Flux applies them")
	return nil
}

// split is the names that change the list, each once, and the others.
func split(names []string, changes func(string) bool) (changing, others []string) {
	for _, n := range names {
		switch {
		case slices.Contains(changing, n) || slices.Contains(others, n):
		case changes(n):
			changing = append(changing, n)
		default:
			others = append(others, n)
		}
	}
	return changing, others
}

// listed is the signals for a person.
func listed(signals []string) string {
	if len(signals) == 0 {
		return "none"
	}
	return strings.Join(signals, ", ")
}

func listSignals(cmd *cobra.Command, args []string) error {
	root, err := flags.ProjectRoot(cmd)
	if err != nil {
		return err
	}
	ingest, err := project.ReadIngest(root)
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
		c, err := topology.ReadCluster(root, name)
		var refused *topology.NameError
		if len(args) == 0 && errors.As(err, &refused) {
			lines, broken = append(lines, topology.Printable(name)+": broken"), append(broken, refused)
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
		line := listed(signals)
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
		lines = append(lines, "nothing is sent: "+noIngest)
	}
	for _, line := range lines {
		fmt.Fprintln(cmd.OutOrStdout(), line)
	}
	if len(broken) > 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "\nBroken clusters:\n%v\n", errors.Join(broken...))
	}
	return nil
}
