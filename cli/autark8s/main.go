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
	"github.com/a-h-i/autark8s/cli/internal/buildinfo"
)

// version is set at build time with -ldflags "-X main.version=<tag>".
var version = buildinfo.Dev

func main() {
	if err := cmd.New(version).Execute(); err != nil {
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
