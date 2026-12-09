// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"
)

//go:embed starter
var starter embed.FS

// ErrNotStarter says a path is not one of the starter files.
var ErrNotStarter = errors.New("not a starter file")

// starterFile is a file Generate writes: its name in starter/, its path in the project, and whether it is a template.
type starterFile struct {
	source   string
	path     string
	template bool
}

var starterFiles = []starterFile{
	{"mise.toml.tmpl", "mise.toml", true},
	{"ansible/requirements.yml.tmpl", "ansible/requirements.yml", true},
	{"AGENTS.md.tmpl", "AGENTS.md", true},
	{"gitignore", ".gitignore", false},
	{"editorconfig", ".editorconfig", false},
	{"prettierrc.yaml", ".prettierrc.yaml", false},
	{"prettierignore", ".prettierignore", false},
	{"gitleaks.toml", ".gitleaks.toml", false},
	{"talos/oidc.yaml", "talos/oidc.yaml", false},
	{"kubernetes/settings/kustomization.yaml", "kubernetes/settings/kustomization.yaml", false},
	{"kubernetes/settings/dns-vars.yaml", "kubernetes/settings/dns-vars.yaml", false},
	{"kubernetes/settings/azure-dns-vars.yaml", "kubernetes/settings/azure-dns-vars.yaml", false},
	{"kubernetes/settings/operator-oidc-vars.yaml", "kubernetes/settings/operator-oidc-vars.yaml", false},
	{"kubernetes/settings/repo-vars.yaml", "kubernetes/settings/repo-vars.yaml", false},
}

// StarterFiles lists the paths, in the project, of the files Generate writes.
func StarterFiles() []string {
	paths := make([]string, len(starterFiles))
	for i, f := range starterFiles {
		paths[i] = f.path
	}
	return paths
}

// Generate writes the starter file at path, relative to root, for tools. A file already there is
// replaced only when replace returns true. It returns whether it wrote the file.
func Generate(root, path string, tools Tools, replace func() (bool, error)) (bool, error) {
	f, err := findStarter(path)
	if err != nil {
		return false, err
	}
	content, err := f.render(tools)
	if err != nil {
		return false, err
	}
	target := filepath.Join(root, f.path)
	err = writeNew(target, content)
	if !errors.Is(err, ErrExists) {
		return err == nil, err
	}
	if ok, err := replace(); !ok || err != nil {
		return false, err
	}
	return true, os.WriteFile(target, content, 0o644)
}

func findStarter(path string) (starterFile, error) {
	clean := filepath.ToSlash(filepath.Clean(path))
	for _, f := range starterFiles {
		if f.path == clean {
			return f, nil
		}
	}
	return starterFile{}, fmt.Errorf("%s: %w; the starter files are %s", path, ErrNotStarter, strings.Join(StarterFiles(), ", "))
}

func (f starterFile) render(tools Tools) ([]byte, error) {
	raw, err := starter.ReadFile("starter/" + f.source)
	if err != nil || !f.template {
		return raw, err
	}
	tmpl, err := template.New(f.source).Delims("[[", "]]").Parse(string(raw))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = tmpl.Execute(&out, tools)
	return out.Bytes(), err
}
