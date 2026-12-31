// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/prove"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func proveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "prove",
		Short: "Prove, by reading a host and changing nothing, that it works as its host file says",
	}
	cmd.AddCommand(proveMirrorCommand())
	return cmd
}

func proveMirrorCommand() *cobra.Command {
	var degraded string
	cmd := &cobra.Command{
		Use:   "mirror <host>",
		Short: "Prove that a mirrored host keeps its system on the mirror",
		Long: "Reads the host, whose `storage.system.on` names an array, over one SSH connection as `root`, and prints `PASS` when: " +
			"every array on the system drives is RAID1, running, with a member up on every system drive and no rebuild under way; " +
			"the root, `/boot`, `/boot/efi` and each volume group on the system array sit on those arrays; " +
			"the boot loader is on every system drive: on BIOS the same core image on each, on UEFI an active entry in the firmware's boot order for each drive's EFI partition, and none of this system's for a partition that is gone, and on a host that was installed with both boot loaders, both; " +
			"and `/etc/mdadm.conf` names every array and `mdmonitor` is active. Otherwise it prints one line, `FAIL:` and what is wrong, and exits 1. " +
			"A `WARNING:` before `PASS` names each member with places the array can't read, and a BIOS boot loader that is older than the installed package.\n\n" +
			"`--degraded <drive id>` proves the host after that drive of the system array was failed, removed or replaced by a blank one: " +
			"every array lacks exactly its member on that drive, runs, and the boot loader is checked on the other drives only.\n\n" +
			"The drives are the host file's ids; nothing is found by an array's or a kernel name. " +
			"The host is read, never changed, and no secret is needed.",
		Example:           "  autark8s host prove mirror xeon-w2145\n  autark8s host prove mirror xeon-w2145 --degraded ata-EXAMPLE_HDD_6TB_S0000002",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completion.Names(completion.Host),
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := flags.ProjectEnv(cmd)
			if err != nil {
				return err
			}
			p := model.Open(env.Root())
			host, err := readDrives(p, args[0])
			if err != nil {
				return err
			}
			report.Elsewhere(cmd.ErrOrStderr(), p)
			return prove.Mirror(cmd.Context(), env, host, degraded, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
	cmd.Flags().StringVar(&degraded, "degraded", "", "the system drive, by its id in the host file, that was taken out")
	return cmd
}

// readDrives is what the commands on a host's mirror use of its file.
func readDrives(p *model.Project, name string) (topology.Host, error) {
	host, err := p.Host(name)
	if err != nil {
		return topology.Host{}, err
	}
	return host.Read("address", "storage")
}
