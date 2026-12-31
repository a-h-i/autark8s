// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// The VLAN IDs a vSwitch may have.
const (
	minVLAN = 4000
	maxVLAN = 4091
)

// ValidVLAN says whether a vSwitch may have the VLAN ID.
func ValidVLAN(vlan int) bool { return vlan >= minVLAN && vlan <= maxVLAN }

// VSwitchParts are the top-level fields of a vSwitch file.
var VSwitchParts = []string{"name", "provider_id", "vlan", "subnets", "clusters"}

// Subnet is a subnet the provider routes to a vSwitch.
type Subnet struct {
	IP      string
	Mask    *int
	Gateway string
}

// ParseSubnet reads a subnet given as <network>/<mask>=<gateway>; CheckSubnets judges its values.
func ParseSubnet(text string) (Subnet, error) {
	network, gateway, _ := strings.Cut(text, "=")
	p, err := netip.ParsePrefix(network)
	if err != nil || gateway == "" {
		return Subnet{}, fmt.Errorf("subnet %q: write it as <network>/<mask>=<gateway>", text)
	}
	mask := p.Bits()
	return Subnet{IP: p.Addr().String(), Mask: &mask, Gateway: gateway}, nil
}

// ParseBlock reads an address block given as <address>/<prefix>, a bare address being that one address.
func ParseBlock(text string) (AddressBlock, error) {
	if addr, err := netip.ParseAddr(text); err == nil && addr.Zone() == "" {
		return AddressBlock{IP: addr.String(), Prefix: addr.BitLen()}, nil
	}
	p, err := netip.ParsePrefix(text)
	if err != nil {
		return AddressBlock{}, fmt.Errorf("address %q: write it as <address>/<prefix>", text)
	}
	return AddressBlock{IP: p.Addr().String(), Prefix: p.Bits()}, nil
}

// CIDR is the block's address and prefix.
func (b AddressBlock) CIDR() string { return fmt.Sprintf("%s/%d", b.IP, b.Prefix) }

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

// KeepOrder is the routed subnets, those the file has first and in its order, as their positions set the routing tables.
func KeepOrder(had, routed []Subnet) []Subnet {
	remaining := map[string]Subnet{}
	for _, s := range routed {
		remaining[s.CIDR()] = s
	}
	ordered := []Subnet{}
	for _, list := range [][]Subnet{had, routed} {
		for _, s := range list {
			if now, ok := remaining[s.CIDR()]; ok {
				ordered = append(ordered, now)
				delete(remaining, s.CIDR())
			}
		}
	}
	return ordered
}

// RoutingTables is the routing table of each IPv4 subnet.
func RoutingTables(subnets []Subnet) map[string]int {
	tables := map[string]int{}
	for _, s := range subnets {
		if ip, _ := netip.ParseAddr(s.IP); ip.Is4() {
			tables[s.CIDR()] = 210 + len(tables)
		}
	}
	return tables
}

// AddressError is a cluster's address block that no subnet of the vSwitch takes.
type AddressError struct {
	Cluster string
	Block   AddressBlock
}

func (e *AddressError) Error() string {
	return fmt.Sprintf("%s address %s is not an aligned IPv4 block inside a subnet of the vSwitch", e.Cluster, e.Block.CIDR())
}

// CheckAddresses refuses a cluster's address block that is not an aligned IPv4 block inside one of the subnets.
func CheckAddresses(blocks map[string][]AddressBlock, subnets []Subnet) error {
	for _, c := range slices.Sorted(maps.Keys(blocks)) {
		for _, b := range blocks[c] {
			block, err := netip.ParsePrefix(b.CIDR())
			if err != nil || !block.Addr().Is4() || block.Masked() != block || !slices.ContainsFunc(subnets, func(s Subnet) bool {
				p, _ := netip.ParsePrefix(s.CIDR())
				return p.Bits() <= block.Bits() && p.Contains(block.Addr())
			}) {
				return &AddressError{c, b}
			}
		}
	}
	return nil
}

// CheckConflicts refuses a provider_id, VLAN or cluster that one of the other vSwitches has; 0 is no ID and no VLAN.
func CheckConflicts(others []VSwitch, id, vlan int, clusters []string) error {
	for _, o := range others {
		if id != 0 && o.ProviderID == id {
			return fmt.Errorf("provider_id %d already belongs to %s", id, o.Name)
		}
		if vlan != 0 && o.VLAN == vlan {
			return fmt.Errorf("VLAN %d already belongs to %s", vlan, o.Name)
		}
		for _, c := range clusters {
			if o.Clusters[c] {
				return fmt.Errorf("cluster %s already belongs to %s", c, o.Name)
			}
		}
	}
	return nil
}

// PlaceVSwitch refuses what a new vSwitch would share with another, and gives its VLAN: the lowest free one for 0.
func PlaceVSwitch(others []VSwitch, name string, id, vlan int, clusters []string) (int, error) {
	vlans := map[int]string{}
	for _, other := range others {
		if id != 0 && other.Name == name {
			return 0, fmt.Errorf("%s already exists", name)
		}
		if id != 0 && other.ProviderID == id {
			return 0, fmt.Errorf("provider_id %d already belongs to %s", id, other.Name)
		}
		vlans[other.VLAN] = other.Name
		if err := CheckNotOn(other, clusters); err != nil {
			return 0, err
		}
	}
	if vlan != 0 {
		if other, taken := vlans[vlan]; taken {
			return 0, fmt.Errorf("vlan %d is vSwitch %s's", vlan, other)
		}
		return vlan, nil
	}
	for free := minVLAN; free <= maxVLAN; free++ {
		if _, taken := vlans[free]; !taken {
			return free, nil
		}
	}
	return 0, fmt.Errorf("every VLAN from %d to %d is taken", minVLAN, maxVLAN)
}

// CheckNewVSwitch refuses a new vSwitch's name, its VLAN when one is asked for, and its clusters' names.
func CheckNewVSwitch(name string, vlan int, clusters []string) error {
	if err := CheckName(VSwitchKind, name); err != nil {
		return err
	}
	if vlan != 0 && !ValidVLAN(vlan) {
		return fmt.Errorf("vlan %d: must be %d to %d", vlan, minVLAN, maxVLAN)
	}
	return CheckNewClusters(clusters)
}

// RuleError is a fault the schema does not describe, so `autark8s check` does not list it.
type RuleError struct{ message string }

func (e *RuleError) Error() string { return e.message }

// CheckNoIndirection refuses a null, alias or merge in or giving the named fields of a vSwitch file, or anywhere in it with none named.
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
			node := root.Get(part)
			if node.Exists() && node.Shared() {
				return &RuleError{fmt.Sprintf("invalid vSwitch YAML: %s comes from a merge, which is unsafe for clusters or provider fields", part)}
			}
			nodes = append(nodes, node)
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
	if err := checkIntegers(raw, parts); err != nil {
		return fmt.Errorf("%s: %w", path, err)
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

// CheckClustersListed judges the clusters of a vSwitch file's text by the schema alone, so what it lists can be trusted.
func CheckClustersListed(path string, raw []byte) error {
	_, err := validate(path, raw, schema("vswitch", "clusters"))
	return err
}

// checkIntegers refuses a provider_id or vlan written as another number, such as 1e3, which the schema takes.
func checkIntegers(raw []byte, parts []string) error {
	file, err := yamledit.Parse(raw)
	if err != nil {
		return err
	}
	for _, part := range []string{"provider_id", "vlan"} {
		if !slices.Contains(parts, part) {
			continue
		}
		var value any
		if err := file.Docs()[0].Get(part).Decode(&value); err != nil {
			return err
		}
		if _, float := value.(float64); float {
			return &RuleError{"invalid " + part + ": write it as an integer"}
		}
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

// CheckNotOn refuses the first of the clusters that the vSwitch lists.
func CheckNotOn(other VSwitch, clusters []string) error {
	for _, c := range clusters {
		if other.Clusters[c] {
			return fmt.Errorf("cluster %s is on vSwitch %s already", c, other.Name)
		}
	}
	return nil
}
