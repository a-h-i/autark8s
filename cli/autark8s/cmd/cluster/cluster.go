// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// Package cluster holds the cluster command and its subcommands, one per file.
package cluster

import (
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/internal/buildinfo"
)

// Command returns the cluster command; build is the running CLI's; verify gives, for a project's folder, what verifies the platform's artifacts.
func Command(build buildinfo.Build, verify func(root string) release.Verifier) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cluster",
		Short: "Add a cluster, reach it, and bring it in line with the project",
	}
	cmd.AddCommand(addCommand(build, verify), talosconfigCommand(), kubeconfigCommand(), runtimeFolderCommand(), tofuCommand(), syncCommand(), upgradeCommand(), bootstrapCommand(), componentCommand(), signalCommand(), issuerCommand(), dnsCommand(), patchCommand(), proveCommand(), snapshotCommand())
	return cmd
}
