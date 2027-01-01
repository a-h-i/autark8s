// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package vswitch

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/model"
)

func clusterCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cluster",
		Short: "Change which clusters are on a vSwitch",
	}
	cmd.AddCommand(clusterAddCommand(), clusterRemoveCommand())
	return cmd
}

func clusterAddCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "add <vswitch> <cluster>...",
		Short: "Put clusters on a vSwitch",
		Long: "Adds each cluster under `clusters` in `topology/vswitches/<vswitch>.yaml`, with no public addresses, which `autark8s vswitch address add` adds. It changes no server and nothing at a provider. " +
			"A cluster already on the vSwitch is named and left, with its addresses. One the project does not have, or one on another vSwitch, is refused.\n\n" +
			"The file is written anew: its spacing, comments and order may change.",
		Example:           "  autark8s vswitch cluster add ingress staging",
		Args:              cobra.MinimumNArgs(2),
		ValidArgsFunction: completion.AddToSwitch,
		RunE:              changeClusters((*model.VSwitch).AddClusters),
	}
}

func clusterRemoveCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "remove <vswitch> <cluster>...",
		Short: "Take clusters off a vSwitch",
		Long: "Takes each cluster out of `clusters` in `topology/vswitches/<vswitch>.yaml`, with the public addresses it had there, and names those. The vSwitch's subnets stay. It changes no server and nothing at a provider. " +
			"A cluster the vSwitch does not list is named and left.\n\n" +
			"The file is written anew: its spacing, comments and order may change.",
		Example:           "  autark8s vswitch cluster remove ingress staging",
		Args:              cobra.MinimumNArgs(2),
		ValidArgsFunction: completion.RemoveFromSwitch,
		RunE:              changeClusters((*model.VSwitch).RemoveClusters),
	}
}

// changeClusters runs change on the vSwitch and the clusters that are the command's arguments, saves it and reports.
func changeClusters(change func(*model.VSwitch, ...string) (model.ClusterChange, error)) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		root, err := flags.ProjectRoot(cmd)
		if err != nil {
			return err
		}
		p := model.Open(root)
		v, err := p.VSwitch(args[0])
		if err != nil {
			return err
		}
		defer v.Close()
		done, err := change(v, args[1:]...)
		if err != nil {
			return err
		}
		if warning := p.Elsewhere(); warning != "" {
			fmt.Fprintln(cmd.ErrOrStderr(), warning)
		}
		if err := v.Save(); err != nil {
			return err
		}
		reportChange(cmd.OutOrStdout(), root, done, p.Unjoined(done.Removed))
		return nil
	}
}

// reportChange prints what adding or removing a vSwitch's clusters did, and what comes next.
func reportChange(out io.Writer, root string, change model.ClusterChange, unjoined []string) {
	if len(change.Listed) > 0 {
		fmt.Fprintf(out, "%s lists %s already\n", change.VSwitch, strings.Join(change.Listed, ", "))
	}
	if len(change.Unlisted) > 0 {
		fmt.Fprintf(out, "%s does not list %s\n", change.VSwitch, strings.Join(change.Unlisted, ", "))
	}
	if len(change.Added) == 0 && len(change.Removed) == 0 {
		fmt.Fprintln(out, "nothing changed")
		return
	}
	report.Changed(out, root, change.Path)
	for _, c := range unjoined {
		fmt.Fprintf(out, "%s has VMs on two hosts and is on no vSwitch, which `autark8s cluster sync` refuses: first join a vSwitch again (`autark8s vswitch cluster add <vswitch> %s`), or move all its VMs onto one host\n", c, c)
	}
	for _, r := range change.Released {
		fmt.Fprintf(out, "%s had the public addresses %s", r.Cluster, strings.Join(r.Blocks, ", "))
		if !r.NoFile {
			fmt.Fprintf(out, ": run `autark8s cluster sync %s --files-only` to take them out of its files", r.Cluster)
		}
		fmt.Fprintln(out)
	}
	sync := "`autark8s hetzner vswitch sync " + change.VSwitch + "`"
	switch {
	case change.Bound:
		fmt.Fprintf(out, "next: %s\n", sync)
	case len(change.Added) > 0:
		fmt.Fprintf(out, "next: connect the hosts of %s at your provider, or at Hetzner run %s\n", strings.Join(change.Added, ", "), sync)
	default:
		fmt.Fprintf(out, "next: disconnect at your provider the hosts no cluster on %s uses, or at Hetzner run %s\n", change.VSwitch, sync)
	}
}
