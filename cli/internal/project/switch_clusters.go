// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/netip"
	"os"
	"path/filepath"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

var clustersPath = []string{"clusters"}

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
	var entries []yamledit.Entry
	for _, c := range clusters {
		if _, listed := d.Clusters[c]; listed {
			change.Listed = append(change.Listed, c)
			continue
		}
		change.Added = append(change.Added, c)
		entries = append(entries, yamledit.Entry{Key: c, Value: map[string]any{"addresses": []any{}}})
	}
	if len(entries) == 0 {
		return change, nil
	}
	return change, d.edit(yamledit.Put(clustersPath, entries...))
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
	edit := yamledit.Remove(clustersPath, change.Removed...)
	if err := edit.CheckText(d.original); err != nil {
		return SwitchChange{}, d.fileError(err)
	}
	if change.Released, err = d.released(root, change.Removed); err != nil {
		return SwitchChange{}, err
	}
	return change, d.edit(edit)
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

// edit replaces the file with its text after the change, when that passes the vSwitch schema.
func (d *Declaration) edit(change yamledit.Change) error {
	text, err := yamledit.Apply(d.original, change)
	if err != nil {
		return d.fileError(err)
	}
	if _, err := topology.Validate(filepath.ToSlash(topology.VSwitchFile("", d.Name)), text); err != nil {
		return err
	}
	if err := d.Prepare(); err != nil {
		return err
	}
	return d.replace(text)
}

func (d *Declaration) fileError(err error) error {
	return fmt.Errorf("%s: %w", filepath.ToSlash(topology.VSwitchFile("", d.Name)), err)
}

func (d *Declaration) clustersNode() *yaml.Node {
	return yamledit.Get(d.doc.Content[0], "clusters")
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
