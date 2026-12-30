// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"fmt"

	"github.com/a-h-i/autark8s/cli/internal/gitrepo"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// Repo is where a project's repository is, and the known_hosts lines its Git host is checked with.
type Repo struct {
	URL        gitrepo.URL
	KnownHosts []string
}

// StatedRepo is repo of the project file as it is written.
type StatedRepo struct {
	URL        string   `yaml:"url"`
	KnownHosts []string `yaml:"known_hosts"`
}

// ReadRepo reads repo of the project file, and fails when it names no repository.
func ReadRepo(root string) (Repo, error) {
	settings, err := openSettings(root)
	if err != nil {
		return Repo{}, err
	}
	return ParseRepo(settings)
}

// ParseRepo reads repo of the settings, and fails when it names no repository.
func ParseRepo(settings *yamledit.Node) (Repo, error) {
	stated, err := ParseStatedRepo(settings)
	if err != nil {
		return Repo{}, err
	}
	if stated.URL == "" {
		return Repo{}, fmt.Errorf("set repo.url in %s, the repository the clusters sync from: `autark8s repo set <url>`", File)
	}
	url, err := gitrepo.ParseURL(stated.URL)
	if err != nil {
		return Repo{}, fmt.Errorf("repo.url in %s: %w", File, err)
	}
	return Repo{url, stated.KnownHosts}, nil
}

// ParseStatedRepo reads repo of the settings without judging its URL.
func ParseStatedRepo(settings *yamledit.Node) (StatedRepo, error) {
	var file struct {
		Repo StatedRepo `yaml:"repo"`
	}
	if err := settings.Decode(&file); err != nil {
		return StatedRepo{}, fmt.Errorf("%s: %w", File, err)
	}
	return file.Repo, nil
}
