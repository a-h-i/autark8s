// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/internal/hetzner"
)

func rescueCommand() *cobra.Command {
	var apply, reset, off, last bool
	cmd := &cobra.Command{
		Use:               "rescue <ip|name>",
		Short:             "Preview Linux rescue, cancel it or inspect the last activation",
		Long:              "Select a Robot server by main IPv4 or project host name. Even a direct IP requires readable, valid project host records and must agree with any recorded Hetzner number. Robot labels cannot select servers.\n\nUse --last alone to read the last rescue activation without admin keys. The reported boot time and host fingerprints do not establish the running system or SSH trust.\n\nWithout --apply, changes are previewed even in a terminal. Activation needs every configured admin SSH key in Robot. Cancellation skips keys. A hardware reset stops all workloads and requires confirmation from Robot of the server, Linux rescue and exact keys. Check Robot after uncertain results before acting again. Verify rescue host fingerprints independently. This command never uses SSH or changes trust.",
		Example:           "  autark8s hetzner host rescue node --reset\n  autark8s hetzner host rescue node --reset --apply\n  autark8s hetzner host rescue node --last",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completion.Names(completion.Host),
		RunE: func(cmd *cobra.Command, args []string) error {
			if last {
				for _, flag := range []string{"apply", "reset", "off"} {
					if cmd.Flags().Changed(flag) {
						return errors.New("cannot use --last together with --" + flag)
					}
				}
			}
			if reset && off {
				return errors.New("cannot use --reset and --off together")
			}
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			if last {
				return hetzner.LastRescue(cmd.Context(), root, cmd.OutOrStdout(), cmd.ErrOrStderr(), args[0])
			}
			if off {
				return hetzner.CancelRescue(cmd.Context(), root, cmd.OutOrStdout(), cmd.ErrOrStderr(), args[0], apply)
			}
			return hetzner.Rescue(cmd.Context(), root, cmd.OutOrStdout(), cmd.ErrOrStderr(), args[0], hetzner.RescueOptions{Apply: apply, Reset: reset})
		},
	}
	cmd.Flags().BoolVar(&apply, "apply", false, "apply the previewed action")
	cmd.Flags().BoolVar(&reset, "reset", false, "request an immediate hardware reset after activation")
	cmd.Flags().BoolVar(&off, "off", false, "cancel pending rescue without rebooting")
	cmd.Flags().BoolVar(&last, "last", false, "show the last rescue activation without making changes")
	return cmd
}
