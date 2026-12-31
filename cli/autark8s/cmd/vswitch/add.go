// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package vswitch

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/hetzner"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func addCommand() *cobra.Command {
	var vswitch project.VSwitch
	var fromRobot bool
	var subnets []string
	cmd := &cobra.Command{
		Use:     "add <name>",
		Short:   "Add a vSwitch's starter file to the topology",
		Long:    "Writes `topology/vswitches/<name>.yaml` with the clusters on it, the public subnets given with --subnet and no public addresses; add those with `autark8s vswitch address add`. Use --hetzner to import ID, VLAN and subnets from Robot without changing membership.",
		Example: "  autark8s vswitch add ingress --cluster ci\n  autark8s vswitch add public --cluster small --subnet 192.0.2.0/28=192.0.2.1",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			var name string
			if len(args) > 0 {
				name = args[0]
			}
			if err := interact.New(cmd).Fill([]interact.Value{interact.Arg("name", "the vSwitch's name", &name)}, nil); err != nil {
				return err
			}
			vswitch.Name = name
			if fromRobot && cmd.Flags().Changed("subnet") {
				return fmt.Errorf("--hetzner cannot be combined with --subnet")
			}
			vswitch.Subnets = nil
			for _, text := range subnets {
				subnet, err := topology.ParseSubnet(text)
				if err != nil {
					return err
				}
				vswitch.Subnets = append(vswitch.Subnets, subnet)
			}
			p := model.Open(root)
			var added *model.NewVSwitch
			if fromRobot {
				if cmd.Flags().Changed("vlan") {
					return fmt.Errorf("--hetzner cannot be combined with --vlan")
				}
				added, err = hetzner.ImportSwitch(cmd.Context(), p, root, vswitch)
			} else {
				added, err = p.AddVSwitch(vswitch)
			}
			if err != nil {
				return err
			}
			if warning := p.Elsewhere(); warning != "" {
				fmt.Fprintln(cmd.ErrOrStderr(), warning)
			}
			path, err := added.Save()
			if err != nil {
				return err
			}
			report.Created(cmd.OutOrStdout(), root, path)
			return nil
		},
	}
	cmd.Flags().BoolVar(&fromRobot, "hetzner", false, "import an existing Robot vSwitch by name")
	cmd.Flags().StringSliceVar(&vswitch.Clusters, "cluster", nil, "a cluster whose nodes are on the vSwitch; repeat it")
	cmd.Flags().StringArrayVar(&subnets, "subnet", nil, "a public subnet routed to the vSwitch, as <network>/<mask>=<gateway>; repeat it, the order sets the routing tables")
	cmd.Flags().IntVar(&vswitch.VLAN, "vlan", 0, "the vSwitch's VLAN ID, 4000 to 4091 (default: the lowest no vSwitch has)")
	_ = cmd.RegisterFlagCompletionFunc("cluster", completion.Unused("cluster", completion.Value(completion.Cluster)))
	_ = cmd.RegisterFlagCompletionFunc("subnet", cobra.NoFileCompletions)
	return cmd
}
