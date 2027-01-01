// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package repo

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/gitrepo"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

func hostKeysCommand() *cobra.Command {
	var check bool
	cmd := &cobra.Command{
		Use:   "host-keys",
		Short: "Compare the Git host's SSH host keys with the project's, and renew them",
		Long: "Fetches the SSH host keys of the host in `repo.url` again, as `autark8s repo set` does, and shows which differ from `repo.known_hosts` in `" + project.File + "`. " +
			"Only the lines of this host change; those for other hosts, patterns and lines with a marker stay. A pattern that stays and holds a key the host did not answer with is named: Flux can go on trusting that key for the host.\n\n" +
			"A repository on github.com with no key of it in `repo.known_hosts` is compared with the keys this release ships, which the bootstrap then uses.\n\n" +
			"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. A key that changed without its host's admin saying so can be someone else answering: ask before you take it. " +
			"A cluster that runs already gets the new keys from `autark8s cluster bootstrap <cluster> --only flux`.",
		Example: "  autark8s repo host-keys\n  autark8s repo host-keys --check",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			root, err := flags.ProjectRoot(cmd)
			if err != nil {
				return err
			}
			return hostKeys(cmd, root, check)
		},
	}
	interact.AddApply(cmd)
	cmd.Flags().BoolVar(&check, "check", false, "only compare the keys, and exit 1 when they differ")
	cmd.MarkFlagsMutuallyExclusive("check", "apply")
	return cmd
}

func hostKeys(cmd *cobra.Command, root string, check bool) error {
	p := model.Open(root)
	settings, err := p.Settings()
	if err != nil {
		return err
	}
	r, err := settings.Repo()
	if err != nil {
		return err
	}
	if !r.URL.SSH {
		fmt.Fprintf(cmd.OutOrStdout(), "%s is read over HTTPS, which uses no SSH host key\n", r.URL)
		return nil
	}
	// With no key at all, the keys of another host are all new.
	lines, err := gitrepo.FluxLines(r.URL, r.KnownHosts)
	if errors.Is(err, gitrepo.ErrNoKeys) {
		lines = r.KnownHosts
	} else if err != nil {
		return fmt.Errorf("repo.%w", err)
	}
	env, err := tool.For(root)
	if err != nil {
		return err
	}
	keys, err := gitrepo.FetchKeys(cmd.Context(), env, release.GitHub{}, r.URL)
	if err != nil {
		return err
	}
	change, err := gitrepo.Update(r.URL, lines, keys)
	if err != nil {
		return fmt.Errorf("repo.%w", err)
	}
	name := r.URL.KnownHostsName()
	if !change.Changed() {
		fmt.Fprintf(cmd.OutOrStdout(), "the host keys of %s are current\n", name)
		showLeft(cmd, name, change.Left)
		return nil
	}
	showKeys(cmd, "new keys of "+name+", "+source(r.URL)+":", change.Added)
	showKeys(cmd, "keys "+name+" no longer has:", change.Removed)
	showLeft(cmd, name, change.Left)
	if check {
		return fmt.Errorf("the host keys of %s differ: `autark8s repo host-keys` renews them", name)
	}
	r.KnownHosts = change.Lines
	return write(cmd, interact.New(cmd), p, root, settings, r)
}
