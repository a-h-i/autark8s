// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/textfile"
)

// IgnoreSnapshots makes the project's .gitignore name etcd snapshots, where a new project's does, or at its end when a person
// changed that place. Every other line stays.
type IgnoreSnapshots struct{}

const (
	snapshotRules = "# etcd snapshots: all but a cluster's Secrets can be read in a plain one\n*.snap\n*.snap.zst.age\n"
	talosRulesEnd = "_out/\n\n"
	afterSnapshot = "# Kubernetes client configs\n"
)

// Apply adds the rules and returns .gitignore, or nothing when it has them or there is no such file.
func (IgnoreSnapshots) Apply(env Env) ([]string, error) {
	const file = ".gitignore"
	path := filepath.Join(env.Root, file)
	raw, err := textfile.Read(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	text := string(raw)
	lines := strings.Split(text, "\n")
	if slices.Contains(lines, "*.snap") && slices.Contains(lines, "*.snap.zst.age") {
		return nil, nil
	}
	place := talosRulesEnd + afterSnapshot
	if strings.Contains(text, place) {
		text = strings.Replace(text, place, talosRulesEnd+snapshotRules+"\n"+afterSnapshot, 1)
	} else {
		text = strings.TrimRight(text, "\n") + "\n\n" + snapshotRules
	}
	return []string{file}, os.WriteFile(path, []byte(text), 0o644)
}
