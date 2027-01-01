// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package repo holds the repo command and its subcommands, one per file.
package repo

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/report"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/gitrepo"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// Command returns the repo command.
func Command() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "repo",
		Short: "Say where the project's repository is, and which SSH host keys its Git host has",
	}
	cmd.AddCommand(setCommand(), hostKeysCommand())
	return cmd
}

// source says where the keys of the repository's host come from.
func source(u gitrepo.URL) string {
	if u.IsGitHub() {
		return "from GitHub's API"
	}
	return "as the host answered just now; compare them with what its admin publishes"
}

// showKeys prints each key with its fingerprint, under a title.
func showKeys(cmd *cobra.Command, title string, keys []gitrepo.Key) {
	if len(keys) == 0 {
		return
	}
	fmt.Fprintln(cmd.OutOrStdout(), title)
	for _, k := range keys {
		fmt.Fprintf(cmd.OutOrStdout(), "    %s\n", k)
	}
}

// showLeft names the lines that stay and hold a key the host did not answer with.
func showLeft(cmd *cobra.Command, name string, left []gitrepo.KnownHost) {
	if len(left) == 0 {
		return
	}
	fmt.Fprintf(cmd.OutOrStdout(), "these lines of repo.known_hosts stay as they are, and hold a key %s did not answer with:\n", name)
	for _, l := range left {
		fmt.Fprintf(cmd.OutOrStdout(), "    %s\n", l)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Flux takes the first key of each type that matches a host, so such a line can make it trust that key for %s and refuse the host's own. "+
		"Take the line out of `%s` yourself when %s no longer has its key\n", name, project.File, name)
}

// write makes repo of the project file r, with the settings file rendered from it, once the person agrees.
func write(cmd *cobra.Command, session *interact.Session, p *model.Project, root string, settings *model.Settings, r project.Repo) error {
	files, err := entail.ForRepo(root, r)
	if err != nil {
		return err
	}
	if err := settings.SetRepo(r); err != nil {
		return err
	}
	if err := files.Check(filepath.Join(root, project.File)); err != nil {
		return err
	}
	env, err := tool.For(root)
	if err != nil {
		return err
	}
	report.Elsewhere(cmd.ErrOrStderr(), p)
	yes, err := session.Confirm("write this to "+project.File+"?", "nothing changed")
	if err != nil || !yes {
		return err
	}
	if err := settings.Save(); err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "changed %s\n", project.File)
	return report.Save(cmd.Context(), cmd.OutOrStdout(), env, files)
}
