// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package tofu holds the tofu command, and the run that cluster tofu shares with it.
package tofu

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/completion"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// Command returns the tofu command.
func Command() *cobra.Command {
	return &cobra.Command{
		Use:   "tofu <root> -- <tofu args>...",
		Short: "Run OpenTofu in one of the project's roots",
		Long: "Runs `tofu` in `tofu/<root>`, any folder under `tofu/` that has a `state.sops.yaml`, with what its state needs:\n\n" +
			"- its state and plans encrypted with the passphrase in that file;\n" +
			"- the state bucket's credentials from the root's `backend.sops.yaml`, when it has one;\n" +
			"- for `clusters/<cluster>`, when the project has `topology/clusters/<cluster>.yaml`, a Talos client certificate, valid 2 hours, made for the run.\n\n" +
			"The arguments after `--` are tofu's, and a path in them is relative to the root's folder. Run `-- init` first in a new root. It exits with tofu's own code.",
		Example:           "  autark8s tofu dns -- init\n  autark8s tofu dns -- plan\n  autark8s tofu clusters/ci -- state list",
		ValidArgsFunction: completion.Names(completion.Root),
		RunE: func(cmd *cobra.Command, args []string) error {
			return Run(cmd, args, func(_, root string) (string, error) { return root, nil })
		},
	}
}

// Run replaces the process with tofu in the root that rootOf gives for the first of args, in the project at projectRoot, with the rest, which follow a --.
func Run(cmd *cobra.Command, args []string, rootOf func(projectRoot, name string) (string, error)) error {
	if cmd.ArgsLenAtDash() != 1 || len(args) < 2 {
		return fmt.Errorf("usage: %s", strings.TrimSuffix(cmd.UseLine(), " [flags]"))
	}
	projectRoot, err := flags.ProjectRoot(cmd)
	if err != nil {
		return err
	}
	name, err := rootOf(projectRoot, args[0])
	if err != nil {
		return err
	}
	ctx := cmd.Context()
	root, err := open(cmd, projectRoot, name, tofu.NeedsCertificate(args[1]))
	if err != nil {
		return err
	}
	return root.Exec(ctx, args[1:]...)
}

// open opens the root, with a Talos certificate when the tofu command needs one.
func open(cmd *cobra.Command, projectRoot, root string, certificate bool) (tofu.Root, error) {
	defer interact.Interruptible(cmd)()
	env, err := tool.For(projectRoot)
	if err != nil {
		return tofu.Root{}, err
	}
	r, err := tofu.Open(cmd.Context(), env, root)
	if err != nil || !certificate {
		return r, err
	}
	return r.WithCertificate(cmd.Context())
}
