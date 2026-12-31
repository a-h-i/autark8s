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

// varExtensions are those of the files of variables that Ansible reads. It also reads a file without one.
var varExtensions = []string{"", ".yml", ".yaml", ".json"}

// Held is what the plays of one command use of the project, read once.
type Held struct {
	// Inventory is that of all the project's hosts, or nil when the person gives their own in ANSIBLE_INVENTORY.
	Inventory []byte

	project *model.Project
	root    string
}

// Hold reads what plays on the selected hosts use.
func Hold(env tool.Env, p *model.Project, selected []string) (Held, error) {
	if env.Get("ANSIBLE_INVENTORY") != "" {
		return Held{}, nil
	}
	raw, err := inventory(p, selected)
	if err != nil {
		return Held{}, fmt.Errorf("inventory: %w", err)
	}
	return Held{Inventory: raw, project: p, root: env.Root()}, nil
}

// Watch is called before the dry run. What it returns refuses when the project is no longer what the dry run was made from, and says
// nothing about a person's own inventory.
func (h Held) Watch() (unchanged func() error) {
	if h.project == nil {
		return func() error { return nil }
	}
	before := varFiles(h.root)
	return func() error {
		changed := []error{h.project.Unchanged()}
		now := varFiles(h.root)
		all := maps.Clone(now)
		maps.Copy(all, before)
		for _, file := range slices.Sorted(maps.Keys(all)) {
			if now[file] != before[file] {
				changed = append(changed, fmt.Errorf("%s changed during operation", file))
			}
		}
		if err := errors.Join(changed...); err != nil {
			return fmt.Errorf("%w\nthe dry run did not show this, and nothing was changed: run this again", err)
		}
		return nil
	}
}

// varFiles is a digest of each file of variables that Ansible can read, by its path in the project. It follows links as Ansible does.
func varFiles(root string) map[string]string {
	w := varWalk{root: root, files: map[string]string{}, seen: map[string]bool{}}
	for _, folder := range varFolders {
		rel := filepath.Join("ansible", "inventory", folder)
		if info, err := os.Stat(filepath.Join(root, rel)); err == nil && info.IsDir() {
			w.folder(rel)
		}
	}
	return w.files
}

// varWalk collects the files of variables below a project's root.
type varWalk struct {
	root  string
	files map[string]string
	// seen are the folders read so far, with their links resolved.
	seen map[string]bool
}

// folder adds the files of a folder. One read before, under another name, is noted by where it is.
func (w varWalk) folder(rel string) {
	name := filepath.ToSlash(rel)
	path, err := filepath.EvalSymlinks(filepath.Join(w.root, rel))
	if err != nil {
		w.files[name] = err.Error()
		return
	}
	if w.seen[path] {
		w.files[name] = path
		return
	}
	w.seen[path] = true
	entries, err := os.ReadDir(path)
	if err != nil {
		w.files[name] = err.Error()
		return
	}
	for _, entry := range entries {
		if readAsVars(entry.Name()) {
			w.entry(filepath.Join(rel, entry.Name()))
		}
	}
}

// entry adds a regular file or what is in a folder. Ansible passes over a link to nothing.
func (w varWalk) entry(rel string) {
	path := filepath.Join(w.root, rel)
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return
	case info.IsDir():
		w.folder(rel)
	case info.Mode().IsRegular():
		raw, err := os.ReadFile(path)
		if err != nil {
			w.files[filepath.ToSlash(rel)] = err.Error()
			return
		}
		w.files[filepath.ToSlash(rel)] = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
}

// readAsVars says whether Ansible reads variables from an entry of this name, which is not hidden, a backup or of another extension.
func readAsVars(name string) bool {
	return !strings.HasPrefix(name, ".") && !strings.HasSuffix(name, "~") && slices.Contains(varExtensions, filepath.Ext(name))
}
