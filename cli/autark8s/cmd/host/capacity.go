// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package host

import (
	"bytes"
	"errors"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/internal/capacity"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

func capacityCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "capacity",
		Short: "Show what each host has, and what its VMs are allocated",
		Long: "Prints one block per host in `topology/hosts/`: its memory, its CPU threads and each storage pool, against what the VMs in `topology/clusters/` are allocated, " +
			"each with a bar of the share allocated. It reads the files only.\n\n" +
			"Sizes are in GiB from 1 GiB up, else in MiB. Shared vCPUs show as vCPUs per thread, and may pass 100%. " +
			"A pool whose capacity the host file's `storage` block doesn't give shows as unknown. " +
			"A line over 100% is overcommitted, and shows in orange on a terminal unless `NO_COLOR` is set. Memory or a pool over 100% fails the `host-capacity` check.",
		Example: "  autark8s host capacity",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			env, err := tool.For(root)
			if err != nil {
				return err
			}
			out, ok := cmd.OutOrStdout().(*os.File)
			color := ok && term.IsTerminal(int(out.Fd())) && os.Getenv("NO_COLOR") == ""
			var said bytes.Buffer
			if err := capacity.Report(cmd.Context(), env, cmd.OutOrStdout(), &said, color); err != nil {
				if text := strings.TrimSpace(said.String()); text != "" {
					return errors.New(text)
				}
				return err
			}
			return nil
		},
	}
}
