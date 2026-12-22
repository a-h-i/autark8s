// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package auction

import (
	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/hetzner/auction"
)

func listCommand(path *string) *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Short:   "Rank public auction listings by big memory value",
		Long:    "Read one public feed and show all scored offers in the configured datacenters above or at the RAM minimum. Prices include one IPv4 address and exclude VAT and setup. No project or credentials are needed. This writes no history, opens no pages and plays no sounds.",
		Example: "  autark8s hetzner auction list", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			defer interact.Interruptible(cmd)()
			return runner(cmd).Run(cmd.Context(), auction.Options{Config: *path, List: true})
		},
	}
}
