// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/terminal"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

func passphraseCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "passphrase <host>",
		Short: "Print a host's LUKS passphrase",
		Long: "Prints `luks_passphrase` from `ansible/inventory/host_vars/<host>.sops.yaml`, for an operator at the host's console when `autark8s host unlock` can't reach it. " +
			"**It prints a secret.** Where a command needs it, pipe the output into that command.\n\n" +
			"Every real `autark8s host install` replaces the passphrase. The one before it is in an earlier commit of the host's secrets file.",
		Example:           "  autark8s host passphrase host-1",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completion.Names(completion.Host),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			if err := checkHosts(root, args); err != nil {
				return err
			}
			env, err := tool.For(root)
			if err != nil {
				return err
			}
			passphrase, err := project.ReadPassphrase(cmd.Context(), env, args[0])
			if err != nil {
				return err
			}
			_, err = fmt.Fprintf(terminal.Raw(cmd.OutOrStdout()), "%s\n", passphrase)
			return err
		},
	}
}
