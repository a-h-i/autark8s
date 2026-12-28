// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command autark8s creates and maintains autark8s projects.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/cluster"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/internal/buildinfo"
)

// version is set at build time with -ldflags "-X main.version=<tag>".
var version = buildinfo.Dev

func main() {
	ctx := completion.WithLine(context.Background(), os.Args[1:])
	root := cmd.New(version)
	// Cobra prints a group's help and succeeds on a name the group does not have.
	ran, err := root, cmd.UnknownSubcommand(root, os.Args[1:])
	if err == nil {
		ran, err = root.ExecuteContextC(ctx)
	}
	if err != nil {
		// A shell that evaluates or captures the output must not stay on an earlier config.
		if line, ok := ran.Annotations[cluster.OnFailure]; ok {
			fmt.Println(line)
		}
		// A tool that had the terminal returns its bare exit error, and has said why itself.
		if exit, ok := err.(*exec.ExitError); ok {
			os.Exit(exit.ExitCode())
		}
		if errors.Is(err, context.Canceled) {
			os.Exit(130)
		}
		fmt.Fprintln(os.Stderr, "autark8s:", err)
		os.Exit(1)
	}
}
