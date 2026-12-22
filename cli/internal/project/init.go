// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/release"
)

// Tools says where a project's autark8s tools come from: Release is a release's tag, Folder a folder
// that holds the tree, relative to the project.
type Tools struct {
	Release string
	Folder  string
}

// Collection is where the host collection's tarball is: a release's asset, or dist/ in the checkout.
func (t Tools) Collection() string {
	if t.Folder != "" {
		return filepath.ToSlash(filepath.Join(t.Folder, "dist", "autark8s-host-0.0.0.tar.gz"))
	}
	return release.CollectionURL(t.Release)
}

// FolderText is Folder as the content of a quoted TOML string.
func (t Tools) FolderText() string {
	quoted := strconv.Quote(t.Folder)
	return quoted[1 : len(quoted)-1]
}

// Repository is the platform's repository, for the starter files that name it.
func (Tools) Repository() string { return release.Repository }

// Docs is the website's documentation for the tools' version: a release's minor, or latest for a folder.
func (t Tools) Docs() string {
	if t.Folder != "" {
		return release.DocsURL("")
	}
	return release.DocsURL(t.Release)
}

// Checkout resolves both inputs from the invocation directory before writing the project.
func Checkout(dir, root string) (Tools, error) {
	if root == "" {
		return Tools{}, errors.New("development init requires --checkout <repository root>")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return Tools{}, err
	}
	dest, err := filepath.Abs(dir)
	if err != nil {
		return Tools{}, err
	}
	for _, name := range []string{"ansible/ansible_collections/autark8s/host/galaxy.yml", "kubernetes/cluster/kustomization.yaml"} {
		info, err := os.Stat(filepath.Join(root, name))
		if err != nil {
			return Tools{}, fmt.Errorf("--checkout: %w", err)
		}
		if !info.Mode().IsRegular() {
			return Tools{}, fmt.Errorf("--checkout: expected a file at %s", name)
		}
	}
	rel, err := filepath.Rel(dest, root)
	if err != nil {
		return Tools{}, err
	}
	return Tools{Folder: filepath.ToSlash(rel)}, nil
}

// Init makes dir a project: a git repository if it is not in one, the project file, and every starter
// file. It returns what it created; a starter file already there is kept, and the
// project file already there makes it fail with ErrExists.
func Init(dir string, tools Tools) ([]string, error) {
	if err := writeNew(filepath.Join(dir, File), settings); err != nil {
		return nil, err
	}
	created := []string{File}
	for _, f := range starterFiles {
		wrote, err := f.write(dir, tools)
		if err != nil {
			return created, err
		}
		if wrote {
			created = append(created, f.path)
		}
	}
	err := fs.WalkDir(starter, "starter/dashboards", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return walkErr
		}
		path := strings.TrimPrefix(name, "starter/")
		content, err := starter.ReadFile(name)
		if err != nil {
			return err
		}
		wrote, err := writeIfAbsent(filepath.Join(dir, path), content)
		if err != nil {
			return err
		}
		if wrote {
			created = append(created, path)
		}
		return nil
	})
	if err != nil {
		return created, err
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
