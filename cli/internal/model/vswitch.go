// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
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

// BlockChange is what adding a cluster's address blocks to a vSwitch, or removing them, did.
type BlockChange struct {
	VSwitch string
	Path    string
	Cluster string
	Added   []string
	Present []string // the cluster has them already, so not added
	Removed []string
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
	read    reads           // the other files a change was decided from
	placed  reads           // the cluster and host files that say which servers belong on it
	changed map[string]bool // the parts to be written
	saved   bool            // the file is no longer the one that was read
}

// reads is the content of each file that was read, by path.
type reads map[string][]byte

// VSwitch reads the vSwitch's file, and refuses a wrong name and what is not one YAML document; Close releases it.
func (p *Project) VSwitch(name string) (*VSwitch, error) {
	return p.vswitch(name, "provider_id", "vlan", "subnets")
}

// VSwitchToSync is VSwitch for a caller that replaces the subnets, whose faults it therefore does not warn of.
func (p *Project) VSwitchToSync(name string) (*VSwitch, error) {
	return p.vswitch(name, "provider_id", "vlan")
}

// vswitch takes the vSwitch's file and records the faults in the named parts.
func (p *Project) vswitch(name string, parts ...string) (*VSwitch, error) {
	if err := topology.CheckName(topology.VSwitchKind, name); err != nil {
		return nil, err
	}
	file, err := project.HoldFile(topology.VSwitchFile(p.root, name))
	if err != nil {
		return nil, err
	}
	v := &VSwitch{project: p, name: name, rel: filepath.ToSlash(topology.VSwitchFile("", name)), file: file, read: reads{}, placed: reads{}, changed: map[string]bool{}}
	if err := v.parse(); err != nil {
		file.Close()
		return nil, err
	}
	p.unused(v.rel, topology.CheckParts(v.rel, file.Content(), parts...))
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

type vSwitchCluster struct {
	Addresses []topology.AddressBlock `yaml:"addresses"`
}

type vSwitchNetwork struct {
	VLAN    *int              `yaml:"vlan"`
	Subnets []topology.Subnet `yaml:"subnets"`
}

type vSwitchBinding struct {
	ProviderID *int `yaml:"provider_id"`
}

func updateVSwitch[T any](v *VSwitch, path []string, edit func(*T) error) ([]yamledit.Change, error) {
	changes, err := yamledit.Update(v.root, path, edit)
	if err != nil {
		return nil, err
	}
	for _, c := range changes {
		v.changed[c.Path[0]] = true
	}
	return changes, nil
}

// AddClusters adds each cluster the vSwitch does not list, without public addresses.
func (v *VSwitch) AddClusters(clusters ...string) (ClusterChange, error) {
	if err := v.checkClusters(); err != nil {
		return ClusterChange{}, err
	}
	if err := v.checkCanAdd(clusters); err != nil {
		return ClusterChange{}, err
	}
	change := v.change()
	_, err := updateVSwitch(v, []string{"clusters"}, func(on *map[string]vSwitchCluster) error {
		if *on == nil {
			*on = map[string]vSwitchCluster{}
		}
		for _, c := range clusters {
			if _, ok := (*on)[c]; ok {
				change.Listed = append(change.Listed, c)
				continue
			}
			(*on)[c] = vSwitchCluster{Addresses: []topology.AddressBlock{}}
			change.Added = append(change.Added, c)
		}
		return nil
	})
	return change, err
}

// checkCanAdd refuses a name that is no cluster's of the project, or one on another vSwitch.
func (v *VSwitch) checkCanAdd(clusters []string) error {
	if err := topology.CheckNewClusters(clusters); err != nil {
		return err
	}
	for _, c := range clusters {
		if _, err := topology.ReadClusterFrom(v.read.file, v.project.root, c); err != nil {
			return err
		}
	}
	others, err := topology.OtherVSwitches(v.read.file, v.project.root, v.name)
	if err != nil {
		return err
	}
	for _, other := range others {
		if err := topology.CheckNotOn(other, clusters); err != nil {
			return err
		}
	}
	v.project.warnOfClusters(v.read, clusters)
	v.project.warnOfVSwitches(v.read, others)
	return nil
}

func (p *Project) warnOfClusters(read reads, clusters []string) {
	for _, c := range clusters {
		rel := filepath.ToSlash(topology.ClusterFile("", c))
		_, fault := topology.Validate(rel, read[topology.ClusterFile(p.root, c)])
		p.unused(rel, fault)
	}
}

func (p *Project) warnOfVSwitches(read reads, others []topology.VSwitch) {
	for _, other := range others {
		rel := filepath.ToSlash(topology.VSwitchFile("", other.Name))
		raw := read[other.Path]
		fault := topology.CheckParts(rel, raw, topology.VSwitchParts...)
		if fault == nil {
			fault = topology.CheckKnownFields(rel, raw)
		}
		p.unused(rel, fault)
	}
}

// file reads the file at path once.
func (r reads) file(path string) ([]byte, error) {
	if raw, ok := r[path]; ok {
		return raw, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	r[path] = raw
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
	if len(change.Removed) > 0 {
		if _, err := updateVSwitch(v, []string{"clusters"}, func(on *map[string]any) error {
			for _, c := range change.Removed {
				delete(*on, c)
			}
			return nil
		}); err != nil {
			return ClusterChange{}, err
		}
	}
	if err := v.checkWhatStays(); err != nil {
		return ClusterChange{}, err
	}
	return change, nil
}

// AddBlocks gives a listed cluster each block it does not have, after those it has; a new one must keep the address rules.
func (v *VSwitch) AddBlocks(cluster string, blocks ...topology.AddressBlock) (BlockChange, error) {
	change, err := v.blockChange(cluster)
	if err != nil {
		return BlockChange{}, err
	}
	all, err := v.blocks()
	if err != nil {
		return BlockChange{}, err
	}
	if _, listed := all[cluster]; !listed {
		return BlockChange{}, fmt.Errorf("%s does not list %s: put it on the vSwitch with `autark8s vswitch cluster add %s %s`", v.name, cluster, v.name, cluster)
	}
	var added []topology.AddressBlock
	for _, b := range blocks {
		switch {
		case slices.Contains(added, b) || slices.Contains(change.Present, b.CIDR()):
		case slices.Contains(all[cluster], b):
			change.Present = append(change.Present, b.CIDR())
		default:
			added = append(added, b)
		}
	}
	subnets, err := v.Subnets()
	if err != nil {
		return BlockChange{}, err
	}
	if err := topology.CheckAddresses(v.name, subnets, all, map[string][]topology.AddressBlock{cluster: added}); err != nil {
		return BlockChange{}, err
	}
	if len(added) > 0 {
		if _, err := updateVSwitch(v, []string{"clusters", cluster}, func(on *vSwitchCluster) error {
			on.Addresses = append(on.Addresses, added...)
			return nil
		}); err != nil {
			return BlockChange{}, err
		}
		for _, b := range added {
			change.Added = append(change.Added, b.CIDR())
		}
	}
	return change, nil
}

// RemoveBlocks takes the blocks out of a listed cluster, and refuses all of them when it lacks one; what it takes out is not judged.
func (v *VSwitch) RemoveBlocks(cluster string, blocks ...topology.AddressBlock) (BlockChange, error) {
	change, err := v.blockChange(cluster)
	if err != nil {
		return BlockChange{}, err
	}
	if !v.listed()[cluster] {
		return BlockChange{}, fmt.Errorf("%s does not list %s", v.name, cluster)
	}
	if _, err := updateVSwitch(v, []string{"clusters", cluster}, func(on *vSwitchCluster) error {
		var removed []topology.AddressBlock
		for _, b := range blocks {
			if slices.Contains(removed, b) {
				continue
			}
			if !slices.Contains(on.Addresses, b) {
				return fmt.Errorf("%s does not have %s on %s", cluster, b.CIDR(), v.name)
			}
			removed = append(removed, b)
			change.Removed = append(change.Removed, b.CIDR())
		}
		on.Addresses = slices.DeleteFunc(on.Addresses, func(b topology.AddressBlock) bool { return slices.Contains(removed, b) })
		return nil
	}); err != nil {
		return BlockChange{}, err
	}
	if err := v.checkWhatStays(); err != nil {
		return BlockChange{}, err
	}
	return change, nil
}

// blockChange starts a change of the cluster's blocks, and refuses a name that is no cluster's.
func (v *VSwitch) blockChange(cluster string) (BlockChange, error) {
	if err := topology.CheckName(topology.ClusterKind, cluster); err != nil {
		return BlockChange{}, err
	}
	return BlockChange{VSwitch: v.name, Path: topology.VSwitchFile(v.project.root, v.name), Cluster: cluster}, nil
}

// checkWhatStays refuses a fault in the clusters that a removal leaves.
func (v *VSwitch) checkWhatStays() error {
	if len(v.changed) == 0 {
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

// Path is the path of the vSwitch's file.
func (v *VSwitch) Path() string { return v.file.Path }

// part decodes the top-level field into out, when the field has no fault.
func (v *VSwitch) part(name string, out any) error {
	if err := topology.CheckParts(v.rel, v.file.Content(), name); err != nil {
		return err
	}
	if err := v.root.Get(name).Decode(out); err != nil {
		return fmt.Errorf("%s: %w", v.rel, err)
	}
	return nil
}

// ID is the provider's ID of the vSwitch, or 0.
func (v *VSwitch) ID() (id int, err error) { return id, v.part("provider_id", &id) }

// VLAN is the vSwitch's VLAN, or 0.
func (v *VSwitch) VLAN() (vlan int, err error) { return vlan, v.part("vlan", &vlan) }

// Subnets is the subnets the provider routes to the vSwitch, in file order.
func (v *VSwitch) Subnets() (subnets []topology.Subnet, err error) {
	return subnets, v.part("subnets", &subnets)
}

// SubnetsAsWritten is the file's subnets judged by their shape alone, for what replaces them.
func (v *VSwitch) SubnetsAsWritten() (subnets []topology.Subnet, err error) {
	if err := topology.CheckShape(v.rel, v.file.Content(), "subnets"); err != nil {
		return nil, err
	}
	if err := v.root.Get("subnets").Decode(&subnets); err != nil {
		return nil, fmt.Errorf("%s: %w", v.rel, err)
	}
	return subnets, nil
}

// Clusters is the names of the clusters on the vSwitch, sorted.
func (v *VSwitch) Clusters() ([]string, error) {
	blocks, err := v.blocks()
	return slices.Sorted(maps.Keys(blocks)), err
}

// Blocks is the cluster's address blocks as CIDRs, in file order.
func (v *VSwitch) Blocks(cluster string) ([]string, error) {
	all, err := v.blocks()
	var cidrs []string
	for _, b := range all[cluster] {
		cidrs = append(cidrs, b.CIDR())
	}
	return cidrs, err
}

// Hosts is the hosts of the vSwitch's clusters, sorted by name, each with the named fields of its file. Check refuses
// once a file read here changed, and Save does not: nothing it writes comes from them.
func (v *VSwitch) Hosts(fields ...string) ([]topology.Host, error) {
	clusters, err := v.Clusters()
	if err != nil {
		return nil, err
	}
	listed := map[string]bool{}
	for _, name := range clusters {
		c, err := v.project.Cluster(name)
		if err != nil {
			return nil, err
		}
		v.placed[c.path] = c.Topology()
		stated, err := c.Read("hosts")
		if err != nil {
			return nil, err
		}
		for _, host := range stated.Hosts {
			listed[host] = true
		}
	}
	var hosts []topology.Host
	for _, name := range slices.Sorted(maps.Keys(listed)) {
		h, err := v.project.Host(name)
		if err != nil {
			return nil, err
		}
		v.placed[h.path] = h.was
		stated, err := h.Read(fields...)
		if err != nil {
			return nil, err
		}
		hosts = append(hosts, stated)
	}
	return hosts, nil
}

// blocks is the address blocks of each cluster on the vSwitch.
func (v *VSwitch) blocks() (map[string][]topology.AddressBlock, error) {
	var clusters map[string]vSwitchCluster
	if err := v.part("clusters", &clusters); err != nil {
		return nil, err
	}
	blocks := map[string][]topology.AddressBlock{}
	for name, on := range clusters {
		blocks[name] = on.Addresses
	}
	return blocks, nil
}

// WarnUnused records the faults in the named parts, and unknown fields, which the command does not use.
func (v *VSwitch) WarnUnused(parts ...string) {
	for _, part := range parts {
		v.project.unused(v.rel, topology.CheckParts(v.rel, v.file.Content(), part))
	}
	v.project.unused(v.rel, topology.CheckKnownFields(v.rel, v.file.Content()))
}

// CheckConflicts refuses the ID, the VLAN or a listed cluster that another vSwitch has, 0 being none; what it read is guarded.
func (v *VSwitch) CheckConflicts(id, vlan int) error {
	read, clusters := reads{}, slices.Sorted(maps.Keys(v.listed()))
	load := topology.OtherVSwitches
	if vlan == 0 && len(clusters) == 0 {
		load = topology.OtherVSwitchIDs
	}
	others, err := load(read.file, v.project.root, v.name)
	if err != nil {
		return err
	}
	v.project.warnOfVSwitches(read, others)
	maps.Copy(v.read, read)
	return topology.CheckConflicts(others, id, vlan, clusters)
}

// MovedTable is a subnet whose routing table changes.
type MovedTable struct {
	Subnet   string
	From, To int
}

// NetworkChange is what setting a vSwitch's VLAN and subnets does.
type NetworkChange struct {
	VLANWas, VLAN   int
	SubnetsWere     []topology.Subnet
	Subnets         []topology.Subnet
	SubnetsReplaced bool
	Moved           []MovedTable
}

// Changed says the file is to be written for the change.
func (c NetworkChange) Changed() bool { return c.SubnetsReplaced || c.VLAN != c.VLANWas }

// SetNetwork sets the VLAN and the routed subnets, keeping the order of those the file has, unless an address rule breaks.
func (v *VSwitch) SetNetwork(vlan int, routed []topology.Subnet) (NetworkChange, error) {
	was, err := v.VLAN()
	if err != nil {
		return NetworkChange{}, err
	}
	had, err := v.SubnetsAsWritten()
	if err != nil {
		return NetworkChange{}, err
	}
	blocks, err := v.blocks()
	if err != nil {
		return NetworkChange{}, err
	}
	if err := topology.CheckVSwitchAddresses(v.name, routed, blocks); err != nil {
		return NetworkChange{}, err
	}
	change := NetworkChange{VLANWas: was, VLAN: vlan, SubnetsWere: had, Subnets: topology.KeepOrder(had, routed)}
	change.SubnetsReplaced = !slices.EqualFunc(change.Subnets, had, func(a, b topology.Subnet) bool { return a.CIDR() == b.CIDR() && a.Gateway == b.Gateway })
	old, next := topology.RoutingTables(had), topology.RoutingTables(change.Subnets)
	for _, s := range change.Subnets {
		if key := s.CIDR(); old[key] != 0 && old[key] != next[key] {
			change.Moved = append(change.Moved, MovedTable{key, old[key], next[key]})
		}
	}
	changes, err := updateVSwitch(v, nil, func(n *vSwitchNetwork) error {
		if vlan != was {
			n.VLAN = &vlan
		}
		if change.SubnetsReplaced {
			n.Subnets = change.Subnets
		}
		return nil
	})
	if err != nil {
		return NetworkChange{}, err
	}
	if len(changes) > 0 {
		_, err = v.text()
	}
	return change, err
}

// SetID binds the vSwitch to the provider's ID; a binding is never replaced by another.
func (v *VSwitch) SetID(id int) error {
	was, err := v.ID()
	if err != nil {
		return err
	}
	if id <= 0 || was != 0 && was != id {
		return fmt.Errorf("invalid binding %d for %s", id, v.name)
	}
	if was != id {
		_, err = updateVSwitch(v, nil, func(b *vSwitchBinding) error {
			b.ProviderID = &id
			return nil
		})
	}
	return err
}

// CheckBinding is Check for a vSwitch the provider has yet to make, with what Save would refuse once its ID is set.
func (v *VSwitch) CheckBinding() error {
	if err := v.SetID(1); err != nil {
		return err
	}
	_, err := v.text()
	_, _ = yamledit.Update(v.root, nil, func(b *vSwitchBinding) error {
		b.ProviderID = nil
		return nil
	})
	delete(v.changed, "provider_id")
	if err != nil {
		return err
	}
	return v.Check()
}

// Check is what Save and Delete refuse, without writing the file, and a change of what Hosts read.
func (v *VSwitch) Check() error {
	if err := v.placed.unchanged(); err != nil {
		return err
	}
	if v.saved {
		return v.read.unchanged()
	}
	if len(v.changed) > 0 {
		if _, err := v.text(); err != nil {
			return err
		}
	} else if err := v.read.unchanged(); err != nil {
		return err
	}
	return v.file.Prepare()
}

// Save writes the changed file; with nothing changed it writes nothing.
func (v *VSwitch) Save() error {
	if len(v.changed) == 0 {
		return nil
	}
	text, err := v.text()
	if err != nil {
		return err
	}
	if err := v.file.Write(text); err != nil {
		return err
	}
	v.read[v.Path()] = text
	v.saved, v.changed = true, map[string]bool{}
	return nil
}

// Delete removes the file, unless it changed since it was read.
func (v *VSwitch) Delete() error {
	if err := v.Check(); err != nil {
		return err
	}
	return v.file.Remove()
}

// text is the changed file, when it passes the rules of the changed parts and no file it was decided from changed.
func (v *VSwitch) text() ([]byte, error) {
	text, err := v.yaml.Bytes()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", v.rel, err)
	}
	if err := topology.CheckParts(v.rel, text, slices.Sorted(maps.Keys(v.changed))...); err != nil {
		return nil, err
	}
	// A network or ID that the provider gives is a repair, so an unknown field does not stop it.
	if v.changed["clusters"] {
		if err := topology.CheckKnownFields(v.rel, text); err != nil {
			return nil, err
		}
	}
	if err := v.file.Unchanged(); err != nil {
		return nil, err
	}
	return text, v.read.unchanged()
}

func (r reads) unchanged() error {
	for path, was := range r {
		now, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(now, was) {
			return errors.Join(fmt.Errorf("%s changed during operation", path), err)
		}
	}
	return nil
}

// NewVSwitch is a vSwitch's starter file, to be saved.
type NewVSwitch struct {
	path string
	text []byte
}

// AddVSwitch plans the file of a new vSwitch; a VLAN of 0 takes the lowest no vSwitch has.
func (p *Project) AddVSwitch(spec project.VSwitch) (*NewVSwitch, error) {
	if err := topology.CheckNewVSwitch(spec.Name, spec.VLAN, spec.Clusters); err != nil {
		return nil, err
	}
	if err := topology.CheckSubnets(spec.Subnets); err != nil {
		return nil, err
	}
	read := reads{}
	for _, c := range spec.Clusters {
		if _, err := topology.ReadClusterFrom(read.file, p.root, c); err != nil {
			return nil, err
		}
	}
	others, err := topology.OtherVSwitches(read.file, p.root, "")
	if err != nil {
		return nil, err
	}
	if spec.VLAN, err = topology.PlaceVSwitch(others, spec.Name, spec.ID, spec.VLAN, spec.Clusters); err != nil {
		return nil, err
	}
	text, err := project.VSwitchText(spec)
	if err != nil {
		return nil, err
	}
	p.warnOfClusters(read, spec.Clusters)
	p.warnOfVSwitches(read, others)
	return &NewVSwitch{path: topology.VSwitchFile(p.root, spec.Name), text: text}, nil
}

// Save writes the file, which must not exist yet, and gives its path.
func (n *NewVSwitch) Save() (string, error) { return n.path, project.WriteNew(n.path, n.text) }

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
		prefix, isWhole := topology.WholeNumber(a["prefix"])
		if !isText || err != nil || !ip.Is4() || !isWhole || prefix < 0 || prefix > 32 {
			return nil, false
		}
		blocks = append(blocks, fmt.Sprintf("%s/%d", text, prefix))
	}
	return blocks, true
}

// Unjoined is those of the clusters that have VMs on two hosts and are on no vSwitch; with a file that can't be read it names none.
func (p *Project) Unjoined(clusters []string) []string {
	names, err := p.VSwitches()
	if err != nil {
		return nil
	}
	switches, err := p.wholeVSwitches(names)
	if err != nil {
		return nil
	}
	var read []topology.Cluster
	for _, name := range clusters {
		if c, err := topology.ReadCluster(p.root, name); err == nil {
			read = append(read, c)
		}
	}
	var unjoined []string
	// Without hosts, only the rule on joining can fault.
	for _, fault := range topology.CheckVMs(nil, read, switches, true) {
		unjoined = append(unjoined, fault.Clusters...)
	}
	return unjoined
}
