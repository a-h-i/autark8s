// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package project is what the commands do to a project's own files: it finds the project a path is in,
// creates it, and adds its hosts, clusters, vSwitches, components, admins and repository. It reads a host's
// hardware over SSH into its host file, renders .sops.yaml and re-encrypts the secrets, and keeps the hosts'
// LUKS passphrases and the telemetry URL.
package project

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// File is the name of the file that marks a project's root.
const File = "autark8s.yaml"

//go:embed autark8s.yaml
var settings []byte

// ErrExists says the file a command would write is already there.
var ErrExists = errors.New("already exists")

// ErrNotFound says no folder from the start upwards holds the project file.
var ErrNotFound = errors.New("not inside an autark8s project")

// Keys are the admins' and the clusters' keys in the project file.
type Keys struct {
	Admins   map[string]AdminEntry   `yaml:"admins"`
	Clusters map[string]ClusterEntry `yaml:"clusters"`
}

// AdminEntry is an admin's keys, each empty when the admin has none.
type AdminEntry struct {
	SSHKey string `yaml:"ssh_key"`
	AgeKey string `yaml:"age_key"`
}

// ClusterEntry is what the project file has of a cluster.
type ClusterEntry struct {
	AgeKey string `yaml:"age_key"`
}

// ParseKeys reads the keys in the settings, the value of the project file.
func ParseKeys(settings *yamledit.Node) (Keys, error) {
	var keys Keys
	if err := settings.Decode(&keys); err != nil {
		return Keys{}, fmt.Errorf("%s: %w", File, err)
	}
	return keys, nil
}

// ParseAdminKeys is ParseKeys for the admins alone, whatever the settings have under clusters.
func ParseAdminKeys(settings *yamledit.Node) (Keys, error) {
	var file struct {
		Admins map[string]AdminEntry `yaml:"admins"`
	}
	if err := settings.Decode(&file); err != nil {
		return Keys{}, fmt.Errorf("%s: %w", File, err)
	}
	return Keys{Admins: file.Admins}, nil
}

// Settings is what a command reads from the project file.
type Settings struct {
	Keys  `yaml:",inline"`
	State StateSettings `yaml:"-"`
	DNS   DNS           `yaml:"dns"`
}

// ReadSettings reads the project file of the project at root.
func ReadSettings(root string) (Settings, error) {
	raw, err := os.ReadFile(filepath.Join(root, File))
	if err != nil {
		return Settings{}, err
	}
	return parseSettings(root, raw)
}

// parseSettings reads the text of the project file of the project at root.
func parseSettings(root string, raw []byte) (Settings, error) {
	settings, err := settingsIn(root, raw)
	if err != nil {
		return Settings{}, err
	}
	var s Settings
	err = settings.Decode(&s)
	if err == nil {
		s.State, err = parseState(settings)
	}
	if err != nil {
		return Settings{}, fmt.Errorf("%s: %w", filepath.Join(root, File), err)
	}
	return s, nil
}

// openSettings is the value of the project file of the project at root.
func openSettings(root string) (*yamledit.Node, error) {
	raw, err := os.ReadFile(filepath.Join(root, File))
	if err != nil {
		return nil, err
	}
	return settingsIn(root, raw)
}

// settingsIn is the value of raw, the text of the project file of the project at root.
func settingsIn(root string, raw []byte) (*yamledit.Node, error) {
	file, err := yamledit.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(root, File), err)
	}
	return file.Docs()[0], nil
}

// Root returns the nearest folder, from start upwards, that holds the project file.
func Root(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		if info, err := os.Stat(filepath.Join(dir, File)); err == nil && info.Mode().IsRegular() {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("%s: %w", start, ErrNotFound)
		}
		dir = parent
	}
}
