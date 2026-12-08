// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package flags

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/internal/project"
)

// AddTools gives cmd the --tools flag.
func AddTools(cmd *cobra.Command) {
	cmd.Flags().String("tools", "", "the autark8s tools to pin: a release's tag, or a folder that holds the tree (default: this CLI's release)")
}

// Tools reads the --tools flag; without it, the tools are the release of version, this CLI's own.
func Tools(cmd *cobra.Command, version string) (project.Tools, error) {
	value, err := cmd.Flags().GetString("tools")
	if err != nil {
		return project.Tools{}, err
	}
	if value == "" && version != "dev" {
		// A release's binary carries its tag without the v.
		return project.Tools{Release: "v" + strings.TrimPrefix(version, "v")}, nil
	}
	return project.ParseTools(value)
}
