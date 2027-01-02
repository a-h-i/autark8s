// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/effects"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/hetzner"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func addCommand() *cobra.Command {
	var host project.Host
	var readHardware, robot bool
	var cpus int
	cmd := &cobra.Command{
		Use:   "add <name>",
		Short: "Add a host's starter file to the topology",
		Long: "Writes `topology/hosts/<name>.yaml` with every CPU shared and no storage. Edit it to say which CPUs are exclusive and how the drives are used.\n\n" +
			"It gives the host a random LUKS passphrase in `ansible/inventory/host_vars/<name>.sops.yaml`, encrypted to the admins' age keys by `.sops.yaml`, unless that file holds one; it never prints it.\n\n" +
			"In a project whose ingest is one of its clusters, it also makes the password all hosts send their telemetry with, unless there is one, and brings it into the list of users the ingest accepts.\n\n" +
			"With `--read-hardware` it reads the server's memory, CPUs, uplink (its MAC, prefix and gateway) and drives over SSH as `root@<address>`, with your `ssh` and its settings, and changes nothing on the server. " +
			"With `--hetzner`, Robot supplies the region and server number. Hardware reads then require noninteractive root login and a key already trusted by your SSH client, including in rescue. " +
			"Without `--read-hardware`, give `--cpus` and `--memory-mib`, and add the uplink and the drives by hand.",
		Example: "  autark8s host add atlas --address 203.0.113.11 --hetzner --read-hardware\n" +
			"  autark8s host add epyc-7502 --address 198.51.100.13 --region fsn1.hetzner --read-hardware\n" +
			"  autark8s host add epyc-7502 --address 198.51.100.13 --region fsn1.hetzner --cpus 64 --memory-mib 262144",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := flags.ProjectEnv(cmd)
			if err != nil {
				return err
			}
			root := env.Root()
			var name string
			if len(args) > 0 {
				name = args[0]
			}
			session := interact.New(cmd)
			required := []interact.Value{
				interact.Arg("name", "the host's name", &name),
				interact.Flag(cmd, "address", "the host's public IPv4 address"),
			}
			if !robot {
				required = append(required, interact.Flag(cmd, "region", "where the host is, such as fsn1.hetzner"))
			}
			if !readHardware {
				required = append(required, interact.Flag(cmd, "cpus", "how many CPUs the host has, counting threads"), interact.Flag(cmd, "memory-mib", "the host's memory in MiB"))
			}
			if err := session.Fill(required, nil); err != nil {
				return err
			}
			if err := topology.CheckName(topology.HostKind, name); err != nil {
				return err
			}
			host.Name = name
			p := model.Open(root)
			read := project.ReadHardware
			if robot {
				if err := host.CheckNewHost(root); err != nil {
					return err
				}
				if err := hetzner.Identify(cmd.Context(), root, p, &host); err != nil {
					return err
				}
				read = project.ReadTrustedHardware
			}
			if readHardware {
				if host.Hardware, host.CPUs, err = read(cmd.Context(), host.Address, cmd.ErrOrStderr()); err != nil {
					return err
				}
			} else {
				if cpus < 1 {
					return fmt.Errorf("cpus must be 1 or more")
				}
				host.CPUs = project.CPUsUpTo(cpus)
			}
			settings, err := p.Settings()
			if err != nil {
				return err
			}
			ingest, address, err := settings.HostIngest()
			if err != nil {
				return err
			}
			made, password, err := entail.ForHosts(cmd.Context(), env, ingest, address)
			if err != nil {
				return err
			}
			added, err := p.AddHost(host)
			if err != nil {
				return err
			}
			report.Elsewhere(cmd.ErrOrStderr(), p)
			passphrase, err := entail.ForPassphrases(root, false, name)
			if err != nil {
				return err
			}
			all, err := entail.Join(passphrase, entail.ForFiles(root, added), made)
			if err != nil {
				return err
			}
			if err := report.Save(cmd.Context(), cmd.OutOrStdout(), env, all); err != nil {
				return err
			}
			for _, line := range effects.Passwords(made.Passwords) {
				fmt.Fprintln(cmd.OutOrStdout(), line)
			}
			fmt.Fprintln(cmd.OutOrStdout(), "next, once the file describes the host:")
			if password != "" {
				fmt.Fprintln(cmd.OutOrStdout(), "  "+password)
			}
			fmt.Fprintln(cmd.OutOrStdout(), "  autark8s host install "+name+": shows what the install would erase, then installs")
			return nil
		},
	}
	cmd.Flags().StringVar(&host.Address, "address", "", "the host's public IPv4 address")
	cmd.Flags().StringVar(&host.Region, "region", "", "where the host is, such as fsn1.hetzner")
	cmd.Flags().IntVar(&cpus, "cpus", 0, "how many CPUs the host has, counting threads")
	cmd.Flags().IntVar(&host.Hardware.MemoryMiB, "memory-mib", 0, "the host's memory in MiB")
	cmd.Flags().BoolVar(&robot, "hetzner", false, "read region and provider_id from Hetzner Robot by IPv4 address")
	cmd.Flags().BoolVar(&readHardware, "read-hardware", false, "read the CPUs, memory, uplink and drives over SSH as root, instead of taking --cpus and --memory-mib")
	for _, flag := range []string{"cpus", "memory-mib"} {
		cmd.MarkFlagsMutuallyExclusive("read-hardware", flag)
	}
	return cmd
}
