// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package repo

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/flags"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/entail"
	"github.com/a-h-i/autark8s/cli/internal/gitrepo"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

func setCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "set [url]",
		Short: "Set the repository the clusters sync from",
		Long: "Sets `repo.url` in `" + project.File + "` to the URL every cluster's Flux reads this repository at, and renders `" + entail.RepoVars + "` from it. " +
			"Without a URL it takes the one of the git remote `origin`, or of the remote the branch follows when there is no `origin`. Flux reads a repository with the cluster's SSH deploy key, so a remote such as `git@host:org/project`, or a github.com one over HTTPS, becomes its `ssh://` URL. Any other remote over HTTPS is not taken: give the repository's `ssh://` URL.\n\n" +
			"For an `ssh://` URL it also fetches the SSH host keys of the Git host, prints their fingerprints and puts them in `repo.known_hosts`: " +
			"GitHub's from its API over HTTPS, any other host's with `ssh-keyscan`, which takes the first answer it gets. Compare those with what the host's admin publishes before you agree. " +
			"Only the lines of this host change.\n\n" +
			"In a terminal it asks before it writes; elsewhere it writes nothing without `--apply`. A cluster that runs already needs its bootstrap again for new host keys: `autark8s cluster bootstrap <cluster> --only flux`.",
		Example: "  autark8s repo set\n  autark8s repo set ssh://git@github.com/example-org/example-project",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := flags.ProjectEnv(cmd)
			if err != nil {
				return err
			}
			var text string
			if len(args) > 0 {
				text = args[0]
			} else if remote, err := gitrepo.Remote(cmd.Context(), env); cmd.Context().Err() != nil {
				return cmd.Context().Err()
			} else if err != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), err)
			} else {
				text = remote.URL.String()
				fmt.Fprintf(cmd.OutOrStdout(), "taking %s from the git remote %s; `autark8s repo set <url>` takes another\n", text, remote.Name)
			}
			value := interact.Arg("url", "the repository's URL, such as ssh://git@github.com/example-org/example-project", &text)
			value.Check = func(answer string) error { _, err := gitrepo.ParseURL(answer); return err }
			session := interact.New(cmd)
			if err := session.Fill([]interact.Value{value}, nil); err != nil {
				return err
			}
			u, err := gitrepo.ParseURL(text)
			if err != nil {
				return err
			}
			return set(cmd, session, env, u)
		},
	}
	interact.AddApply(cmd)
	return cmd
}

func set(cmd *cobra.Command, session *interact.Session, env tool.Env, u gitrepo.URL) error {
	root := env.Root()
	p := model.Open(root)
	settings, err := p.Settings()
	if err != nil {
		return err
	}
	was, err := settings.ReplacedRepo()
	if err != nil {
		return err
	}
	r := project.Repo{URL: u, KnownHosts: was.KnownHosts}
	out := cmd.OutOrStdout()
	var change gitrepo.Change
	if u.SSH {
		keys, err := gitrepo.FetchKeys(cmd.Context(), env, release.GitHub{}, u)
		if err != nil {
			return fmt.Errorf("%w; nothing changed", err)
		}
		if change, err = gitrepo.Update(u, r.KnownHosts, keys); err != nil {
			return fmt.Errorf("repo.%w", err)
		}
		r.KnownHosts = change.Lines
		showKeys(cmd, "host keys of "+u.KnownHostsName()+", "+source(u)+":", keys)
		showKeys(cmd, "keys this takes out of repo.known_hosts:", change.Removed)
		showLeft(cmd, u.KnownHostsName(), change.Left)
	}
	if was.URL == u.String() && !change.Changed() {
		files, err := entail.ForRepo(root, r)
		if err != nil {
			return err
		}
		if len(files.Changes) == 0 {
			fmt.Fprintf(out, "%s has this URL and these keys already\n", project.File)
			return nil
		}
	}
	fmt.Fprintf(out, "would set repo.url to %s\n", u)
	return write(cmd, session, p, root, settings, r)
}
