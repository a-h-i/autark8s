// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/internal/project"
)

func initCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "init [directory]",
		Short: "Make a folder an autark8s project",
		Long:  "Writes " + project.File + " into the folder, which marks it as a project's root. The folder is created if it does not exist; nothing in it is overwritten.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			if err := project.Init(dir); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "created %s in %s\n", project.File, dir)
			return nil
		},
	}
}
