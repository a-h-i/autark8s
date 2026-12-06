// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package add

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

func clusterTalosCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "cluster:talos <name>",
		Short:   "Add a cluster's folder for its Talos machine config patches",
		Long:    "Writes `talos/<name>/patches/`, with an empty folder for each place a patch of the cluster can go: `all`, `controlplane`, `worker`, one per node pool of the topology, and `nodes`. The cluster must be in the topology.\n\nThe cluster's secrets are not written: the command names the scripts that make them.",
		Example: "  autark8s add cluster:talos production",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			made, err := project.AddClusterTalos(root, args[0])
			for _, path := range made {
				fmt.Fprintf(cmd.OutOrStdout(), "created %s/\n", report.Path(root, path))
			}
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "next: make the cluster's key, then its Talos secrets:\n  autark8s-cluster-key-init %[1]s\n  autark8s-talos-secrets-init %[1]s\n", args[0])
			return nil
		},
	}
}
