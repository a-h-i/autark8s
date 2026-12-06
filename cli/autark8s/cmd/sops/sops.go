// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// Package sops holds the sops command and its subcommands, one per file.
package sops

import "github.com/spf13/cobra"

// Command returns the sops command.
func Command() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sops",
		Short: "Manage the project's SOPS configuration",
	}
	cmd.AddCommand(renderCommand())
	return cmd
}
