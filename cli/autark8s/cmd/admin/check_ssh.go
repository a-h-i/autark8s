// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package admin

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

func checkSSHCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "check:ssh",
		Short:   "Check the admins' SSH public keys in the project",
		Long:    "Reads every `admins.<name>.ssh_key` in `autark8s.yaml` and prints each admin whose key is not one `add:ssh` would write: a key that does not parse as its kind, has a comment, or another admin has. It changes nothing, and fails when a key is wrong.",
		Example: "  autark8s admin check:ssh",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			problems, err := project.CheckAdminSSHKeys(root)
			if err != nil {
				return err
			}
			for _, p := range problems {
				fmt.Fprintln(cmd.OutOrStdout(), p)
			}
			if len(problems) > 0 {
				return fmt.Errorf("%d admin SSH keys in %s are wrong", len(problems), project.File)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "every admin's SSH key in %s is valid\n", project.File)
			return nil
		},
	}
}
