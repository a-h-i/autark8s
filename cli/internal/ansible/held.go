// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ansible

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// varFolders are the folders of variables that Ansible reads by itself, below ansible/inventory.
var varFolders = []string{"group_vars", "host_vars"}

// Held is what the plays of one command use of the project, read once.
type Held struct {
	// Inventory is that of all the project's hosts, or nil when the person gives their own in ANSIBLE_INVENTORY.
	Inventory []byte

	project *model.Project
	root    string
	vars    map[string]string
}

// Hold reads what plays on the selected hosts use.
func Hold(env tool.Env, p *model.Project, selected []string) (Held, error) {
	if env.Get("ANSIBLE_INVENTORY") != "" {
		return Held{}, nil
	}
	h := Held{project: p, root: env.Root(), vars: varFiles(env.Root())}
	var err error
	if h.Inventory, err = inventory(p, selected); err != nil {
		return Held{}, fmt.Errorf("inventory: %w", err)
	}
	return h, nil
}

// Unchanged refuses when the project is no longer what the dry run was made from. It says nothing about a person's own inventory.
func (h Held) Unchanged() error {
	if h.project == nil {
		return nil
	}
	changed := []error{h.project.Unchanged()}
	now := varFiles(h.root)
	all := maps.Clone(now)
	maps.Copy(all, h.vars)
	for _, file := range slices.Sorted(maps.Keys(all)) {
		if now[file] != h.vars[file] {
			changed = append(changed, fmt.Errorf("%s changed during operation", file))
		}
	}
	if err := errors.Join(changed...); err != nil {
		return fmt.Errorf("%w\nthe dry run did not show this, and nothing was changed: run this again", err)
	}
	return nil
}

// varFiles is a digest of each file in the folders of variables, by its path in the project, but for those Ansible passes over.
// One that can't be read has the reason in its place.
func varFiles(root string) map[string]string {
	files := map[string]string{}
	var add func(rel string)
	add = func(rel string) {
		path := filepath.Join(root, rel)
		if entries, err := os.ReadDir(path); err == nil {
			for _, entry := range entries {
				if name := entry.Name(); !strings.HasPrefix(name, ".") && !strings.HasSuffix(name, "~") {
					add(filepath.Join(rel, name))
				}
			}
			return
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			files[filepath.ToSlash(rel)] = err.Error()
			return
		}
		files[filepath.ToSlash(rel)] = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	for _, folder := range varFolders {
		rel := filepath.Join("ansible", "inventory", folder)
		if _, err := os.Lstat(filepath.Join(root, rel)); !errors.Is(err, os.ErrNotExist) {
			add(rel)
		}
	}
	return files
}
