// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ansible

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/model"
)

func TestAnyChangeInTheFoldersOfVariablesIsRefused(t *testing.T) {
	const all = "ansible/inventory/group_vars/all"
	inAll := func(name string) func(string) error {
		return func(root string) error { return os.WriteFile(filepath.Join(root, all, name), []byte("x: 2\n"), 0o600) }
	}
	for name, c := range map[string]struct {
		edit func(root string) error
		says string
	}{
		"a note":                {inAll("notes.txt"), all + "/notes.txt changed"},
		"an editor's swap file": {inAll(".mine.yml.swp"), all + "/.mine.yml.swp changed"},
		"a file for a pipe": {func(root string) error {
			return errors.Join(os.Remove(filepath.Join(root, all, "pipe")), inAll("pipe")(root))
		}, all + "/pipe changed"},
		"a link to the same text elsewhere": {func(root string) error {
			link := filepath.Join(root, all, "one.yml")
			return errors.Join(os.Remove(link), os.Symlink(filepath.Join(root, "shared", "b.yaml"), link))
		}, all + "/one.yml changed"},
		"a file behind a link": {func(root string) error {
			return os.WriteFile(filepath.Join(root, "shared", "a.yaml"), []byte("x: 2\n"), 0o600)
		}, all + "/linked/a.yaml changed"},
		"a second link that goes": {func(root string) error { return os.Remove(filepath.Join(root, all, "linked2")) }, all + "/linked2 changed"},
		"nothing":                 {func(string) error { return nil }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			write(t, filepath.Join(root, all, "notes.txt"), "x: 1\n", 0o600)
			write(t, filepath.Join(root, "shared", "a.yaml"), "x: 1\n", 0o600)
			write(t, filepath.Join(root, "shared", "b.yaml"), "x: 1\n", 0o600)
			for link, target := range map[string]string{"one.yml": "shared/a.yaml", "linked": "shared", "linked2": "shared", "loop": all, "gone": "nowhere"} {
				if err := os.Symlink(filepath.Join(root, target), filepath.Join(root, all, link)); err != nil {
					t.Fatal(err)
				}
			}
			if err := syscall.Mkfifo(filepath.Join(root, all, "pipe"), 0o600); err != nil {
				t.Fatal(err)
			}
			unchanged := Held{project: model.Open(root), root: root}.Watch()
			if err := c.edit(root); err != nil {
				t.Fatal(err)
			}
			err := unchanged()
			if c.says == "" && err != nil || c.says != "" && (err == nil || !strings.HasPrefix(err.Error(), c.says)) {
				t.Errorf("got %v, want %q", err, c.says)
			}
		})
	}
}
