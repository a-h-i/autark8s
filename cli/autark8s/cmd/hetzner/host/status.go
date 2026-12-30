// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/internal/hetzner"
)

func statusCommand() *cobra.Command {
	var noSSH bool
	status := &cobra.Command{
		Use:   "status <name>",
		Short: "Show Robot status, rescue on next boot and the current system",
		Long: "Look up a host by its address. A recorded `provider_id` must agree with it. " +
			"Status requires an IPv4 address from Robot even with `--no-ssh`. RESCUE describes the next boot. SYSTEM reports what answers SSH now." + probe,
		Example:           "  autark8s hetzner host status epyc-7502\n  autark8s hetzner host status epyc-7502 --no-ssh",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completion.Names(completion.Host),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			return hetzner.Status(cmd.Context(), root, args[0], noSSH, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
	status.Flags().BoolVar(&noSSH, "no-ssh", false, "read Robot only, leaving the current system unchecked")
	return status
}
