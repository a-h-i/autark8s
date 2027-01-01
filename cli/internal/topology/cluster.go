// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"fmt"
	"maps"
	"slices"
	"strings"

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

// WholeCluster judges the whole text of a cluster's topology file, and gives what it states. Unlike Validate, it takes a cluster
// without hosts or node pools, which is one that is being taken down. The path is relative to the project.
func WholeCluster(path string, raw []byte) (Cluster, error) {
	if _, err := validateWhole(path, raw, clusterOrEmptied); err != nil {
		return Cluster{}, err
	}
	return ParseCluster(path, raw)
}

var clusterOrEmptied = compile("cluster", func(schema map[string]any) {
	properties := schema["properties"].(map[string]any)
	delete(properties["hosts"].(map[string]any), "minItems")
	delete(properties["node_pools"].(map[string]any), "minProperties")
})

// CheckPlaced refuses a VM on a host that its cluster does not list. The path is that of the cluster's topology file.
func CheckPlaced(path string, c Cluster) error {
	var unlisted []string
	for _, n := range c.Nodes {
		if !slices.Contains(c.Hosts, n.Host) {
			unlisted = append(unlisted, n.Name+" on "+n.Host)
		}
	}
	if len(unlisted) == 0 {
		return nil
	}
	return fmt.Errorf("%s: a VM is on a host that hosts does not list: %s", path, strings.Join(unlisted, ", "))
}

// APIPeers gives the hosts, sorted, whose addresses the API proxy of the host holds for the cluster: the other hosts with a
// control plane, and none for a host without one.
func APIPeers(c Cluster, host string) []string {
	var hosts []string
	for _, n := range c.Nodes {
		if n.ControlPlane {
			hosts = append(hosts, n.Host)
		}
	}
	if !slices.Contains(hosts, host) {
		return nil
	}
	slices.Sort(hosts)
	return slices.DeleteFunc(slices.Compact(hosts), func(other string) bool { return other == host })
}

// CheckOwnID refuses a cluster whose ID one of the others has too. The path is that of the cluster's topology file.
func CheckOwnID(path string, c Cluster, others []Cluster) error {
	var same []string
	for _, other := range others {
		if other.Name != c.Name && other.ID == c.ID {
			same = append(same, other.Name)
		}
	}
	if len(same) == 0 {
		return nil
	}
	return fmt.Errorf("%s: id %d is also that of the cluster %s", path, c.ID, strings.Join(same, ", "))
}
