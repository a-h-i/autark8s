// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Command autark8s creates and maintains autark8s projects.
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/cluster"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/planrun"
	"github.com/a-h-i/autark8s/cli/internal/buildinfo"
	"github.com/a-h-i/autark8s/cli/internal/terminal"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// version is set at build time with -ldflags "-X main.version=<tag>".
var version = buildinfo.Dev

func main() {
	args := os.Args[1:]
	root := cmd.New(version)
	ctx, ignored := interruptible(completion.WithLine(context.Background(), args))
	ended := make(chan error, 1)
	go func() {
		// Cobra prints a group's help and succeeds on a name the group does not have.
		err := cmd.UnknownSubcommand(root, args)
		if err == nil {
			err = root.ExecuteContext(ctx)
		}
		ended <- err
	}()
	var err error
	select {
	case err = <-ended:
		if err != nil {
			tool.AwaitCancel(ctx)
		}
	case err = <-ignored:
	}

	ran, _, _ := root.Find(args)
	// A shell that evaluates or captures the output must not stay on an earlier config.
	if line, ok := ran.Annotations[cluster.OnFailure]; ok && err != nil {
		fmt.Fprintln(terminal.Stdout, line)
	}
	// A tool that had the terminal returns its bare exit error, and has said why itself.
	exit, said := err.(*exec.ExitError)
	_, shown := err.(*planrun.Shown)
	switch {
	case err == nil:
	case ctx.Err() != nil:
		changing, _ := ran.Flags().GetBool("apply")
		if text := interruption(err, changing); text != "" {
			fmt.Fprintln(terminal.Stderr, "autark8s:", text)
		}
		os.Exit(interruptedCode)
	case said:
		os.Exit(exit.ExitCode())
	case shown:
		os.Exit(1)
	default:
		fmt.Fprintln(terminal.Stderr, "autark8s:", err)
		os.Exit(1)
	}
}
