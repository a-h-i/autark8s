// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package auction holds the Hetzner auction commands.
package auction

import (
	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/internal/hetzner/auction"
)

func Command() *cobra.Command {
	var path string
	cmd := &cobra.Command{Use: "auction", Short: "Compare Hetzner Server Auction offers and watch for deals"}
	cmd.PersistentFlags().StringVar(&path, "config", "", "auction TOML file (default $XDG_CONFIG_HOME/hetzner-auction-watch/config.toml or ~/.config/hetzner-auction-watch/config.toml)")
	cmd.AddCommand(initCommand(&path), listCommand(&path), watchCommand(&path))
	return cmd
}

func runner(cmd *cobra.Command) *auction.Runner {
	out := cmd.OutOrStdout()
	return auction.New(out, cmd.ErrOrStderr(), func(r auction.Report) { printReport(out, r) })
}
