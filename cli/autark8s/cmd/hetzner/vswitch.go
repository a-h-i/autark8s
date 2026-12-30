// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/internal/hetzner"
)

func switchCommand() *cobra.Command {
	group := &cobra.Command{Use: "vswitch", Short: "Inspect and reconcile Hetzner vSwitches"}
	group.AddCommand(&cobra.Command{
		Use:     "list",
		Short:   "List Robot vSwitch IDs, VLANs and cancellation states",
		Long:    "Read the complete Robot vSwitch list, including cancelled predecessors. No local declarations are required.",
		Example: "  autark8s hetzner vswitch list",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			return hetzner.ListSwitches(cmd.Context(), root, cmd.OutOrStdout())
		},
	})
	group.AddCommand(&cobra.Command{
		Use:               "status <name>",
		Short:             "Inspect subnets and server readiness by name",
		Long:              "Show the bound Robot network or resolve one active name without a declaration. In-process servers may be joining or leaving.",
		Example:           "  autark8s hetzner vswitch status blue",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completion.Names(completion.Switch),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			return hetzner.SwitchStatus(cmd.Context(), root, args[0], cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	})
	var sync, cancel bool
	reconcile := &cobra.Command{
		Use:               "sync <name>",
		Short:             "Preview creation, local refresh and exact membership",
		Long:              "Apply saves confirmed Robot fields, writing the file anew so its spacing, comments and order may change, then queues additions before removals without waiting for readiness. All extra servers are removed, even unmanaged ones. An empty cluster map disconnects everyone. Check status after applying.",
		Example:           "  autark8s hetzner vswitch sync blue\n  autark8s hetzner vswitch sync blue --apply",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completion.Names(completion.SyncableSwitch),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			return hetzner.SyncSwitch(cmd.Context(), root, args[0], cmd.OutOrStdout(), cmd.ErrOrStderr(), sync)
		},
	}
	reconcile.Flags().BoolVar(&sync, "apply", false, "apply the displayed changes without prompting")
	remove := &cobra.Command{
		Use:               "delete <name>",
		Short:             "Preview immediate cancellation and local cleanup",
		Long:              "Requires an active Robot binding and no cluster references. Apply cancels immediately and removes only the unchanged declaration after confirmation. Verify uncertain outcomes in Robot before retrying.",
		Example:           "  autark8s hetzner vswitch delete ingress\n  autark8s hetzner vswitch delete ingress --apply",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completion.Names(completion.DeletableSwitch),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			return hetzner.DeleteSwitch(cmd.Context(), root, args[0], cmd.OutOrStdout(), cmd.ErrOrStderr(), cancel)
		},
	}
	remove.Flags().BoolVar(&cancel, "apply", false, "cancel immediately and remove the unchanged declaration after confirmation")
	group.AddCommand(reconcile, remove)
	return group
}
