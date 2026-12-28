// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/internal/doctor"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

func doctorCommand() *cobra.Command {
	var fix bool
	cmd := &cobra.Command{
		Use:       "doctor [repo|admin]",
		Short:     "Check that this workstation is ready to work on the project",
		ValidArgs: []string{string(doctor.Repo), string(doctor.Admin)},
		Long: "Checks this workstation for a role, and prints a header per role, then one `OK` or `FAIL` line per check, with how to fix each failure. " +
			"`repo`, the default, is for editing the project and running `autark8s check`: bash 5, mise and the project's tools at their pinned versions, `mise.lock`, and git's `origin`. " +
			"`admin` adds what decrypting secrets and reaching hosts and clusters needs: your age key, where decrypted files go, `xorriso`, `ssh-keygen` and `ssh-keyscan`.\n\n" +
			"It changes nothing. With `--fix` it first fixes the workstation's tools, and refuses to run as root: `mise self-update` when mise is older than the project needs, " +
			"`mise lock` when `mise.lock` is missing, which writes it in the project and needs the project's `uv`, installed first, and `mise install --locked`. What needs root or an age key, it names the command or page for. " +
			"A fix that fails is printed, and the checks still run.",
		Example: "  autark8s doctor\n  autark8s doctor admin --fix",
		Args:    cobra.MatchAll(cobra.MaximumNArgs(1), cobra.OnlyValidArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			role := doctor.Repo
			if len(args) == 1 {
				role = doctor.Role(args[0])
			}
			d := doctor.Doctor{Env: tool.Plain(root)}
			out := cmd.OutOrStdout()
			if fix {
				if err := d.Fix(cmd.Context(), out); err != nil && cmd.Context().Err() == nil {
					fmt.Fprintln(cmd.ErrOrStderr(), "autark8s: --fix:", err)
				}
			}
			groups := d.Diagnose(cmd.Context(), role)
			if err := cmd.Context().Err(); err != nil {
				return err
			}
			for _, g := range groups {
				fmt.Fprintln(out, g.Title)
				for _, l := range g.Lines {
					if l.OK {
						fmt.Fprintln(out, "  OK    "+l.What)
						continue
					}
					fmt.Fprintln(out, "  FAIL  "+l.What)
					fmt.Fprintln(out, "        fix: "+l.Fix)
				}
			}
			switch n := doctor.Failed(groups); n {
			case 0:
				return nil
			case 1:
				return errors.New("1 check failed")
			default:
				return fmt.Errorf("%d checks failed", n)
			}
		},
	}
	cmd.Flags().BoolVar(&fix, "fix", false, "first fix the workstation's tools through mise")
	return cmd
}
