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
)

func addCommand() *cobra.Command {
	var vswitch project.VSwitch
	var fromRobot bool
	cmd := &cobra.Command{
		Use:     "add <name>",
		Short:   "Add a vSwitch's starter file to the topology",
		Long:    "Writes `topology/vswitches/<name>.yaml` with the clusters on it and no public addresses. Use --hetzner to import ID, VLAN and subnets from Robot without changing membership.",
		Example: "  autark8s vswitch add ingress --cluster ci",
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
	cmd.Flags().IntVar(&vswitch.VLAN, "vlan", 0, "the vSwitch's VLAN ID, 4000 to 4091 (default: the lowest no vSwitch has)")
	_ = cmd.RegisterFlagCompletionFunc("cluster", completion.Unused("cluster", completion.Value(completion.Cluster)))
	return cmd
}
