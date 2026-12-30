// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"maps"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// ClusterParts judges the named top-level fields of the text of a cluster's topology file, and gives what they state; it neither
// judges nor gives another field. The path is relative to the project.
func ClusterParts(path string, raw []byte, parts ...string) (Cluster, error) {
	parts = append([]string{"name"}, parts...)
	doc, err := validate(path, raw, schema("cluster", parts...))
	if err != nil {
		return Cluster{}, err
	}
	maps.DeleteFunc(doc, func(field string, _ any) bool { return !slices.Contains(parts, field) })
	if err := checkNodesOnce(path, doc); err != nil {
		return Cluster{}, err
	}
	stated, err := yamledit.Parse(nil)
	if err != nil {
		return Cluster{}, err
	}
	root := stated.Docs()[0]
	root.Set(doc)
	return clusterOf(path, root)
}

// CheckKnownClusterFields refuses a top-level field of a cluster's topology file that its schema does not know.
func CheckKnownClusterFields(path string, raw []byte) error {
	_, err := validate(path, raw, compile("cluster", namesOnly))
	return err
}
