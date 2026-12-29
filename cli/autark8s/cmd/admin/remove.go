// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package admin

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

func removeCommand() *cobra.Command {
	return &cobra.Command{
		Use:               "remove <name>",
		Short:             "Remove an admin from the project",
		Long:              "Removes `admins.<name>` from `autark8s.yaml`, with the admin's SSH key and age key, then rewrites `.sops.yaml` and re-encrypts every secret that is out of line with `autark8s.yaml`. A secret the admin could read gets a new data key. Run again after it was interrupted, it finishes the re-encryption, and exits 1 because the admin is already gone, as it does for any name `autark8s.yaml` doesn't have. The last admin with an age key is not removed.",
		Example:           "  autark8s admin remove bob",
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completion.Names(completion.Admin),
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := flags.ProjectEnv(cmd)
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
			out := cmd.OutOrStdout()
			if removed.Removed {
				fmt.Fprintf(out, "removed admins.%s from %s\n", name, project.File)
				fmt.Fprintln(out, "next: run `autark8s host configure` on each host, which takes the admin's SSH key off it")
			}
			if !removed.Secrets.Nothing() {
				err = errors.Join(err, report.Secrets(out, removed.Secrets))
			}
			switch {
			case removed.HadAgeKey:
				fmt.Fprintln(out, "then: change every value the admin could read where it comes from, such as a provider's key or password, and put the new one in with sops edit. The admin may know the old values, and git keeps the old files.")
			case !removed.Removed && len(removed.Secrets.ReEncrypted) > 0:
				fmt.Fprintln(out, "if this finished an interrupted removal, change every value that admin could read where it comes from, and run `autark8s host configure` on each host")
			}
			return err
		},
	}
}
