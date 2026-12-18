// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package secret holds the secret command and its subcommands, one per file.
package secret

import "github.com/spf13/cobra"

// Command returns the secret command.
func Command() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "secret",
		Short: "Make the project's secrets files, and keep them encrypted to the right keys",
	}
	cmd.AddCommand(newCommand(), syncCommand())
	return cmd
}
