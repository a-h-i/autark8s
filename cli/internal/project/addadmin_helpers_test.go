// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// setValue sets the value at the path of mappings in the project file, making the mappings it lacks.
func setValue(root string, path []string, value string) error {
	name := filepath.Join(root, File)
	raw, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	file, err := yamledit.Parse(raw)
	if err != nil {
		return err
	}
	file.Docs()[0].Set(value, path...)
	text, err := file.Bytes()
	if err != nil {
		return err
	}
	return os.WriteFile(name, text, 0o644)
}

// readKeys reads the keys of the project file.
func readKeys(t *testing.T, root string) Keys {
	t.Helper()
	settings, err := ReadSettings(root)
	if err != nil {
		t.Fatal(err)
	}
	return settings.Keys
}
