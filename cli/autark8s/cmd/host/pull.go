// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

func pullCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "pull <name>",
		Short: "Replace a host file's hardware block with what its server has",
		Long: "Reads the memory, CPUs, uplink (its MAC, prefix and gateway) and drives of the server at the host file's `address` over SSH as `root`, with your `ssh` and its settings, and changes nothing on the server. " +
			"It replaces the `hardware` block of `topology/hosts/<name>.yaml`, comments in it included, and prints each line it took out (`-`) and put in (`+`). " +
			"The rest of the file keeps its values and comments; its blank lines, line breaks and quotes may change. " +
			"It writes nothing when the block already states what the server has.\n\n" +
			"It never edits the `storage` block: when a drive it names has gone or changed, edit it yourself. " +
			"Nor does it edit `cpus`: it compares the server's CPUs with `cpus.exclusive` and `cpus.shared`, names the CPUs a pool holds that the server lacks and the server's CPUs that no pool holds, and then exits non-zero.",
		Example:           "  autark8s host pull epyc-7502",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completion.Names(completion.Host),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			p := model.Open(root)
			host, err := p.Host(args[0])
			if err != nil {
				return err
			}
			stated, err := host.ReadToReach("address", "cpus")
			if err != nil {
				return err
			}
			hardware, cpus, err := project.ReadHardware(cmd.Context(), stated.Address, cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			change, err := host.SetHardware(hardware)
			if err != nil {
				return err
			}
			report.Elsewhere(cmd.ErrOrStderr(), p)
			if err := host.Save(); err != nil {
				return err
			}
			if change.Changed() {
				report.Changed(cmd.OutOrStdout(), root, host.Path())
				for _, line := range lineChanges(string(change.Was), string(change.Is)) {
					fmt.Fprintln(cmd.OutOrStdout(), line)
				}
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "the hardware block of %s matches the server\n", project.FromRoot(root, host.Path()))
			}
			return project.CheckCPUs(project.FromRoot(root, host.Path()), stated.CPUs, cpus)
		},
	}
}

// lineChanges is the shortest edit from the text a to b, as `- ` and `+ ` lines, without the blank ones.
func lineChanges(was, is string) []string {
	a, b := nonEmpty(was), nonEmpty(is)
	common := make([][]int, len(a)+1)
	for i := range common {
		common[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				common[i][j] = common[i+1][j+1] + 1
			} else {
				common[i][j] = max(common[i+1][j], common[i][j+1])
			}
		}
	}
	var changes []string
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			i, j = i+1, j+1
		case j < len(b) && (i == len(a) || common[i][j+1] >= common[i+1][j]):
			changes = append(changes, "+ "+b[j])
			j++
		default:
			changes = append(changes, "- "+a[i])
			i++
		}
	}
	return changes
}

func nonEmpty(text string) []string {
	return slices.DeleteFunc(strings.Split(text, "\n"), func(line string) bool { return strings.TrimSpace(line) == "" })
}
