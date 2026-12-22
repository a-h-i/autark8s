// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package hetzner holds the Hetzner commands.
package hetzner

import (
	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/hetzner/auction"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/hetzner/host"
)

// Command returns the Hetzner commands.
func Command() *cobra.Command {
	cmd := &cobra.Command{Use: "hetzner", Short: "Manage Hetzner Robot resources and browse the Server Auction"}
	cmd.AddCommand(host.Command(), keysCommand(), switchCommand(), auction.Command())
	return cmd
}
