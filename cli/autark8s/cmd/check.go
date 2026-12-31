// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/check"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

func checkCommand() *cobra.Command {
	var root string
	var opts check.Options
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Run the static checks on the project's files",
		Long: "Runs every check on the project's files, in parallel, and prints `PASS` or `FAIL` for each, in name order, then each failed check's name with what it found, and a summary line. It changes nothing, and needs no age key and no cluster. " +
			"Each cluster on Flux is checked with the platform's files of the release it pins, verified and pulled once into `~/.cache/autark8s/`.\n\n" +
			"`--only` runs only the named checks; `--skip` then leaves the named ones out. A check is a file `<name>.sh` that defines `check_<name>` (`-` becomes `_`); `--checks` adds those of a folder.",
		Example: "  autark8s check\n  autark8s check --only topology-schema --only host-capacity",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			projectRoot, projectErr := flags.ProjectRoot(cmd)
			var err error
			if root == "" {
				if root, err = projectRoot, projectErr; err != nil {
					return err
				}
			} else if root, err = filepath.Abs(root); err != nil {
				return err
			}
			tools := root
			if _, err := os.Stat(filepath.Join(root, project.File)); err != nil && projectErr == nil {
				tools = projectRoot
			}
			env, err := tool.For(tools)
			if err != nil {
				return err
			}
			env = env.Over(root)
			results, err := check.Run(cmd.Context(), env, release.GitHub{}, opts)
			if err != nil {
				return err
			}
			var failed []check.Result
			for _, r := range results {
				if r.Passed {
					fmt.Fprintln(cmd.OutOrStdout(), "PASS "+r.Name)
					continue
				}
				failed = append(failed, r)
				fmt.Fprintln(cmd.OutOrStdout(), "FAIL "+r.Name)
			}
			var names []string
			for _, r := range failed {
				names = append(names, r.Name)
				if r.Output != "" {
					fmt.Fprintf(cmd.OutOrStdout(), "%s:\n  %s\n", r.Name, strings.ReplaceAll(r.Output, "\n", "\n  "))
				}
			}
			if slices.ContainsFunc(results, func(r check.Result) bool { return r.Name == "cluster-files" }) {
				for _, line := range append(report.StackNotes(env.Root()), report.RetentionNotes(env.Root())...) {
					fmt.Fprintln(cmd.OutOrStdout(), line)
				}
			}
			if len(failed) > 0 {
				return fmt.Errorf("%d of %d checks failed: %s", len(failed), len(results), strings.Join(names, ", "))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&root, "root", "", "check this folder, which need not be a project: with its own tools when it is one, else the project's (the project)")
	cmd.Flags().StringArrayVar(&opts.Folders, "checks", nil, "add the checks of this folder")
	cmd.Flags().StringArrayVar(&opts.Only, "only", nil, "run only this check")
	cmd.Flags().StringArrayVar(&opts.Skip, "skip", nil, "leave this check out")
	for _, flag := range []string{"only", "skip"} {
		_ = cmd.RegisterFlagCompletionFunc(flag, completion.Unused(flag, completion.Words(check.Names()...)))
	}
	return cmd
}
