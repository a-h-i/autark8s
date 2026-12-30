// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// VSwitchParts are the top-level fields of a vSwitch file.
var VSwitchParts = []string{"name", "provider_id", "vlan", "subnets", "clusters"}

// Subnet is a subnet the provider routes to a vSwitch.
type Subnet struct {
	IP      string
	Mask    *int
	Gateway string
}

// CIDR is the subnet's address and mask.
func (s Subnet) CIDR() string { return fmt.Sprintf("%s/%d", s.IP, *s.Mask) }

// CheckSubnets refuses subnets that are not distinct networks with a gateway each, or more than the routing tables hold.
func CheckSubnets(subnets []Subnet) error {
	seen := map[netip.Prefix]bool{}
	count := 0
	for _, s := range subnets {
		if s.Mask == nil {
			return errors.New("missing subnet mask")
		}
		p, err := netip.ParsePrefix(s.CIDR())
		gateway, gerr := netip.ParseAddr(s.Gateway)
		if err != nil || gerr != nil || gateway.Zone() != "" || p.Masked() != p || gateway.Is4() != p.Addr().Is4() || seen[p] {
			return errors.New("invalid or duplicate subnet or gateway")
		}
		seen[p] = true
		if p.Addr().Is4() {
			count++
		}
	}
	if count > 43 {
		return errors.New("more than 43 IPv4 routing tables")
	}
	return nil
}

// RuleError is a fault the schema does not describe, so `autark8s check` does not list it.
type RuleError struct{ message string }

func (e *RuleError) Error() string { return e.message }

// CheckNoIndirection refuses a null, alias or merge in the named fields of a vSwitch file, or anywhere in it with none named.
func CheckNoIndirection(raw []byte, parts ...string) error {
	file, err := yamledit.Parse(raw)
	if err != nil {
		return nil // The read that decodes the file says why.
	}
	root := file.Docs()[0]
	nodes := []*yamledit.Node{root}
	if len(parts) > 0 {
		nodes = nodes[:0]
		for _, part := range parts {
			nodes = append(nodes, root.Get(part))
		}
	}
	return CheckNodes(nodes...)
}

// CheckNodes is CheckNoIndirection for values of a vSwitch file that is read already.
func CheckNodes(nodes ...*yamledit.Node) error {
	for _, node := range nodes {
		if line := node.Indirect(); line > 0 {
			return &RuleError{fmt.Sprintf("invalid vSwitch YAML at line %d: nulls, aliases and merges are unsafe for clusters or provider fields", line)}
		}
	}
	return nil
}

// CheckParts judges the named top-level fields of a vSwitch file's text, and no other field.
func CheckParts(path string, raw []byte, parts ...string) error {
	if err := CheckNoIndirection(raw, parts...); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if _, err := validate(path, raw, schema("vswitch", parts...)); err != nil {
		return err
	}
	if !slices.Contains(parts, "subnets") {
		return nil
	}
	var file struct {
		Subnets []Subnet `yaml:"subnets"`
	}
	document, err := yamledit.Parse(raw)
	if err == nil {
		err = document.Docs()[0].Decode(&file)
	}
	if err == nil {
		err = CheckSubnets(file.Subnets)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", path, &RuleError{err.Error()})
	}
	return nil
}

// CheckKnownFields refuses a top-level field of a vSwitch file that its schema does not know.
func CheckKnownFields(path string, raw []byte) error {
	_, err := validate(path, raw, compile("vswitch", namesOnly))
	return err
}

// namesOnly leaves of a schema of an object only which fields it knows.
func namesOnly(schema map[string]any) {
	properties := schema["properties"].(map[string]any)
	for name := range properties {
		properties[name] = true
	}
	delete(schema, "required")
}

// CheckNewClusters refuses, name by name, one that is no cluster's or is named twice.
func CheckNewClusters(clusters []string) error {
	for i, c := range clusters {
		if err := CheckName(ClusterKind, c); err != nil {
			return err
		}
		if slices.Contains(clusters[:i], c) {
			return fmt.Errorf("cluster %s is named twice", c)
		}
	}
	return nil
}

// CheckClustersExist refuses the first cluster the project at root has no file for.
func CheckClustersExist(root string, clusters []string) error {
	for _, c := range clusters {
		if _, err := ReadCluster(root, c); err != nil {
			return err
		}
	}
	return nil
}

// CheckNotOn refuses the first of the clusters that the vSwitch lists.
func CheckNotOn(other VSwitch, clusters []string) error {
	for _, c := range clusters {
		if other.Clusters[c] {
			return fmt.Errorf("cluster %s is on vSwitch %s already", c, other.Name)
		}
	}
	return nil
}
