// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package cmd holds the autark8s command and its commands, one per file. A command with subcommands
// has a folder of its own.
package cmd

import (
	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/admin"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/cluster"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/dns"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/hetzner"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/host"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/observability"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/repo"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/secret"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/tofu"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/vswitch"
	"github.com/a-h-i/autark8s/cli/internal/buildinfo"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/terminal"
)

// New returns the autark8s command, reporting version as its own.
func New(version string) *cobra.Command { return NewWith(version, sigstore) }

// NewWith returns the autark8s command with verify giving, for a project's folder, what verifies the platform's artifacts.
func NewWith(version string, verify func(root string) release.Verifier) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "autark8s",
		Short: "Create and maintain autark8s projects",
		Long: "Creates an autark8s project and adds its parts to it: hosts, clusters, vSwitches, components and admins. " +
			"Starter files pass their schemas, and a command never replaces a file that exists: it stops instead. " +
			"The project's shared files, such as `autark8s.yaml`, `.sops.yaml` and a cluster's `kustomization.yaml` files, it edits in place.\n\n" +
			"A command works on the nearest folder, from the working folder upwards, that holds `autark8s.yaml`. " +
			"`--project` starts the search in another folder.\n\n" +
			"`autark8s init` pins this command in the project's `mise.toml` and the tools it runs in `.mise/autark8s.toml`, " +
			"so `mise install` gives everyone on the project the same versions.",
		Example:       "  autark8s init infra\n  autark8s --project infra host add epyc-7502 --address 198.51.100.13 --region fsn1.hetzner --cpus 64 --memory-mib 262144",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	cmd.SetOut(terminal.Stdout)
	cmd.SetErr(terminal.Stderr)
	build := buildinfo.Parse(version)
	flags.AddProject(cmd)
	cmd.AddCommand(initCommand(build), checkCommand(), doctorCommand(), updateCommand(build, verify), admin.Command(), cluster.Command(build, verify), hetzner.Command(), host.Command(), repo.Command(), observability.Command(), vswitch.Command(), dns.Command(), secret.Command(), tofu.Command())
	return cmd
}

// UnknownSubcommand refuses args that give a group below root a name it has no subcommand for.
func UnknownSubcommand(root *cobra.Command, args []string) error {
	group, rest, err := root.Find(args)
	if err != nil || !group.HasParent() || group.Runnable() || !group.HasSubCommands() {
		return nil
	}
	group.InitDefaultHelpFlag()
	// A line Cobra cannot parse, or that asks for help, is left to Cobra.
	if group.ParseFlags(rest) != nil {
		return nil
	}
	if help, err := group.Flags().GetBool("help"); err != nil || help {
		return nil
	}
	return cobra.NoArgs(group, group.Flags().Args())
}

// sigstore verifies with cosign, at the version the CLI was built with.
func sigstore(root string) release.Verifier {
	return release.Sigstore{Root: root, Digests: release.Registry{}, Cosign: release.Cosign(release.CosignVersion)}
}
