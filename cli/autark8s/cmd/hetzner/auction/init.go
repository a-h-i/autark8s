// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package auction

import (
	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/internal/hetzner/auction"
)

func initCommand(path *string) *cobra.Command {
	return &cobra.Command{
		Use:     "init",
		Short:   "Create a sample auction config offline",
		Long:    "Write the bundled sample to the config file used by `list` and `watch`. Create missing directories and never overwrite an existing file. No project or network is needed.\n\nReview the settings before starting `watch`. The sample enables the optional userscript, which can press Order.",
		Example: "  autark8s hetzner auction init\n  autark8s hetzner auction init --config auction.toml",
		Args:    cobra.NoArgs,
		RunE:    func(cmd *cobra.Command, args []string) error { return auction.Init(cmd.OutOrStdout(), *path) },
	}
}
