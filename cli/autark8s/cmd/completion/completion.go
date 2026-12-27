// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package completion offers a project's own names when the shell completes a command's argument.
package completion

import (
	"context"
	"slices"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Kind lists the names of one sort that the project at root has.
type Kind func(root string) ([]string, error)

// Cluster is the kind of a cluster's name.
var Cluster Kind = topology.Clusters

// Host is the kind of a host's name.
var Host Kind = topology.Hosts

type lineKey struct{}

// WithLine returns ctx with line, the words the process was started with, the last being the one to complete.
func WithLine(ctx context.Context, line []string) context.Context {
	return context.WithValue(ctx, lineKey{}, line)
}

// afterDash reports whether `--` stands before the word to complete, which Cobra does not tell.
func afterDash(cmd *cobra.Command) bool {
	line, _ := cmd.Context().Value(lineKey{}).([]string)
	return len(line) > 0 && slices.Contains(line[:len(line)-1], "--")
}

// Names completes a command's first argument with the names of kind, and leaves the later ones to the shell.
func Names(kind Kind) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if len(args) > 0 || afterDash(cmd) {
			return nil, cobra.ShellCompDirectiveDefault
		}
		return offer(cmd, kind)
	}
}

// Repeated completes every argument of a command with the names of kind that the line does not have yet.
func Repeated(kind Kind) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if afterDash(cmd) {
			return nil, cobra.ShellCompDirectiveDefault
		}
		names, directive := offer(cmd, kind)
		return slices.DeleteFunc(names, func(name string) bool { return slices.Contains(args, name) }), directive
	}
}

// offer is the names of kind in the command's project, or none when they can't be listed.
func offer(cmd *cobra.Command, kind Kind) ([]cobra.Completion, cobra.ShellCompDirective) {
	root, err := flags.ProjectRoot(cmd)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names, err := kind(root)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}
