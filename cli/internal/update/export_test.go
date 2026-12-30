// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
)

// RaiseTexts raises texts, by their path in a project, as the update does but without git, and says on out what it leaves; root is an empty folder.
func RaiseTexts(out io.Writer, root string, texts map[string]string) (map[string]string, error) {
	write := func(rel, text string) error {
		file := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		return os.WriteFile(file, []byte(text), 0o644)
	}
	for rel, text := range texts {
		if err := write(rel, text); err != nil {
			return nil, err
		}
	}
	pins, err := starterPins(root)
	if err != nil {
		return nil, err
	}
	raised := maps.Clone(texts)
	for _, pin := range pins {
		for _, rel := range slices.Sorted(maps.Keys(texts)) {
			if path.Base(rel) != path.Base(pin.path) {
				continue
			}
			edited, _ := raiseText(out, rel, []byte(raised[rel]), pin.find)
			if edited == nil {
				continue
			}
			raised[rel] = string(edited)
			if err := write(rel, raised[rel]); err != nil {
				return nil, err
			}
		}
	}
	return raised, nil
}
