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
	return change, d.saveChecked(nil, change.Added)
}

// RemoveSwitchClusters removes the clusters from the vSwitch's topology file.
func RemoveSwitchClusters(root, vswitch string, clusters []string) (SwitchChange, error) {
	d, err := ReadSwitch(root, vswitch)
	if err != nil {
		return SwitchChange{}, err
	}
	defer d.Close()
	for _, c := range clusters {
		if err := topology.CheckName(topology.ClusterKind, c); err != nil {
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
	if !readsByLine(d.original) {
		return SwitchChange{}, d.unsafeLayout()
	}
	if change.Released, err = d.released(root, change.Removed); err != nil {
		return SwitchChange{}, err
	}
	d.removeClusters(change.Removed)
	return change, d.saveChecked(change.Removed, nil)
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
		if err := checkNotOn(other, clusters); err != nil {
			return err
		}
	}
	return nil
}

// saveChecked replaces the file with the document when its text passes the vSwitch schema and keeps all but the change.
func (d *Declaration) saveChecked(removed, added []string) error {
	if !readsByLine(d.original) {
		return d.unsafeLayout()
	}
	if err := d.Prepare(); err != nil {
		return err
	}
	rel := filepath.ToSlash(topology.VSwitchFile("", d.Name))
	return d.write(func(text []byte) error {
		if _, err := topology.Validate(rel, text); err != nil {
			return err
		}
		if !keepsTheRest(d.original, text, removed, added) {
			return d.unsafeLayout()
		}
		return nil
	})
}

func (d *Declaration) unsafeLayout() error {
	return fmt.Errorf("%s: this layout can't be changed without losing a comment or a value: edit the file by hand", filepath.ToSlash(topology.VSwitchFile("", d.Name)))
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

// removeClusters takes the listed clusters out of the document, with the comments beside, directly above and inside their entries.
func (d *Declaration) removeClusters(clusters []string) {
	// Cutting an entry's lines leaves every other comment where it is.
	if d.cutEntries(clusters) {
		return
	}
	// Entries that share their lines, as in a map on one line, can only leave the parsed document.
	m := d.clustersNode()
	for i := len(m.Content) - 2; i >= 0; i -= 2 {
		if slices.Contains(clusters, m.Content[i].Value) {
			m.Content = slices.Delete(m.Content, i, i+2)
		}
	}
	if len(m.Content) == 0 {
		d.setClustersStyle(yaml.FlowStyle)
	}
}

// cutEntries removes the entries' lines from the file and reads it again, and reports whether that left exactly the other clusters.
func (d *Declaration) cutEntries(clusters []string) bool {
	lines := strings.SplitAfter(string(d.original), "\n")
	cut := make([]bool, len(lines))
	m := d.clustersNode()
	var kept []string
	for i := 0; i < len(m.Content); i += 2 {
		key := m.Content[i]
		if !slices.Contains(clusters, key.Value) {
			kept = append(kept, key.Value)
			continue
		}
		first, end, ok := entryLines(lines, key.Line-1, key.Column-1)
		if !ok {
			return false
		}
		for line := first; line < end; line++ {
			cut[line] = true
		}
	}
	if len(kept) == 0 && m.Style&yaml.FlowStyle == 0 {
		// A key with nothing under it reads as null.
		key := yamledit.Key(d.doc.Content[0], "clusters")
		if key.Line <= len(lines) {
			lines[key.Line-1] = strings.Replace(lines[key.Line-1], ":", ": {}", 1)
		}
	}
	var text strings.Builder
	for i, line := range lines {
		if !cut[i] {
			text.WriteString(line)
		}
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text.String()), &doc); err != nil || len(doc.Content) == 0 {
		return false
	}
	left := yamledit.Get(doc.Content[0], "clusters")
	if left == nil || left.Kind != yaml.MappingNode {
		return false
	}
	var names []string
	for i := 0; i < len(left.Content); i += 2 {
		names = append(names, left.Content[i].Value)
	}
	if !slices.Equal(names, kept) {
		return false
	}
	d.doc = doc
	return true
}

// entryLines returns the lines of the entry whose key is at the line and column, from the comments directly above it to before end.
func entryLines(lines []string, key, column int) (first, end int, ok bool) {
	if key < 0 || key >= len(lines) || column < 0 || column > len(lines[key]) || strings.TrimSpace(lines[key][:column]) != "" {
		return 0, 0, false
	}
	first = key
	for first > 0 && strings.HasPrefix(strings.TrimSpace(lines[first-1]), "#") {
		first--
	}
	end = key + 1
	for i := key + 1; i < len(lines); i++ {
		text := strings.TrimSpace(lines[i])
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		if len(lines[i])-len(strings.TrimLeft(lines[i], " ")) <= column {
			break
		}
		end = i + 1
	}
	return first, end, true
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
