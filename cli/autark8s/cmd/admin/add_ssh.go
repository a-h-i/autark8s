// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package admin

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

func addSSHCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "add:ssh <name> <public key | path to its file>",
		Short:   "Add an admin's SSH public key to the project",
		Long:    "Sets `admins.<name>.ssh_key` in `autark8s.yaml`. The key is given itself, as a `.pub` file holds it, or as the path of that file: a path that does not end in `.pub` gets it, so the private key is never read.\n\nThe key's comment is dropped; the name says whose it is. An admin has one key: a second key of the same person gets a name of its own.",
		Example: "  autark8s admin add:ssh ada ~/.ssh/id_ed25519\n  autark8s admin add:ssh bob \"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl\"",
		Args:    cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			changed, err := project.AddAdminSSHKey(root, args[0], strings.Join(args[1:], " "))
			if err != nil {
				return err
			}
			if !changed {
				fmt.Fprintf(cmd.OutOrStdout(), "%s has this key\n", args[0])
				return nil
			}
			fmt.Fprintf(cmd.OutOrStdout(), "set admins.%s.ssh_key in %s\n", args[0], project.File)
			return nil
		},
	}
}
