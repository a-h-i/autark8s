// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/internal/hetzner"
)

func keysCommand() *cobra.Command {
	var apply bool
	cmd := &cobra.Command{
		Use:     "keys",
		Short:   "Preview missing admin SSH keys in Robot",
		Long:    "Compare admin SSH keys with Robot by fingerprint. Only --apply adds missing keys. Existing keys keep their names and stay in Robot. After a failure check Robot and preview again before retrying.",
		Example: "  autark8s hetzner keys\n  autark8s hetzner keys --apply",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			return hetzner.Keys(cmd.Context(), root, cmd.OutOrStdout(), apply)
		},
	}
	cmd.Flags().BoolVar(&apply, "apply", false, "add missing admin SSH keys to Robot")
	return cmd
}
