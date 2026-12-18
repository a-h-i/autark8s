// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package admin

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

func removeCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "remove <name>",
		Short:   "Remove an admin from the project",
		Long:    "Removes `admins.<name>` from `autark8s.yaml`, with the admin's SSH key and age key, and rewrites `.sops.yaml` and re-encrypts every secret without the admin's key, with a new data key, when the admin had one. Run again after it was interrupted, it finishes the re-encryption. The last admin with an age key is not removed.",
		Example: "  autark8s admin remove bob",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			env, err := tool.For(root)
			if err != nil {
				return err
			}
			var name string
			if len(args) > 0 {
				name = args[0]
			}
			if err := interact.New(cmd).Fill([]interact.Value{interact.Arg("name", "the admin to remove", &name)}, nil); err != nil {
				return err
			}
			removed, err := project.RemoveAdmin(cmd.Context(), env, name)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if removed.Finished {
				fmt.Fprintf(out, "%s has no admins.%s: bringing the secrets in line with it, as an earlier run did not\n", project.File, name)
			} else {
				fmt.Fprintf(out, "removed admins.%s from %s\n", name, project.File)
			}
			fmt.Fprintln(out, "next: run `autark8s host configure` on each host, which takes the admin's SSH key off it")
			if !removed.HadAgeKey {
				return nil
			}
			err = report.Secrets(out, removed.Secrets)
			fmt.Fprintln(out, "then: change every value the admin could read where it comes from, such as a provider's key or password, and put the new one in with sops edit. The admin may know the old values, and git keeps the old files.")
			return err
		},
	}
}
