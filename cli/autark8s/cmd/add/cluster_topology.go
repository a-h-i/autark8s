// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package add

import (
	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

func clusterTopologyCommand() *cobra.Command {
	var cluster project.Cluster
	cmd := &cobra.Command{
		Use:     "cluster:topology <name>",
		Short:   "Add a cluster's starter file to the topology",
		Long:    "Writes `topology/clusters/<name>.yaml` with one control plane node on the first host. Edit it to add nodes and pools.",
		Example: "  autark8s add cluster:topology production --host xeon-w2145 --host ryzen-8700 --host epyc-7502 --api-hostname k8s.production.infra.example.com\n  autark8s add cluster:topology ci --host xeon-w2145 --api-hostname k8s.ci.infra.example.com",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			cluster.Name = args[0]
			path, err := project.AddClusterTopology(root, cluster)
			if err != nil {
				return err
			}
			report.Created(cmd.OutOrStdout(), root, path)
			return nil
		},
	}
	cmd.Flags().StringSliceVar(&cluster.Hosts, "host", nil, "a host the cluster may run VMs on; repeat it, the first gets the control plane node")
	cmd.Flags().StringVar(&cluster.APIHostname, "api-hostname", "", "the DNS name of the cluster's API")
	cmd.Flags().IntVar(&cluster.ID, "id", 0, "the cluster's ID, 1 to 127 (default: the lowest no cluster has)")
	cmd.Flags().StringVar(&cluster.Data, "data", "internal", "the data the cluster may hold: internal or customer")
	cmd.Flags().StringVar(&cluster.StoragePool, "storage-pool", "vms", "the first host's volume group for the node's disk")
	cmd.Flags().StringVar(&cluster.TalosVersion, "talos-version", project.DefaultTalosVersion, "the Talos version")
	cmd.Flags().StringVar(&cluster.KubernetesVersion, "kubernetes-version", project.DefaultKubernetesVersion, "the Kubernetes version")
	for _, flag := range []string{"host", "api-hostname"} {
		_ = cmd.MarkFlagRequired(flag)
	}
	return cmd
}
