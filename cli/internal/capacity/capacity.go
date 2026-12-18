// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package capacity reads what each host of a project has and what the clusters' VMs take of it, with capacity.sh, which
// the host-capacity check runs too.
package capacity

import (
	"context"
	_ "embed"
	"io"

	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// Script is capacity.sh: shell functions to source, run from the project's root.
//
//go:embed capacity.sh
var Script string

//go:embed report.sh
var report string

// Report prints one block per host: its memory, CPU threads and storage pools against what the VMs are allocated, each
// with a bar of the share allocated. With color, a line over 100% is orange.
func Report(ctx context.Context, env tool.Env, out, errOut io.Writer, color bool) error {
	cmd := env.Bash(ctx, Script+"\n"+report)
	if color {
		cmd.Env = append(cmd.Env, "CAPACITY_COLOR=1")
	}
	cmd.Stdout, cmd.Stderr = out, errOut
	return cmd.Run()
}
