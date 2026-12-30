// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

func patchCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "patch",
		Short: "Add the cluster's own Talos config patches",
	}
	cmd.AddCommand(patchAddCommand())
	return cmd
}

func patchAddCommand() *cobra.Command {
	var patch project.Patch
	cmd := &cobra.Command{
		Use:   "add <cluster> [<name>]",
		Short: "Add a Talos config patch, for every node, a role, a node pool or one node",
		Long: "Writes a Talos config patch that changes nothing until you edit it, in the cluster's `talos/<cluster>/patches/`: " +
			"`all/<name>.yaml` for every node, `<role>/<name>.yaml` with `--role controlplane` or `--role worker`, " +
			"`pools/<pool>/<name>.yaml` with `--pool`, or `nodes/<vm>.yaml` with `--node <vm>`, which takes no name. " +
			"The role, pool or node must be in `topology/clusters/<cluster>.yaml`. A patch that exists is left as it is.\n\n" +
			project.TalosDocs + " says what a patch holds and in which order they apply.",
		Example:           "  autark8s cluster patch add ci sysctls\n  autark8s cluster patch add ci kubelet --role worker\n  autark8s cluster patch add ci runners-disk --pool runners\n  autark8s cluster patch add ci --node ci-services",
		Args:              cobra.RangeArgs(1, 2),
		ValidArgsFunction: completion.Names(completion.Cluster),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			if len(args) > 1 {
				patch.Name = args[1]
			}
			c, err := model.Open(root).WholeCluster(args[0])
			if err != nil {
				return err
			}
			if err := c.AddPatch(patch); err != nil {
				return err
			}
			saved, err := c.Save()
			report.Created(cmd.OutOrStdout(), root, saved.Created...)
			return err
		},
	}
	cmd.Flags().StringVar(&patch.Role, "role", "", "for every node of the role: controlplane or worker")
	cmd.Flags().StringVar(&patch.Pool, "pool", "", "for every node of the node pool")
	cmd.Flags().StringVar(&patch.Node, "node", "", "for the one VM of that name")
	cmd.MarkFlagsMutuallyExclusive("role", "pool", "node")
	_ = cmd.RegisterFlagCompletionFunc("role", completion.Words(project.PatchRoles...))
	_ = cmd.RegisterFlagCompletionFunc("pool", completion.Pool)
	_ = cmd.RegisterFlagCompletionFunc("node", completion.Node)
	return cmd
}
