// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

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
		Long: "Runs every check on the project's files, in parallel, and prints `PASS`, `FAIL` or `NOT RUN` for each as it ends, then, in name order, what each failed check found. When a check did not pass, the last line names those that failed and those not run. It changes nothing, and needs no age key and no cluster. " +
			"`NOT RUN` is a check that found no fault but could not read all it should, with the reason; the command then fails too. " +
			"When nothing was printed for 10 seconds, it names the checks that still run.\n\n" +
			"Each cluster on Flux is checked with the platform's files of the release it pins, verified and pulled once into `~/.cache/autark8s/`. Of the built-in checks, only those that read these files wait for them.\n\n" +
			"These checks need the network, and the others none:\n\n" +
			"- Those that read a cluster's files, until its release is in the cache: `alert-rules`, `alertmanager-config`, `alloy-syntax`, `certificate-issuers`, `helm-values-refs`, `kustomize`, `lb-pools` and `substitution`. They ask `api.github.com`, `ghcr.io` and Sigstore.\n" +
			"- `kustomize` and `lb-pools`, for schemas from `raw.githubusercontent.com`, until they are in `.cache/kubeconform`.\n" +
			"- `tofu-validate`, on every run: the OpenTofu modules, which are not cached, from `ghcr.io`, and the providers, cached in `.cache/tofu-providers`, from `registry.opentofu.org` and `github.com`.\n\n" +
			"A download that does not arrive is given up on after a limit, and its check is `NOT RUN`.\n\n" +
			"`--only` runs only the named checks; `--skip` then leaves the named ones out. A check is a file `<name>.sh` that defines `check_<name>` (`-` becomes `_`); `--checks` adds those of a folder. Those wait for the clusters' files too, and one that finds no fault while some are missing is `NOT RUN`, whether it reads them or not.",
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
			run, err := check.Start(cmd.Context(), env, release.GitHub{}, opts)
			if err != nil {
				return err
			}
			results := collect(run, cmd.OutOrStdout(), cmd.ErrOrStderr())
			printFindings(cmd.OutOrStdout(), results)
			if len(results) < len(run.Names) {
				return cmd.Context().Err()
			}
			if slices.Contains(run.Names, "cluster-files") {
				for _, line := range append(report.StackNotes(env.Root()), report.RetentionNotes(env.Root())...) {
					fmt.Fprintln(cmd.OutOrStdout(), line)
				}
			}
			return summary(results)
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

// quiet is how long a run prints nothing before it names the checks that still run.
const quiet = 10 * time.Second

// collect prints each check's verdict as it ends, and returns the results in name order.
func collect(run *check.Run, out, errOut io.Writer) []check.Result {
	var results []check.Result
	left := slices.Clone(run.Names)
	silence := time.NewTicker(quiet)
	defer silence.Stop()
	for {
		select {
		case r, ok := <-run.Results:
			if !ok {
				slices.SortFunc(results, func(a, b check.Result) int { return strings.Compare(a.Name, b.Name) })
				return results
			}
			fmt.Fprintln(out, r.Verdict, r.Name)
			results = append(results, r)
			left = slices.DeleteFunc(left, func(name string) bool { return name == r.Name })
			silence.Reset(quiet)
		case <-silence.C:
			fmt.Fprintln(errOut, "autark8s: still running:", strings.Join(left, ", "))
		}
	}
}

// printFindings prints what each failed check found, and once for all the checks it held up, each reason that one was not run.
func printFindings(out io.Writer, results []check.Result) {
	heldUp := map[string][]string{}
	for _, r := range results {
		for _, why := range r.Missing {
			heldUp[why] = append(heldUp[why], r.Name)
		}
	}
	block := func(names, text string) {
		fmt.Fprintf(out, "%s:\n  %s\n", names, strings.ReplaceAll(text, "\n", "\n  "))
	}
	for _, r := range results {
		if r.Verdict == check.Fail && r.Output != "" {
			block(r.Name, r.Output)
		}
		for _, why := range r.Missing {
			if names := heldUp[why]; names[0] == r.Name {
				block(strings.Join(names, ", "), "not run: "+why)
			}
		}
	}
}

// summary is the error that names the checks that failed and those not run; nil when all passed.
func summary(results []check.Result) error {
	named := map[check.Verdict][]string{}
	for _, r := range results {
		named[r.Verdict] = append(named[r.Verdict], r.Name)
	}
	failed, notRun := named[check.Fail], named[check.NotRun]
	switch {
	case len(failed) > 0 && len(notRun) > 0:
		return fmt.Errorf("%d of %d checks failed: %s; %d not run: %s", len(failed), len(results), strings.Join(failed, ", "), len(notRun), strings.Join(notRun, ", "))
	case len(failed) > 0:
		return fmt.Errorf("%d of %d checks failed: %s", len(failed), len(results), strings.Join(failed, ", "))
	case len(notRun) > 0:
		return fmt.Errorf("%d of %d checks not run: %s", len(notRun), len(results), strings.Join(notRun, ", "))
	}
	return nil
}
