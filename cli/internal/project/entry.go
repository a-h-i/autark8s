// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"fmt"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// addFluxComponents lists the components the cluster's entry lacks in its Kustomization, and says how many it added.
func addFluxComponents(path string, components []string) (int, error) {
	added := 0
	err := yamledit.Edit(path, func(docs []*yaml.Node) (bool, error) {
		var spec *yaml.Node
		for _, doc := range docs {
			if len(doc.Content) == 1 && yamledit.Scalar(doc.Content[0], "kind") == "Kustomization" {
				spec = yamledit.Get(doc.Content[0], "spec")
			}
		}
		if spec == nil || spec.Kind != yaml.MappingNode {
			return false, fmt.Errorf("%s has no Kustomization with a spec", path)
		}
		list, err := yamledit.EnsureSeq(spec, "components")
		if err != nil {
			return false, fmt.Errorf("%s: spec.%w", path, err)
		}
		for _, c := range components {
			if !slices.ContainsFunc(list.Content, func(item *yaml.Node) bool { return item.Value == c }) {
				list.Style = 0
				list.Content = append(list.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: c})
				added++
			}
		}
		return added > 0, nil
	})
	return added, err
}
