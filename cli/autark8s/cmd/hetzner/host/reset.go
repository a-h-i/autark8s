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

func resetCommand() *cobra.Command {
	var apply bool
	cmd := &cobra.Command{
		Use:               "reset <ip|name>",
		Short:             "Preview a hardware reset without changing boot settings",
		Long:              "Select a Robot server by main IPv4 or project host name. A hardware reset immediately stops all workloads. Preview only, even in a terminal. Apply checks again and refuses pending rescue, installation or uncertain boot settings. Even with clear settings, disk boot and unlock remain unverified. Verify boot through the console. This command never uses SSH or admin keys.",
		Example:           "  autark8s hetzner host reset node\n  autark8s hetzner host reset node --apply",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completion.Names(completion.Host),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			return hetzner.Reset(cmd.Context(), root, cmd.OutOrStdout(), cmd.ErrOrStderr(), args[0], apply)
		},
	}
	cmd.Flags().BoolVar(&apply, "apply", false, "request a hardware reset after checking boot settings")
	return cmd
}
