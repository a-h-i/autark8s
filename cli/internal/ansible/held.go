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
}

// Hold reads what plays on the selected hosts use; writesPeers says the play writes the addresses of their API peers to them.
func Hold(env tool.Env, p *model.Project, selected []string, writesPeers bool) (Held, error) {
	if env.Get("ANSIBLE_INVENTORY") != "" {
		return Held{}, nil
	}
	raw, err := inventory(p, selected, writesPeers)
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
	before := varEntries(h.root)
	return func() error {
		changed := []error{h.project.Unchanged()}
		now := varEntries(h.root)
		all := maps.Clone(now)
		maps.Copy(all, before)
		for _, entry := range slices.Sorted(maps.Keys(all)) {
			if now[entry] != before[entry] {
				changed = append(changed, fmt.Errorf("%s changed during operation", entry))
			}
		}
		if err := errors.Join(changed...); err != nil {
			return fmt.Errorf("%w\nthe dry run did not show this, and nothing was changed: run this again", err)
		}
		return nil
	}
}

// varEntries describes the folders of variables and everything in them, by its path in the project. It leaves out no name, as which
// file Ansible loads can follow from any entry beside it.
func varEntries(root string) map[string]string {
	w := varWalk{root: root, entries: map[string]string{}, seen: map[string]bool{}}
	for _, folder := range varFolders {
		rel := filepath.Join("ansible", "inventory", folder)
		if _, err := os.Lstat(filepath.Join(root, rel)); !errors.Is(err, os.ErrNotExist) {
			w.add(rel)
		}
	}
	return w.entries
}

// varWalk collects the entries below a project's root, through links.
type varWalk struct {
	root    string
	entries map[string]string
	// seen are the folders walked so far, with their links resolved.
	seen map[string]bool
}

// add describes an entry, and what is in it when it is a folder.
func (w varWalk) add(rel string) {
	path := filepath.Join(w.root, rel)
	var link string
	if target, err := os.Readlink(path); err == nil {
		link = "link to " + target + ", "
	}
	what, err := w.describe(rel, path)
	if err != nil {
		what = err.Error()
	}
	w.entries[filepath.ToSlash(rel)] = link + what
}

// describe gives the kind of an entry, with a digest of a regular file. It opens nothing else but folders, each once.
func (w varWalk) describe(rel, path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.Mode().IsRegular() {
		raw, err := os.ReadFile(path)
		return fmt.Sprintf("file %x", sha256.Sum256(raw)), err
	}
	if !info.IsDir() {
		return info.Mode().Type().String(), nil
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if w.seen[resolved] {
		return "folder walked before, " + resolved, nil
	}
	w.seen[resolved] = true
	entries, err := os.ReadDir(path)
	for _, entry := range entries {
		w.add(filepath.Join(rel, entry.Name()))
	}
	return "folder", err
}
