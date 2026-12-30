// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/internal/hetzner"
)

func listCommand() *cobra.Command {
	list := &cobra.Command{
		Use:   "list",
		Short: "Compare Robot servers with project hosts",
		Long: "Match servers by main IP. A match is known, even when cancelled. Other servers are new or cancelled. Missing Hetzner hosts are gone. " +
			"A host is broken when its file is invalid, its `provider_id` and address disagree, or another host has the same server. The reason is below the list. A server whose only host is broken is listed as new or cancelled. " +
			"LAST-PAYMENT gives the paid-through date. SYSTEM shows rescue, installed or unreachable for active servers with IPv4. " +
			"If Robot supplies no IPv4 address, the server is matched by `provider_id`, IP shows `-` and SYSTEM shows `not checked`. SSH skips that server." + probe,
		Example: "  autark8s hetzner host list",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			return hetzner.List(cmd.Context(), root, cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
	return list
}
