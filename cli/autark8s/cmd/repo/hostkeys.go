// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package repo

import (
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
			"The list then holds exactly the keys of this host: every other line goes, such as one for another host, a pattern, a line with a marker such as `@cert-authority` or an entry that is only a `#` comment, and is listed before the question.\n\n" +
			"A repository on github.com with nothing in `repo.known_hosts` is compared with the keys this release ships, which the bootstrap then uses.\n\n" +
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
	cmd.Flags().BoolVar(&check, "check", false, "only compare, and exit 1 when the list is not exactly the host's keys")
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
	lines := r.KnownHosts
	if len(lines) == 0 && r.URL.IsGitHub() {
		lines = gitrepo.GitHubLines()
	}
	env, err := tool.For(root)
	if err != nil {
		return err
	}
	keys, err := gitrepo.FetchKeys(cmd.Context(), env, release.GitHub{}, r.URL)
	if err != nil {
		return err
	}
	change := gitrepo.Update(r.URL, lines, keys)
	name := r.URL.KnownHostsName()
	if !change.Changed() {
		fmt.Fprintf(cmd.OutOrStdout(), "the host keys of %s are current\n", name)
		return nil
	}
	show(cmd, "new keys of "+name+", "+source(r.URL)+":", change.Added)
	show(cmd, "lines that go:", change.Removed)
	if check {
		return fmt.Errorf("repo.known_hosts is not exactly the host keys of %s: `autark8s repo host-keys` renews it", name)
	}
	r.KnownHosts = change.Lines
	return write(cmd, interact.New(cmd), p, root, settings, r)
}
