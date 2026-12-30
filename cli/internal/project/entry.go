// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"fmt"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// addFluxComponents lists the components that raw, the content of the cluster's entry file at path, lacks in its Kustomization.
// It returns raw when none is missing.
func addFluxComponents(path string, raw []byte, components []string) ([]byte, error) {
	file, err := yamledit.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: invalid YAML%s", path, topology.NearLine(err))
	}
	var spec *yamledit.Node
	for _, doc := range file.Docs() {
		if kind, _ := doc.Get("kind").Text(); kind == "Kustomization" {
			spec = doc.Get("spec")
		}
	}
	if spec == nil || !spec.Exists() {
		return nil, fmt.Errorf("%s has no Kustomization with a spec", path)
	}
	var listed []string
	for _, item := range spec.Get("components").Items() {
		name, _ := item.Text()
		listed = append(listed, name)
	}
	missing := slices.DeleteFunc(slices.Clone(components), func(c string) bool { return slices.Contains(listed, c) })
	if len(missing) == 0 {
		return raw, nil
	}
	for _, c := range missing {
		spec.Append(c, "components")
	}
	text, err := file.Bytes()
	if err != nil {
		return nil, fmt.Errorf("%s: spec.components: %w", path, err)
	}
	return text, nil
}
