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

func hostCommand() *cobra.Command {
	var host project.Host
	cmd := &cobra.Command{
		Use:     "host <name>",
		Short:   "Add a host's starter file to the topology",
		Long:    "Writes `topology/hosts/<name>.yaml` with every CPU shared and no storage. Edit it to say which CPUs are exclusive and how the drives are used.",
		Example: "  autark8s add host epyc-7502 --address 198.51.100.13 --region fsn1.hetzner --cpus 64 --memory-mib 262144",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			host.Name = args[0]
			path, err := project.AddHost(root, host)
			if err != nil {
				return err
			}
			report.Created(cmd.OutOrStdout(), root, path)
			fmt.Fprintln(cmd.OutOrStdout(), "next, once the file describes the host:\n  autark8s-host-luks-init: gives the host its disk passphrase, in ansible/inventory/host_vars/"+args[0]+".sops.yaml\n  add ansible/inventory/group_vars/hosts.sops.yaml once, for every host: alloy_ingest_url_unencrypted alloy_ingest_password")
			return nil
		},
	}
	cmd.Flags().StringVar(&host.Address, "address", "", "the host's public IPv4 address")
	cmd.Flags().StringVar(&host.Region, "region", "", "where the host is, such as fsn1.hetzner")
	cmd.Flags().IntVar(&host.CPUs, "cpus", 0, "how many CPUs the host has, counting threads")
	cmd.Flags().IntVar(&host.MemoryMiB, "memory-mib", 0, "the host's memory in MiB")
	for _, flag := range []string{"address", "region", "cpus", "memory-mib"} {
		_ = cmd.MarkFlagRequired(flag)
	}
	return cmd
}
