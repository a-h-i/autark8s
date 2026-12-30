// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"path/filepath"
	"strings"
	"testing"
)

// reading is the files with the one at path read, and then changed to each text.
func reading(t *testing.T, path string, texts ...string) *Files {
	t.Helper()
	f := NewFiles()
	if _, err := f.Text(path); err != nil {
		t.Fatal(err)
	}
	for _, text := range texts {
		f.Put(path, []byte(text))
	}
	return f
}

func TestFilesThatJoinKeepTheOneChangeOfAFileAndRefuseTwo(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "a", "was")
	path := filepath.Join(root, "a")
	for name, c := range map[string]struct{ ours, theirs []string }{
		"changed in ours":   {[]string{"is"}, nil},
		"changed in theirs": {nil, []string{"is"}},
		"changed alike":     {[]string{"is"}, []string{"is"}},
	} {
		f := reading(t, path, c.ours...)
		if err := f.Join(reading(t, path, c.theirs...)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if text, err := f.Text(path); err != nil || string(text) != "is" || len(f.Changes().Changed) != 1 {
			t.Errorf("%s: %q, %v, changes %+v", name, text, err, f.Changes())
		}
	}
	if err := reading(t, path, "one").Join(reading(t, path, "two")); err == nil || !strings.Contains(err.Error(), path+" would get two different texts") {
		t.Errorf("two changes: %v", err)
	}
	f := reading(t, path, "is")
	writeFile(t, root, "a", "mine")
	if err := f.Join(reading(t, path)); err == nil || !strings.Contains(err.Error(), path+" changed during operation") {
		t.Errorf("a change between the reads: %v", err)
	}
}
