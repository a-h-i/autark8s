// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/netip"
	"os"
	"path/filepath"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// ClusterChange is what adding clusters to a vSwitch, or removing them, did.
type ClusterChange struct {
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

// VSwitch is a vSwitch's topology file, held to be changed and saved.
type VSwitch struct {
	project *Project
	name    string
	rel     string // the file's path relative to the project
	file    *project.HeldFile
	yaml    *yamledit.File
	root    *yamledit.Node
	read    map[string][]byte // the other files a change was decided from, by path
	changed bool
}

// VSwitch reads the vSwitch's file, and refuses a wrong name and what is not one YAML document; Close releases it.
func (p *Project) VSwitch(name string) (*VSwitch, error) {
	if err := topology.CheckName(topology.VSwitchKind, name); err != nil {
		return nil, err
	}
	file, err := project.HoldFile(topology.VSwitchFile(p.root, name))
	if err != nil {
		return nil, err
	}
	v := &VSwitch{project: p, name: name, rel: filepath.ToSlash(topology.VSwitchFile("", name)), file: file, read: map[string][]byte{}}
	if err := v.parse(); err != nil {
		file.Close()
		return nil, err
	}
	p.unused(v.rel, topology.CheckParts(v.rel, file.Content(), "provider_id", "vlan", "subnets"))
	return v, nil
}

func (v *VSwitch) parse() error {
	raw := v.file.Content()
	if err := topology.CheckFile(topology.VSwitchKind, v.name, raw); err != nil {
		return err
	}
	parsed, err := yamledit.Parse(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", v.file.Path, err)
	}
	if len(parsed.Docs()) > 1 {
		return fmt.Errorf("%s: expected one YAML document", v.file.Path)
	}
	v.yaml, v.root = parsed, parsed.Docs()[0]
	return nil
}

// Close releases the file.
func (v *VSwitch) Close() { v.file.Close() }

// checkClusters refuses a fault in the clusters as they were read.
func (v *VSwitch) checkClusters() error {
	return topology.CheckParts(v.rel, v.file.Content(), "clusters")
}

// listed says which clusters the vSwitch lists; a clusters part that is no map lists none.
func (v *VSwitch) listed() map[string]bool {
	var clusters map[string]any
	if err := v.root.Get("clusters").Decode(&clusters); err != nil {
		return nil
	}
	listed := map[string]bool{}
	for name := range clusters {
		listed[name] = true
	}
	return listed
}

func (v *VSwitch) change() ClusterChange {
	var id int
	bound := v.root.Get("provider_id").Decode(&id) == nil && id != 0
	return ClusterChange{VSwitch: v.name, Path: topology.VSwitchFile(v.project.root, v.name), Bound: bound}
}

// AddClusters adds each cluster the vSwitch does not list, without public addresses.
func (v *VSwitch) AddClusters(clusters ...string) (ClusterChange, error) {
	if err := v.checkClusters(); err != nil {
		return ClusterChange{}, err
	}
	if err := v.checkCanAdd(clusters); err != nil {
		return ClusterChange{}, err
	}
	change, listed := v.change(), v.listed()
	for _, c := range clusters {
		if listed[c] {
			change.Listed = append(change.Listed, c)
			continue
		}
		v.root.Set(map[string]any{"addresses": []any{}}, "clusters", c)
		v.changed = true
		change.Added = append(change.Added, c)
	}
	return change, nil
}

// checkCanAdd refuses a name that is no cluster's of the project, or one on another vSwitch.
func (v *VSwitch) checkCanAdd(clusters []string) error {
	if err := topology.CheckNewClusters(clusters); err != nil {
		return err
	}
	if err := topology.CheckClustersExist(v.project.root, clusters); err != nil {
		return err
	}
	for _, c := range clusters {
		path := topology.ClusterFile(v.project.root, c)
		raw, err := v.remember(path)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(topology.ClusterFile("", c))
		_, fault := topology.Validate(rel, raw)
		v.project.unused(rel, fault)
	}
	return v.checkOtherVSwitches(clusters)
}

func (v *VSwitch) checkOtherVSwitches(clusters []string) error {
	names, err := topology.VSwitchNames(v.project.root)
	if err != nil {
		return err
	}
	others := map[string][]byte{}
	for _, name := range names {
		if name == v.name {
			continue
		}
		if others[name], err = v.remember(topology.VSwitchFile(v.project.root, name)); err != nil {
			return err
		}
	}
	switches, err := topology.OtherVSwitches(v.project.root, v.name)
	if err != nil {
		return err
	}
	for _, other := range switches {
		if err := topology.CheckNotOn(other, clusters); err != nil {
			return err
		}
	}
	for _, name := range names {
		if raw, ok := others[name]; ok {
			rel := filepath.ToSlash(topology.VSwitchFile("", name))
			fault := topology.CheckParts(rel, raw, topology.VSwitchParts...)
			if fault == nil {
				fault = topology.CheckKnownFields(rel, raw)
			}
			v.project.unused(rel, fault)
		}
	}
	return nil
}

// remember reads the file at path, which the change depends on.
func (v *VSwitch) remember(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	v.read[path] = raw
	return raw, nil
}

// RemoveClusters takes each listed cluster out, with its addresses, without judging what it takes out; it opens no other topology file.
func (v *VSwitch) RemoveClusters(clusters ...string) (ClusterChange, error) {
	for _, c := range clusters {
		if err := topology.CheckName(topology.ClusterKind, c); err != nil {
			return ClusterChange{}, err
		}
	}
	change, listed := v.change(), v.listed()
	for _, c := range clusters {
		switch {
		case slices.Contains(change.Removed, c) || slices.Contains(change.Unlisted, c):
		case listed[c]:
			change.Removed = append(change.Removed, c)
		default:
			change.Unlisted = append(change.Unlisted, c)
		}
	}
	// Before the removal, so that a bad address is refused without being printed.
	released, err := v.released(change.Removed)
	if err != nil {
		return ClusterChange{}, err
	}
	change.Released = released
	for _, c := range change.Removed {
		v.root.Get("clusters", c).Remove()
		v.changed = true
	}
	if err := v.checkWhatStays(); err != nil {
		return ClusterChange{}, err
	}
	return change, nil
}

// checkWhatStays refuses a fault in the clusters that a removal leaves.
func (v *VSwitch) checkWhatStays() error {
	if !v.changed {
		return v.checkClusters()
	}
	// On the nodes, whose lines are those of the file as it was read.
	if err := topology.CheckNodes(v.root.Get("clusters")); err != nil {
		return fmt.Errorf("%s: %w", v.rel, err)
	}
	text, err := v.yaml.Bytes()
	if err != nil {
		return fmt.Errorf("%s: %w", v.rel, err)
	}
	return topology.CheckParts(v.rel, text, "clusters")
}

// Check is what Save refuses, without writing.
func (v *VSwitch) Check() error {
	if !v.changed {
		return nil
	}
	_, err := v.text()
	return err
}

// Save writes the changed file; with nothing changed it writes nothing.
func (v *VSwitch) Save() error {
	if !v.changed {
		return nil
	}
	text, err := v.text()
	if err != nil {
		return err
	}
	return v.file.Write(text)
}

// text is the changed file, when it passes the rules and no file it was decided from changed.
func (v *VSwitch) text() ([]byte, error) {
	text, err := v.yaml.Bytes()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", v.rel, err)
	}
	if err := topology.CheckParts(v.rel, text, "clusters"); err != nil {
		return nil, err
	}
	if err := topology.CheckKnownFields(v.rel, text); err != nil {
		return nil, err
	}
	if err := v.file.Unchanged(); err != nil {
		return nil, err
	}
	for path, was := range v.read {
		now, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(now, was) {
			return nil, errors.Join(fmt.Errorf("%s changed during operation", path), err)
		}
	}
	return text, nil
}

// released is the public addresses of those clusters that have some, and whether the project has each one's file.
func (v *VSwitch) released(clusters []string) ([]Released, error) {
	var released []Released
	for _, c := range clusters {
		blocks, ok := addressBlocks(v.root.Get("clusters", c))
		if !ok {
			return nil, fmt.Errorf("%s has an address in %s that is not an IPv4 address with a prefix from 0 to 32: correct it first", c, v.rel)
		}
		if len(blocks) == 0 {
			continue
		}
		_, err := os.Stat(topology.ClusterFile(v.project.root, c))
		released = append(released, Released{Cluster: c, Blocks: blocks, NoFile: noFile(err)})
	}
	return released, nil
}

// noFile reports whether a lookup's error says that the file is not there.
func noFile(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// addressBlocks returns the entry's addresses as written, and false when one is not one the schema takes; an entry with no list of them has none.
func addressBlocks(entry *yamledit.Node) ([]string, bool) {
	var written map[string]any
	if entry.Decode(&written) != nil {
		return nil, true
	}
	list, _ := written["addresses"].([]any)
	var blocks []string
	for _, item := range list {
		a, _ := item.(map[string]any)
		text, isText := a["ip"].(string)
		ip, err := netip.ParseAddr(text)
		prefix, isWhole := wholeNumber(a["prefix"])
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
