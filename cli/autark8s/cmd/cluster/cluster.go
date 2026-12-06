// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// Package cluster holds the cluster command and its subcommands, one per file.
package cluster

import "github.com/spf13/cobra"

// Command returns the cluster command.
func Command() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cluster",
		Short: "Manage a cluster's settings in the project",
	}
	cmd.AddCommand(addAgeCommand())
	return cmd
}
