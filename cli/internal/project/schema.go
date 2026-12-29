// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"fmt"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// checkSchema refuses a file a command is about to write at rel, a path from the project's root, that fails its schema.
func checkSchema(rel string, content []byte) error {
	if _, err := topology.Validate(rel, content); err != nil {
		return fmt.Errorf("%w\nnothing was written", err)
	}
	return nil
}

// proposedSettings is the project file's text raw with the new cluster's age key, and state as the default backend
// unless it is nil. Only what it adds is judged by the schema.
func proposedSettings(raw []byte, name, recipient string, state *S3State) ([]byte, error) {
	docs, err := yamledit.Decode(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	if len(docs) == 0 {
		docs = []*yaml.Node{{Kind: yaml.DocumentNode}}
	}
	err = changeSettings(docs[0], func(file *yaml.Node) error {
		if err := setIn(file, []string{"clusters", name, "age_key"}, recipient); err != nil {
			return err
		}
		if state != nil {
			return setStateDefault(file, *state)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	text, err := yamledit.Encode(docs)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	var written struct {
		Clusters map[string]any `yaml:"clusters"`
		State    map[string]any `yaml:"state"`
	}
	if err := yaml.Unmarshal(text, &written); err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	added := map[string]any{"clusters": map[string]any{name: written.Clusters[name]}}
	if state != nil {
		added["state"] = written.State
	}
	judged, err := yaml.Marshal(added)
	if err != nil {
		return nil, err
	}
	return text, checkSchema(File, judged)
}
