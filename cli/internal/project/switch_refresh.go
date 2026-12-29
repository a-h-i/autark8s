// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strconv"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

type Subnet struct {
	IP      string
	Mask    *int
	Gateway string
}

func (s Subnet) CIDR() string { return fmt.Sprintf("%s/%d", s.IP, *s.Mask) }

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

func CheckSwitchName(name string) error { return checkName(name) }

type assignment struct {
	Addresses []struct {
		IP     string
		Prefix *int
	}
}
type Declaration struct {
	*switchFile
	Name     string
	ID       int `yaml:"provider_id"`
	VLAN     int
	Subnets  []Subnet
	Clusters map[string]*assignment
	doc      yaml.Node
}

func ReadSwitch(root, name string) (*Declaration, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	f, err := openDeclaration(topology.VSwitchFile(root, name))
	if err != nil {
		return nil, err
	}
	d := &Declaration{switchFile: f}
	if err := d.parse(name); err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: %w", f.Path, err)
	}
	return d, nil
}

func checkSwitchNode(n *yaml.Node) error {
	if n.Kind == yaml.AliasNode || n.Tag == "!!merge" || n.Tag == "!!null" {
		return fmt.Errorf("invalid vSwitch YAML at line %d: nulls, aliases and merges are unsafe for clusters or provider fields", n.Line)
	}
	for _, child := range n.Content {
		if err := checkSwitchNode(child); err != nil {
			return err
		}
	}
	return nil
}

func (d *Declaration) parse(name string) error {
	dec := yaml.NewDecoder(bytes.NewReader(d.original))
	if err := dec.Decode(&d.doc); err != nil {
		return err
	}
	if dec.Decode(new(yaml.Node)) != io.EOF {
		return errors.New("expected one YAML document")
	}
	if err := checkSwitchNode(&d.doc); err != nil {
		return err
	}
	if err := d.doc.Decode(d); err != nil {
		return err
	}
	if d.Name != name {
		return fmt.Errorf("name does not match %s", name)
	}
	m := d.doc.Content[0]
	if n := yamledit.Get(m, "provider_id"); n != nil && (n.Tag != "!!int" || d.ID <= 0) {
		return errors.New("invalid provider_id")
	}
	if n := yamledit.Get(m, "vlan"); n != nil && (n.Tag != "!!int" || !ValidVLAN(d.VLAN)) {
		return errors.New("invalid vlan")
	}
	if n := yamledit.Get(m, "subnets"); n != nil && n.Kind != yaml.SequenceNode {
		return errors.New("invalid subnets")
	}
	if n := yamledit.Get(m, "clusters"); n == nil || n.Kind != yaml.MappingNode || d.Clusters == nil {
		return errors.New("clusters must be an explicit map")
	}
	for c, a := range d.Clusters {
		if checkName(c) != nil || a == nil || a.Addresses == nil {
			return fmt.Errorf("invalid cluster %s or missing addresses", c)
		}
	}
	return CheckSubnets(d.Subnets)
}

func (d *Declaration) CheckConflicts(root string, id, vlan int) error {
	others, err := topology.VSwitches(root)
	if err != nil {
		return err
	}
	for _, o := range others {
		if o.Path != topology.VSwitchFile(root, o.Name) {
			return fmt.Errorf("%s: name %q does not match file", o.Path, o.Name)
		}
		if o.Path == d.Path {
			continue
		}
		if id != 0 && o.ProviderID == id {
			return fmt.Errorf("provider_id %d already belongs to %s", id, o.Name)
		}
		if vlan != 0 && o.VLAN == vlan {
			return fmt.Errorf("VLAN %d already belongs to %s", vlan, o.Name)
		}
		for c := range d.Clusters {
			if o.Clusters[c] {
				return fmt.Errorf("cluster %s already belongs to %s", c, o.Name)
			}
		}
	}
	return nil
}

func (d *Declaration) checkAddresses(subnets []Subnet) error {
	for c, a := range d.Clusters {
		for _, b := range a.Addresses {
			if b.Prefix == nil {
				return fmt.Errorf("%s missing address prefix", c)
			}
			block, err := netip.ParsePrefix(fmt.Sprintf("%s/%d", b.IP, *b.Prefix))
			if err != nil || !block.Addr().Is4() || block.Masked() != block || !slices.ContainsFunc(subnets, func(s Subnet) bool {
				p, _ := netip.ParsePrefix(s.CIDR())
				return p.Bits() <= block.Bits() && p.Contains(block.Addr())
			}) {
				return fmt.Errorf("%s assigned address %s outside refreshed subnets", c, b.IP)
			}
		}
	}
	return nil
}

func tables(subnets []Subnet) map[string]int {
	result := map[string]int{}
	for _, s := range subnets {
		ip, _ := netip.ParseAddr(s.IP)
		if ip.Is4() {
			result[s.CIDR()] = 210 + len(result)
		}
	}
	return result
}

func (d *Declaration) Refresh(out io.Writer, vlan int, remote []Subnet) (bool, error) {
	if err := d.checkAddresses(remote); err != nil {
		return false, err
	}
	old := tables(d.Subnets)
	var ordered []Subnet
	remaining := map[string]Subnet{}
	for _, s := range remote {
		remaining[s.CIDR()] = s
	}
	for _, s := range d.Subnets {
		if updated, ok := remaining[s.CIDR()]; ok {
			ordered = append(ordered, updated)
			delete(remaining, s.CIDR())
		}
	}
	for _, s := range remote {
		if _, ok := remaining[s.CIDR()]; ok {
			ordered = append(ordered, s)
		}
	}
	next := tables(ordered)
	for _, s := range ordered {
		key := s.CIDR()
		if old[key] != 0 && old[key] != next[key] {
			fmt.Fprintf(out, "Warning: %s routing table %d -> %d, reapply affected node configuration\n", key, old[key], next[key])
		}
	}
	changed := !slices.EqualFunc(ordered, d.Subnets, func(a, b Subnet) bool { return a.CIDR() == b.CIDR() && a.Gateway == b.Gateway })
	if !changed && d.VLAN == vlan {
		return false, nil
	}
	fmt.Fprintf(out, "Update %s VLAN %d -> %d\n", d.Path, d.VLAN, vlan)
	if changed {
		for _, s := range d.Subnets {
			fmt.Fprintf(out, "old subnet %s gateway %s\n", s.CIDR(), s.Gateway)
		}
		for _, s := range ordered {
			fmt.Fprintf(out, "new subnet %s gateway %s\n", s.CIDR(), s.Gateway)
		}
	}
	m := d.doc.Content[0]
	setSwitchNumber(m, "vlan", vlan)
	if changed {
		seq := yamledit.Get(m, "subnets")
		if seq == nil {
			seq = &yaml.Node{Kind: yaml.SequenceNode}
			m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "subnets"}, seq)
		}
		nodes := map[string]*yaml.Node{}
		for i, s := range d.Subnets {
			nodes[s.CIDR()] = seq.Content[i]
		}
		seq.Content = nil
		for _, s := range ordered {
			n := nodes[s.CIDR()]
			if n == nil {
				n = new(yaml.Node)
				if err := n.Encode(s); err != nil {
					return false, err
				}
			} else {
				yamledit.Get(n, "gateway").Value = s.Gateway
			}
			seq.Content = append(seq.Content, n)
		}
	}
	return true, nil
}

func setSwitchNumber(m *yaml.Node, key string, value int) {
	n := yamledit.Get(m, key)
	if n == nil {
		n = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int"}
		m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, n)
	}
	n.Value = strconv.Itoa(value)
}

func (d *Declaration) Save(id int) error {
	if id <= 0 || d.ID != 0 && d.ID != id {
		return fmt.Errorf("invalid binding %d for %s", id, d.Name)
	}
	setSwitchNumber(d.doc.Content[0], "provider_id", id)
	return d.write(nil)
}

// write replaces the prepared file with the document, unless check refuses its text.
func (d *Declaration) write(check func(text []byte) error) error {
	text, err := d.encode()
	if err != nil {
		return err
	}
	if check != nil {
		if err := check(text); err != nil {
			return err
		}
	}
	return d.replace(text)
}

func (d *Declaration) encode() ([]byte, error) {
	var data bytes.Buffer
	enc := yaml.NewEncoder(&data)
	enc.SetIndent(2)
	if err := enc.Encode(&d.doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return data.Bytes(), nil
}
