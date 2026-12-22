// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package auction

import (
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/hetzner/auction"
)

func watchCommand(path *string) *cobra.Command {
	var once bool
	var threshold float64
	var order string
	cmd := &cobra.Command{
		Use:     "watch",
		Short:   "Watch public auction offers and alert on matching servers",
		Long:    "Watch until Ctrl+C, or check once and show the ten best scored listings. No project or credentials are needed. Record sightings and logs under $XDG_STATE_HOME/hetzner-auction-watch (default ~/.local/state/hetzner-auction-watch). Hits open browser tabs and play a sound.\n\nIn userscript mode the optional userscript can press Order and report Robot sign-in status to 127.0.0.1:47615 during continuous watch. The --open-order diagnostic skips config even with ordering disabled and can trigger the same Order request. You must confirm any purchase yourself in Robot.",
		Example: "  autark8s hetzner auction watch --once\n  autark8s hetzner auction watch",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			defer interact.Interruptible(cmd)()
			r := runner(cmd)
			if cmd.Flags().Changed("open-order") {
				id, err := strconv.ParseInt(order, 10, 64)
				if err != nil || id <= 0 || cmd.Flags().Changed("once") || cmd.Flags().Changed("threshold") {
					return fmt.Errorf("--open-order requires a positive listing ID without --once or --threshold")
				}
				return r.OpenOrder(cmd.Context(), id)
			}
			opts := auction.Options{Config: *path, Once: once}
			if cmd.Flags().Changed("threshold") {
				opts.Threshold = &threshold
			}
			return r.Run(cmd.Context(), opts)
		},
	}
	cmd.Flags().BoolVar(&once, "once", false, "check one feed and exit")
	cmd.Flags().Float64Var(&threshold, "threshold", 0, "fraction below the big memory baseline to accept (default from config)")
	cmd.Flags().StringVar(&order, "open-order", "", "open one listing by ID, ignoring config and allowing the userscript to press Order")
	return cmd
}
