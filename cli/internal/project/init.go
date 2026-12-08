// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"
)

//go:embed starter
var starter embed.FS

// starterFiles are the files init writes beside the project file: the name in starter/, and in the project.
var starterFiles = [][2]string{
	{"gitignore", ".gitignore"},
	{"editorconfig", ".editorconfig"},
	{"prettierrc.yaml", ".prettierrc.yaml"},
	{"prettierignore", ".prettierignore"},
	{"gitleaks.toml", ".gitleaks.toml"},
	{"talos/oidc.yaml", "talos/oidc.yaml"},
	{"kubernetes/settings/kustomization.yaml", "kubernetes/settings/kustomization.yaml"},
	{"kubernetes/settings/dns-vars.yaml", "kubernetes/settings/dns-vars.yaml"},
	{"kubernetes/settings/azure-dns-vars.yaml", "kubernetes/settings/azure-dns-vars.yaml"},
	{"kubernetes/settings/operator-oidc-vars.yaml", "kubernetes/settings/operator-oidc-vars.yaml"},
	{"kubernetes/settings/repo-vars.yaml", "kubernetes/settings/repo-vars.yaml"},
}

// Tools says where a project's autark8s tools come from: Release is a release's tag, Folder a folder
// that holds the tree, relative to the project.
type Tools struct {
	Release string
	Folder  string
}

// Collection is where the host collection's tarball is: a release's asset, or dist/ beside the tools' folder.
func (t Tools) Collection() string {
	if t.Folder != "" {
		return filepath.ToSlash(filepath.Join(t.Folder, "..", "dist", "autark8s-host-0.0.0.tar.gz"))
	}
	return "https://github.com/a-h-i/autark8s/releases/download/" + t.Release + "/autark8s-host-" + strings.TrimPrefix(t.Release, "v") + ".tar.gz"
}

// Docs is the website's documentation for the tools' version: a release's minor, or latest for a folder.
func (t Tools) Docs() string {
	if t.Folder != "" {
		return "https://autark8s.org/docs/latest"
	}
	parts := strings.SplitN(strings.TrimPrefix(t.Release, "v"), ".", 3)
	if len(parts) < 2 {
		return "https://autark8s.org/docs/latest"
	}
	return "https://autark8s.org/docs/v" + parts[0] + "." + parts[1]
}

// ParseTools reads the --tools value: a path is a folder, anything else a release.
func ParseTools(value string) (Tools, error) {
	switch {
	case value == "":
		return Tools{}, errors.New("no release of the autark8s tools to pin: pass --tools <release tag | folder>")
	case strings.ContainsAny(value, "/.") && !strings.HasPrefix(value, "v"), strings.HasPrefix(value, "./"), strings.HasPrefix(value, "../"):
		return Tools{Folder: filepath.ToSlash(filepath.Clean(value))}, nil
	}
	return Tools{Release: value}, nil
}

// Init makes dir a project: a git repository if it is not in one, the project file, mise.toml with
// the tools, the coding agents' instructions, the ignore and format files, the API servers' sign-in file, the Ansible collections and the
// settings every cluster shares. It returns what it created; a file already there is
// kept, except the project file, which makes it fail with ErrExists.
func Init(dir string, tools Tools) ([]string, error) {
	if err := writeNew(filepath.Join(dir, File), settings); err != nil {
		return nil, err
	}
	created := []string{File}
	keep := func(name string, content []byte) error {
		err := writeNew(filepath.Join(dir, name), content)
		if errors.Is(err, ErrExists) {
			return nil
		}
		if err == nil {
			created = append(created, name)
		}
		return err
	}
	for _, name := range []string{"mise.toml", "ansible/requirements.yml", "AGENTS.md"} {
		tmpl, err := template.New(filepath.Base(name)+".tmpl").Delims("[[", "]]").ParseFS(starter, "starter/"+name+".tmpl")
		if err != nil {
			return created, err
		}
		var out bytes.Buffer
		if err := tmpl.Execute(&out, tools); err != nil {
			return created, err
		}
		if err := keep(name, out.Bytes()); err != nil {
			return created, err
		}
	}
	for _, f := range starterFiles {
		raw, err := starter.ReadFile("starter/" + f[0])
		if err != nil {
			return created, err
		}
		if err := keep(f[1], raw); err != nil {
			return created, err
		}
	}
	made, err := gitInit(dir)
	if made {
		created = append(created, ".git/")
	}
	return created, err
}

// gitInit makes dir a git repository unless it is already inside one.
func gitInit(dir string) (bool, error) {
	if exec.Command("git", "-C", dir, "rev-parse", "--is-inside-work-tree").Run() == nil {
		return false, nil
	}
	if out, err := exec.Command("git", "init", "--quiet", dir).CombinedOutput(); err != nil {
		return false, fmt.Errorf("git init %s: %w: %s", dir, err, bytes.TrimSpace(out))
	}
	return true, nil
}
