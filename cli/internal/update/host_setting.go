// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// host_setting.go holds the step that renames a setting of the host files.

package update

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// RenameHostSetting renames a top-level key in every topology/hosts/*.yaml, keeping its value and the rest of the file.
type RenameHostSetting struct{ From, To string }

// Apply edits each host file that has the key, and refuses one that has both keys.
func (s RenameHostSetting) Apply(env Env) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(env.Root, "topology", "hosts", "*.yaml"))
	if err != nil {
		return nil, err
	}
	var changed []string
	for _, f := range files {
		rel := "topology/hosts/" + filepath.Base(f)
		doc, err := os.ReadFile(f)
		if err != nil {
			return changed, err
		}
		docs, err := yamlDocuments(doc)
		if err != nil {
			return changed, fmt.Errorf("%s: %w", rel, err)
		}
		if len(docs) == 0 {
			continue
		}
		key := mapKey(docs[0], s.From)
		if key == nil {
			continue
		}
		if mapKey(docs[0], s.To) != nil {
			return changed, fmt.Errorf("%s has both %s and %s; remove %s", rel, s.From, s.To, s.From)
		}
		start, end, err := scalarSpan(doc, key)
		if err != nil {
			return changed, fmt.Errorf("%s: %w", rel, err)
		}
		out := append(append(append([]byte{}, doc[:start]...), s.To...), doc[end:]...)
		if err := os.WriteFile(f, out, 0o644); err != nil {
			return changed, err
		}
		changed = append(changed, rel)
	}
	return changed, nil
}

// mapKey returns the node of key in a mapping node, or nil.
func mapKey(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i]
		}
	}
	return nil
}
