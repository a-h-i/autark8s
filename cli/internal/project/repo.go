// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"fmt"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/gitrepo"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// Repo is where a project's repository is, and the known_hosts lines its Git host is checked with.
type Repo struct {
	URL        gitrepo.URL
	KnownHosts []string
}

// ReadRepo reads repo of the project file, and fails when it names no repository.
func ReadRepo(root string) (Repo, error) {
	s, err := ReadSettings(root)
	if err != nil {
		return Repo{}, err
	}
	if s.Repo.URL == "" {
		return Repo{}, fmt.Errorf("set repo.url in %s, the repository the clusters sync from: `autark8s repo set <url>`", File)
	}
	url, err := gitrepo.ParseURL(s.Repo.URL)
	if err != nil {
		return Repo{}, fmt.Errorf("repo.url in %s: %w", File, err)
	}
	return Repo{url, s.Repo.KnownHosts}, nil
}

// SetRepo writes r to repo of the project file. The comments on known_hosts lines that stay are kept.
func SetRepo(root string, r Repo) error {
	return editProject(root, func(file *yaml.Node) error {
		if err := setIn(file, []string{"repo", "url"}, r.URL.String()); err != nil {
			return err
		}
		repo := yamledit.Get(file, "repo")
		if len(r.KnownHosts) == 0 && yamledit.Get(repo, "known_hosts") == nil {
			return nil
		}
		list, err := yamledit.EnsureSeq(repo, "known_hosts")
		if err != nil {
			return fmt.Errorf("repo.%w", err)
		}
		was := map[string]*yaml.Node{}
		for _, n := range list.Content {
			was[n.Value] = n
		}
		list.Content, list.Style = nil, 0
		for _, line := range r.KnownHosts {
			n := was[line]
			if n == nil {
				n = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: line}
			}
			list.Content = append(list.Content, n)
		}
		return nil
	})
}
