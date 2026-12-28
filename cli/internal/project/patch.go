// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Patch is a new Talos config patch of a cluster: for every node, a role's nodes (Role), a pool's (Pool), or one VM (Node).
type Patch struct {
	Cluster, Name    string
	Role, Pool, Node string
}

// PatchRoles are the node roles a patch can be for.
var PatchRoles = []string{"controlplane", "worker"}

// TalosDocs is the website's page on a project's Talos files and how patches apply.
var TalosDocs = release.DocsURL("") + "/project/talos/"

var patchName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Write writes the patch, which changes nothing until it is edited, and returns its path. A patch that exists is left.
func (p Patch) Write(root string) (string, error) {
	c, err := topology.ReadCluster(root, p.Cluster)
	if err != nil {
		return "", err
	}
	rel, who, err := p.place(c)
	if err != nil {
		return "", err
	}
	path := filepath.Join(topology.TalosDir(root, p.Cluster), "patches", rel)
	// A comment alone is not a patch Talos can apply: an empty machine block changes nothing and is one.
	content := fmt.Sprintf("# A Talos config patch for %s of %s: %s says how patches apply.\nmachine: {}\n", who, p.Cluster, TalosDocs)
	if err := writeNew(path, []byte(content)); err != nil {
		if errors.Is(err, ErrExists) {
			return "", fmt.Errorf("%s exists: edit it", path)
		}
		return "", err
	}
	return path, nil
}

// place is the patch's path in the cluster's patches folder, and the nodes it applies to; it refuses any invalid mix of
// fields.
func (p Patch) place(c topology.Cluster) (rel, who string, err error) {
	if p.Node != "" {
		if p.Name != "" || p.Role != "" || p.Pool != "" {
			return "", "", errors.New("a patch for one node is named after it: give --node alone, without a name, --role or --pool")
		}
		if !slices.ContainsFunc(c.Nodes, func(n topology.Node) bool { return n.Name == p.Node }) {
			return "", "", fmt.Errorf("%s has no node %s (nodes: %s)", c.Name, p.Node, nodeNames(c))
		}
		return filepath.Join("nodes", p.Node+".yaml"), "the node " + p.Node, nil
	}
	if p.Name == "" {
		return "", "", errors.New("give the patch a name, or --node <vm>")
	}
	if !patchName.MatchString(p.Name) {
		return "", "", fmt.Errorf("a patch's name is lower-case letters, digits and hyphens: %q", p.Name)
	}
	switch {
	case p.Role != "" && p.Pool != "":
		return "", "", errors.New("give --role or --pool, not both")
	case p.Role != "":
		if !slices.Contains(PatchRoles, p.Role) {
			return "", "", fmt.Errorf("a role is %s: %q", strings.Join(PatchRoles, " or "), p.Role)
		}
		return filepath.Join(p.Role, p.Name+".yaml"), "every " + p.Role + " node", nil
	case p.Pool != "":
		if !slices.Contains(c.Pools, p.Pool) {
			return "", "", fmt.Errorf("%s has no node pool %s (pools: %s)", c.Name, p.Pool, strings.Join(c.Pools, ", "))
		}
		return filepath.Join("pools", p.Pool, p.Name+".yaml"), "every node of the pool " + p.Pool, nil
	}
	return filepath.Join("all", p.Name+".yaml"), "every node", nil
}

func nodeNames(c topology.Cluster) string {
	names := make([]string, len(c.Nodes))
	for i, n := range c.Nodes {
		names[i] = n.Name
	}
	return strings.Join(names, ", ")
}
