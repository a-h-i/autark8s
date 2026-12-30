// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/internal/hetzner"
)

func nameCommand() *cobra.Command {
	var apply bool
	cmd := &cobra.Command{
		Use:     "name",
		Short:   "Preview Robot display names for Hetzner hosts",
		Long:    "Compare project hosts in `.hetzner` regions with Robot, including cancelled servers. A recorded `provider_id` must agree with the address. Missing servers are skipped. Review the preview before applying. After a failure, preview again to see what remains.",
		Example: "  autark8s hetzner host name\n  autark8s hetzner host name --apply",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			return hetzner.Name(cmd.Context(), root, cmd.OutOrStdout(), cmd.ErrOrStderr(), apply)
		},
	}
	cmd.Flags().BoolVar(&apply, "apply", false, "rename mismatched servers in Robot")
	return cmd
}
