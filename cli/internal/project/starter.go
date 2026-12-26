// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"bytes"
	"embed"
	"errors"
	"path/filepath"
	"text/template"
)

//go:embed all:starter
var starter embed.FS

// starterFile is a file Init writes: its name in starter/, its path in the project, and whether it is a template.
type starterFile struct {
	source   string
	path     string
	template bool
}

// PinsPath is the project's file of the tools the CLI runs, which mise.toml includes.
const PinsPath = ".mise/autark8s.toml"

// CompletionPath is the project's file that has mise load the CLI's shell completion.
const CompletionPath = ".mise/conf.d/autark8s-completion.toml"

var starterFiles = []starterFile{
	{"mise.toml.tmpl", "mise.toml", true},
	{"mise/autark8s.toml", PinsPath, false},
	{"mise/conf.d/autark8s-completion.toml", CompletionPath, false},
	{"ansible/requirements.yml.tmpl", "ansible/requirements.yml", true},
	{"AGENTS.md.tmpl", "AGENTS.md", true},
	{"gitignore", ".gitignore", false},
	{"editorconfig", ".editorconfig", false},
	{"prettierrc.yaml", ".prettierrc.yaml", false},
	{"prettierignore", ".prettierignore", false},
	{"gitleaks.toml", ".gitleaks.toml", false},
	{"talos/oidc.yaml", "talos/oidc.yaml", false},
	{"kubernetes/settings/kustomization.yaml", "kubernetes/settings/kustomization.yaml", false},
	{"kubernetes/settings/operator-oidc-vars.yaml", "kubernetes/settings/operator-oidc-vars.yaml", false},
}

// write writes the starter file in root, for the platform, and keeps a file already there. It returns whether it wrote it.
func (f starterFile) write(root string, platform Platform) (bool, error) {
	content, err := f.render(platform)
	if err != nil {
		return false, err
	}
	return writeIfAbsent(filepath.Join(root, f.path), content)
}

func writeIfAbsent(path string, content []byte) (bool, error) {
	err := writeNew(path, content)
	if errors.Is(err, ErrExists) {
		return false, nil
	}
	return err == nil, err
}

// Pins returns the file of the tools the CLI runs, at this release's versions.
func Pins() ([]byte, error) { return starter.ReadFile("starter/mise/autark8s.toml") }

// Completion returns the file that has mise load the CLI's shell completion.
func Completion() ([]byte, error) {
	return starter.ReadFile("starter/mise/conf.d/autark8s-completion.toml")
}

// Requirements returns a new project's ansible/requirements.yml, for an unnamed release of the platform.
func Requirements() ([]byte, error) {
	return starterFile{source: "ansible/requirements.yml.tmpl", template: true}.render(Platform{})
}

func (f starterFile) render(platform Platform) ([]byte, error) {
	raw, err := starter.ReadFile("starter/" + f.source)
	if err != nil || !f.template {
		return raw, err
	}
	tmpl, err := template.New(f.source).Delims("[[", "]]").Parse(string(raw))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = tmpl.Execute(&out, platform)
	return out.Bytes(), err
}
