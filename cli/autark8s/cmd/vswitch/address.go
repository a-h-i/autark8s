// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package vswitch

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func addressCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "address",
		Short: "Change which public addresses a cluster on a vSwitch may hand out",
	}
	cmd.AddCommand(addressAddCommand(), addressRemoveCommand())
	return cmd
}

func addressAddCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "add <vswitch> <cluster> <address>...",
		Short: "Give a cluster on a vSwitch public address blocks",
		Long: "Appends each block to the cluster's `addresses` in `topology/vswitches/<vswitch>.yaml`. Write a block as <address>/<prefix>; a bare address is one address, /32. " +
			"A block the cluster already has is named and left. A block is refused when it breaks an address rule, such as holding the gateway or overlapping another cluster's block, as is a cluster that is not on the vSwitch. It changes no server and nothing at a provider.\n\n" +
			"The file is written anew: its spacing, comments and order may change.",
		Example:           "  autark8s vswitch address add public small 192.0.2.2/32 192.0.2.8/30",
		Args:              cobra.MinimumNArgs(3),
		ValidArgsFunction: completion.AddBlocks,
		RunE:              changeBlocks((*model.VSwitch).AddBlocks),
	}
}

func addressRemoveCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "remove <vswitch> <cluster> <address>...",
		Short: "Take public address blocks from a cluster on a vSwitch",
		Long: "Takes exactly the blocks named out of the cluster's `addresses` in `topology/vswitches/<vswitch>.yaml`. Write a block as <address>/<prefix>; a bare address is one address, /32. " +
			"A block the cluster does not have is refused, and nothing is taken out. It changes no server and nothing at a provider.\n\n" +
			"The file is written anew: its spacing, comments and order may change.",
		Example:           "  autark8s vswitch address remove public small 192.0.2.8/30",
		Args:              cobra.MinimumNArgs(3),
		ValidArgsFunction: completion.RemoveBlocks,
		RunE:              changeBlocks((*model.VSwitch).RemoveBlocks),
	}
}

// changeBlocks runs change on the vSwitch, the cluster and the blocks that are the command's arguments, saves it and reports.
func changeBlocks(change func(*model.VSwitch, string, ...topology.AddressBlock) (model.BlockChange, error)) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		var blocks []topology.AddressBlock
		for _, text := range args[2:] {
			block, err := topology.ParseBlock(text)
			if err != nil {
				return err
			}
			blocks = append(blocks, block)
		}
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
		done, err := change(v, args[1], blocks...)
		if err != nil {
			return err
		}
		if warning := p.Elsewhere(); warning != "" {
			fmt.Fprintln(cmd.ErrOrStderr(), warning)
		}
		if err := v.Save(); err != nil {
			return err
		}
		reportBlocks(cmd.OutOrStdout(), root, done)
		return nil
	}
}

// reportBlocks prints what adding or removing a cluster's blocks did, and what comes next.
func reportBlocks(out io.Writer, root string, change model.BlockChange) {
	for _, block := range change.Present {
		fmt.Fprintf(out, "%s has %s already\n", change.Cluster, block)
	}
	if len(change.Added) == 0 && len(change.Removed) == 0 {
		fmt.Fprintln(out, "nothing changed")
		return
	}
	report.Changed(out, root, change.Path)
	fmt.Fprintf(out, "next: run `autark8s cluster sync %s --files-only`\n", change.Cluster)
}
