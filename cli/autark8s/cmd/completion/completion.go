// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package completion offers a project's own names when the shell completes a command's argument.
package completion

import (
	"regexp"
	"slices"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Kind lists the names of one sort that the project at root has.
type Kind func(root string) ([]string, error)

// Cluster is the kind of a cluster's name.
var Cluster Kind = topology.Clusters

// offered matches a cluster's name as the schema allows it; the shell evaluates any other.
var offered = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// Names completes a command's first argument with the names of kind the schema allows, and leaves the later ones to the shell.
func Names(kind Kind) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
		if len(args) > 0 {
			return nil, cobra.ShellCompDirectiveDefault
		}
		root, err := flags.ProjectRoot(cmd)
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		names, err := kind(root)
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		names = slices.DeleteFunc(names, func(name string) bool { return !offered.MatchString(name) })
		return names, cobra.ShellCompDirectiveNoFileComp
	}
}
