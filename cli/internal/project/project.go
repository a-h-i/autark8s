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

	"gopkg.in/yaml.v3"
)

// File is the name of the file that marks a project's root.
const File = "autark8s.yaml"

//go:embed autark8s.yaml
var settings []byte

// ErrExists says the file a command would write is already there.
var ErrExists = errors.New("already exists")

// ErrNotFound says no folder from the start upwards holds the project file.
var ErrNotFound = errors.New("not inside an autark8s project")

// Settings is what a command reads from the project file.
type Settings struct {
	Admins map[string]struct {
		SSHKey string `yaml:"ssh_key"`
		AgeKey string `yaml:"age_key"`
	} `yaml:"admins"`
	Clusters map[string]struct {
		AgeKey string `yaml:"age_key"`
	} `yaml:"clusters"`
	State StateSettings `yaml:"state"`
	Repo  struct {
		URL        string   `yaml:"url"`
		KnownHosts []string `yaml:"known_hosts"`
	} `yaml:"repo"`
	Observability struct {
		BaseRemoteURL string `yaml:"base_remote_url"`
	} `yaml:"observability"`
	Trust struct {
		// Roots is any YAML value, so a value of the wrong type fails only the commands that read it.
		Roots any `yaml:"roots"`
	} `yaml:"trust"`
	// Certificates is any YAML value, so a malformed section fails only commands that read it.
	Certificates any `yaml:"certificates"`
	DNS          DNS `yaml:"dns"`
}

// ReadSettings reads the project file of the project at root.
func ReadSettings(root string) (Settings, error) {
	var s Settings
	raw, err := os.ReadFile(filepath.Join(root, File))
	if err != nil {
		return s, err
	}
	if err := yaml.Unmarshal(raw, &s); err != nil {
		return s, fmt.Errorf("%s: %w", filepath.Join(root, File), err)
	}
	return s, nil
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
