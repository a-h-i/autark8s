// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"bytes"
	"embed"
	"errors"
	"path/filepath"
	"regexp"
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

var miseStarter = starterFile{"mise.toml.tmpl", "mise.toml", true}

var starterFiles = []starterFile{
	miseStarter,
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

// write writes the starter file in root, for tools, and keeps a file already there. It returns whether it wrote it.
func (f starterFile) write(root string, tools Tools) (bool, error) {
	content, err := f.render(tools)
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

// MiseFile returns the mise.toml Init writes for tools, which holds the pins of the tools the CLI runs.
func MiseFile(tools Tools) ([]byte, error) { return miseStarter.render(tools) }

// commentedAction is a template action behind a #, which keeps mise.toml.tmpl a TOML file Renovate reads.
var commentedAction = regexp.MustCompile(`(?m)^#\[\[`)

func (f starterFile) render(tools Tools) ([]byte, error) {
	raw, err := starter.ReadFile("starter/" + f.source)
	if err != nil || !f.template {
		return raw, err
	}
	tmpl, err := template.New(f.source).Delims("[[", "]]").Parse(commentedAction.ReplaceAllString(string(raw), "[["))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = tmpl.Execute(&out, tools)
	return out.Bytes(), err
}
