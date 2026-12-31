// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/buildinfo"
	"github.com/a-h-i/autark8s/cli/internal/homepath"
	"github.com/a-h-i/autark8s/cli/internal/project"
)

func initCommand(build buildinfo.Build) *cobra.Command {
	var checkout string
	cmd := &cobra.Command{
		Use:   "init [directory]",
		Short: "Make a folder an autark8s project",
		Long: "Makes the folder a git repository if it is not in one, and writes:\n\n" +
			"- `" + project.File + "`, which marks it as a project's root;\n" +
			"- `mise.toml`, which pins this command, and `.mise/autark8s.toml`, which pins the tools it runs;\n" +
			"- `" + project.CompletionPath + "`, which has mise load the shell's Tab completion for this command in a project on a release;\n" +
			"- `AGENTS.md`, the rules for coding agents working in the project;\n" +
			"- `.gitignore`, `.editorconfig`, `.gitleaks.toml` and Prettier's two files;\n" +
			"- `talos/oidc.yaml`, `ansible/requirements.yml` and `kubernetes/settings/`, with placeholder values;\n" +
			"- `dashboards/`, with the dashboards for this CLI release.\n\n" +
			"The folder is created if it does not exist. A file already there is kept; a project file already there stops it.",
		Example: "  autark8s init infra",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = homepath.Expand(args[0])
			}
			from := project.Platform{Release: build.Tag()}
			if from.Release == "" {
				var err error
				from, err = project.Checkout(dir, homepath.Expand(checkout))
				if err != nil {
					return err
				}
			}
			created, err := project.Init(dir, from)
			if len(created) > 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "made %s an autark8s project\n", dir)
			}
			for _, name := range created {
				report.Created(cmd.OutOrStdout(), dir, filepath.Join(dir, name))
			}
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintln(out, "before a cluster is made, name this repository: `autark8s repo set <url>`")
			fmt.Fprintln(out, "the settings are placeholders; before a cluster is made, change:")
			fmt.Fprintln(out, "  dns.infra.zone, your domain: `autark8s dns infra set --zone <domain>`")
			fmt.Fprintln(out, "  autark8s.yaml: certificates.issuers.letsencrypt-dns01.acme.email, the certificates' contact address")
			fmt.Fprintln(out, "  kubernetes/settings/operator-oidc-vars.yaml and talos/oidc.yaml: your OpenID Connect provider")
			fmt.Fprintln(out, "next: run `mise trust && mise install && mise lock && mise install` in the project")
			return nil
		},
	}
	if build.Tag() == "" {
		cmd.Flags().StringVar(&checkout, "checkout", "", "repository root for this development build (required)")
		cmd.Example = "  autark8s init --checkout ../autark8s infra"
	}
	return cmd
}
