// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// SwitchChange is what adding clusters to a vSwitch, or removing them, did; its file changed when a cluster was added or removed.
type SwitchChange struct {
	VSwitch  string
	Path     string
	Bound    bool // the file has a provider_id
	Added    []string
	Listed   []string // on the vSwitch already, so not added
	Removed  []string
	Unlisted []string // not on the vSwitch, so not removed
	Released []Released
}

// Released is a removed cluster's public addresses.
type Released struct {
	Cluster string
	Blocks  []string
	NoFile  bool // the project has no file for the cluster
}

// AddSwitchClusters adds the clusters to the vSwitch's topology file, without public addresses.
func AddSwitchClusters(root, vswitch string, clusters []string) (SwitchChange, error) {
	d, err := ReadSwitch(root, vswitch)
	if err != nil {
		return SwitchChange{}, err
	}
	defer d.Close()
	if err := d.checkCanAdd(root, clusters); err != nil {
		return SwitchChange{}, err
	}
	change := d.change()
	change.Added, change.Listed = d.addClusters(clusters)
	if len(change.Added) == 0 {
		return change, nil
	}
	return change, d.saveChecked(root)
}

// RemoveSwitchClusters removes the clusters from the vSwitch's topology file.
func RemoveSwitchClusters(root, vswitch string, clusters []string) (SwitchChange, error) {
	d, err := ReadSwitch(root, vswitch)
	if err != nil {
		return SwitchChange{}, err
	}
	defer d.Close()
	for _, c := range clusters {
		if err := checkClusterName(c); err != nil {
			return SwitchChange{}, err
		}
	}
	change := d.change()
	for _, c := range clusters {
		if slices.Contains(change.Removed, c) || slices.Contains(change.Unlisted, c) {
			continue
		}
		if _, listed := d.Clusters[c]; listed {
			change.Removed = append(change.Removed, c)
		} else {
			change.Unlisted = append(change.Unlisted, c)
		}
	}
	if len(change.Removed) == 0 {
		return change, nil
	}
	if change.Released, err = d.released(root, change.Removed); err != nil {
		return SwitchChange{}, err
	}
	d.removeClusters(change.Removed)
	return change, d.saveChecked(root)
}

func (d *Declaration) change() SwitchChange {
	return SwitchChange{VSwitch: d.Name, Path: d.Path, Bound: d.ID != 0}
}

// checkCanAdd refuses what AddVSwitch refuses of its clusters, counting every vSwitch but this one.
func (d *Declaration) checkCanAdd(root string, clusters []string) error {
	if err := checkNewClusters(clusters); err != nil {
		return err
	}
	if err := checkClustersExist(root, clusters); err != nil {
		return err
	}
	switches, err := topology.VSwitches(root)
	if err != nil {
		return err
	}
	others := slices.DeleteFunc(switches, func(v topology.VSwitch) bool { return v.Path == d.Path })
	for _, other := range others {
		if err := checkNotOn(other, others, clusters); err != nil {
			return err
		}
	}
	return nil
}

// saveChecked replaces the file with the document when its text passes the vSwitch schema.
func (d *Declaration) saveChecked(root string) error {
	if err := d.Prepare(); err != nil {
		return err
	}
	rel := filepath.ToSlash(topology.VSwitchFile("", d.Name))
	return d.write(func(text []byte) error {
		_, err := topology.Validate(rel, text)
		return err
	})
}

func (d *Declaration) clustersNode() *yaml.Node {
	return yamledit.Get(d.doc.Content[0], "clusters")
}

// addClusters adds to the document each cluster the file does not list, and returns those and the rest.
func (d *Declaration) addClusters(clusters []string) (added, listed []string) {
	m := d.clustersNode()
	for _, c := range clusters {
		if _, ok := d.Clusters[c]; ok {
			listed = append(listed, c)
			continue
		}
		if len(m.Content) == 0 {
			d.setClustersStyle(0)
		}
		key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: c}
		addresses := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
		entry := &yaml.Node{Kind: yaml.MappingNode, Style: yaml.FlowStyle, Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: "addresses"}, addresses,
		}}
		m.Content = append(m.Content, key, entry)
		added = append(added, c)
	}
	return added, listed
}

// removeClusters takes the listed clusters out of the document, keeping the comments below their entries.
func (d *Declaration) removeClusters(clusters []string) {
	m := d.clustersNode()
	for _, c := range clusters {
		for i := 0; i < len(m.Content); i += 2 {
			if m.Content[i].Value != c {
				continue
			}
			below := footComments(m.Content[i], m.Content[i+1])
			// What stands above the entry but for a blank line is not directly above it.
			if head := m.Content[i].HeadComment; strings.Contains(head, "\n\n") {
				below = joinComments(head[:strings.LastIndex(head, "\n\n")], below)
			}
			m.Content = slices.Delete(m.Content, i, i+2)
			if len(m.Content) == 0 {
				d.setClustersStyle(yaml.FlowStyle)
			}
			switch {
			case i > 0:
				previous := m.Content[i-2]
				previous.FootComment = joinComments(previous.FootComment, below)
			case len(m.Content) > 0:
				m.Content[0].HeadComment = joinComments(below, m.Content[0].HeadComment)
			default:
				key := yamledit.Key(d.doc.Content[0], "clusters")
				key.FootComment = joinComments(below, key.FootComment)
			}
			break
		}
	}
}

// setClustersStyle restyles the empty cluster map, keeping the comment beside it on the line of its key.
func (d *Declaration) setClustersStyle(style yaml.Style) {
	key, m := yamledit.Key(d.doc.Content[0], "clusters"), d.clustersNode()
	m.Style = style
	if style == yaml.FlowStyle {
		m.LineComment, key.LineComment = cmp.Or(m.LineComment, key.LineComment), ""
		return
	}
	key.LineComment, m.LineComment = cmp.Or(key.LineComment, m.LineComment), ""
}

// footComments collects the comments on lines below any part of the nodes.
func footComments(nodes ...*yaml.Node) string {
	var comments string
	for _, n := range nodes {
		comments = joinComments(comments, footComments(n.Content...))
		comments = joinComments(comments, n.FootComment)
	}
	return comments
}

func joinComments(above, below string) string {
	if above == "" || below == "" {
		return above + below
	}
	return above + "\n\n" + below
}

// released returns the public addresses of those clusters that have some, and whether the project has each one's file.
func (d *Declaration) released(root string, clusters []string) ([]Released, error) {
	var released []Released
	for _, c := range clusters {
		blocks, ok := addressBlocks(yamledit.Get(d.clustersNode(), c))
		if !ok {
			return nil, fmt.Errorf("%s has an address in %s that is not an IPv4 address with a prefix from 0 to 32: correct it first", c, filepath.ToSlash(topology.VSwitchFile("", d.Name)))
		}
		if len(blocks) == 0 {
			continue
		}
		_, err := os.Stat(topology.ClusterFile(root, c))
		released = append(released, Released{Cluster: c, Blocks: blocks, NoFile: noFile(err)})
	}
	return released, nil
}

// noFile reports whether a lookup's error says that the file is not there.
func noFile(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// addressBlocks returns the entry's addresses as written, and false when one is not one the schema takes.
func addressBlocks(entry *yaml.Node) ([]string, bool) {
	var written struct {
		Addresses []struct{ IP, Prefix any }
	}
	if err := entry.Decode(&written); err != nil {
		return nil, false
	}
	var blocks []string
	for _, a := range written.Addresses {
		text, isText := a.IP.(string)
		ip, err := netip.ParseAddr(text)
		prefix, isWhole := wholeNumber(a.Prefix)
		if !isText || err != nil || !ip.Is4() || !isWhole || prefix < 0 || prefix > 32 {
			return nil, false
		}
		blocks = append(blocks, fmt.Sprintf("%s/%d", text, prefix))
	}
	return blocks, true
}

func wholeNumber(value any) (int, bool) {
	switch n := value.(type) {
	case int:
		return n, true
	case float64:
		return int(n), n == math.Trunc(n)
	}
	return 0, false
}
