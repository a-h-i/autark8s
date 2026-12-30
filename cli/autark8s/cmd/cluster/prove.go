// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/internal/access"
	"github.com/a-h-i/autark8s/cli/internal/prove"
	"github.com/a-h-i/autark8s/cli/internal/runtimedir"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func proveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "prove",
		Short: "Prove, by reading a cluster and changing nothing, that it works as the topology says",
	}
	cmd.AddCommand(provePublicReplyCommand())
	return cmd
}

func provePublicReplyCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "public-reply <cluster> <hostname>",
		Short: "Prove that a public address answers on the node NIC",
		Long: "Finds the Cilium L2 lease holder of the address `<hostname>` resolves to, and the nodes that run the Service's ready endpoints, which reply directly under Cilium's DSR. " +
			"Captures 10 s on each one's `enp1s0` (node NIC) and `enp2s0` (way-out NIC) with `talosctl pcap` while curling the hostname, and prints `PASS` when the SYN reaches the lease holder, " +
			"every reply on an `enp1s0` goes to the MAC the SYN came from, and no `enp2s0` saw the address. Otherwise it prints one line naming what failed and exits 1.\n\n" +
			"It reaches the cluster with an admin kubeconfig and a talosconfig whose certificate lasts an hour, made for this run and removed after it, so it needs your age key. Changes nothing on the cluster.",
		Example:           "  autark8s cluster prove public-reply ci grafana.example.org",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completion.Names(completion.Cluster),
		RunE: func(cmd *cobra.Command, args []string) error {
			name, hostname := args[0], args[1]
			env, err := open(cmd, name)
			if err != nil {
				return err
			}
			cluster, err := topology.ReadCluster(env.Root(), name)
			if err != nil {
				return err
			}
			dir, remove, err := runtimedir.Private(cmd.Context(), env, name)
			if err != nil {
				return err
			}
			defer remove()
			kubeconfig, err := access.Kubeconfig(cmd.Context(), env, cluster, dir, proxyWait(cmd.ErrOrStderr()))
			if err != nil {
				return err
			}
			certificate, err := access.Mint(cmd.Context(), env, name, access.AdminRole, 1)
			if err != nil {
				return err
			}
			talosconfig, err := certificate.Talosconfig(cluster, dir)
			if err != nil {
				return err
			}
			return prove.PublicReply(cmd.Context(), env, kubeconfig, talosconfig, hostname, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
}
