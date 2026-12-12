// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package admin

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

func addAgeCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "add:age <name> <age recipient>",
		Short:   "Let an admin decrypt the project's secrets",
		Long:    "Sets `admins.<name>.age_key` in `autark8s.yaml` to the admin's age recipient, the public key `age-keygen -y` prints, and rewrites `.sops.yaml` from it.\n\nThe secrets that exist are re-encrypted by a person, with the command this prints.",
		Example: "  autark8s admin add:age ada age1ql3z7hjy54pw3hyww5ayyfg7zqgvc7w3j2elw8zmrj2kg5sfn9aqmcac8p",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			changed, sops, err := project.AddAdminAgeKey(root, args[0], args[1])
			if err != nil {
				return err
			}
			if changed {
				fmt.Fprintf(cmd.OutOrStdout(), "set admins.%s.age_key in %s\n", args[0], project.File)
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "%s has this key\n", args[0])
			}
			report.SOPS(cmd.OutOrStdout(), sops)
			return nil
		},
	}
}
