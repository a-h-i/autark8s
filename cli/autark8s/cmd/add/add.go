// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package add holds the add command and its subcommands, one per file.
package add

import (
	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

// Command returns the add command with its subcommands; verify gives, for a project's folder, what verifies the platform's artifacts.
func Command(verify func(root string) update.Verifier) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add",
		Short: "Add a part to the project",
	}
	cmd.AddCommand(hostCommand(), clusterTopologyCommand(), clusterTofuCommand(verify), clusterTalosCommand(), clusterKubernetesCommand(), componentCommand(), vswitchCommand())
	return cmd
}
