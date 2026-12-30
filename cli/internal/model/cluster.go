// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/atomicfile"
	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// Cluster is a cluster's topology file and its folders under kubernetes/ and talos/, held to be changed and saved.
type Cluster struct {
	project *Project
	name    string
	path    string               // of the topology file
	rel     string               // the same, relative to the project
	read    map[string]*heldText // the files that were read, by path
	changed []string             // the paths of those to be replaced
	created []project.FileText
	parts   map[string]bool // the top-level fields of the topology file that were changed
}

// heldText is a file's text as it was read, and as it is to be.
type heldText struct{ was, now []byte }

// Cluster reads the cluster's topology file, and refuses a wrong name and what is not one YAML document.
func (p *Project) Cluster(name string) (*Cluster, error) {
	c := &Cluster{
		project: p, name: name, path: topology.ClusterFile(p.root, name),
		rel: filepath.ToSlash(topology.ClusterFile("", name)), read: map[string]*heldText{}, parts: map[string]bool{},
	}
	raw, err := topology.ReadClusterText(c.text, p.root, name)
	if err != nil {
		return nil, err
	}
	if _, err := c.Read(); err != nil {
		return nil, err
	}
	_, fault := topology.Validate(c.rel, raw)
	p.unused(c.rel, fault)
	return c, nil
}

// WholeCluster is Cluster for a command that uses the whole topology file: it refuses any fault in it.
func (p *Project) WholeCluster(name string) (*Cluster, error) {
	c, err := p.Cluster(name)
	if err != nil {
		return nil, err
	}
	if _, err := topology.Validate(c.rel, c.Topology()); err != nil {
		return nil, err
	}
	return c, nil
}

// Read gives what the named top-level fields of the topology file state, and refuses a fault in them.
func (c *Cluster) Read(fields ...string) (topology.Cluster, error) {
	return topology.ClusterParts(c.rel, c.Topology(), fields...)
}

// Topology is the text of the topology file, with the changes that are not saved yet.
func (c *Cluster) Topology() []byte { return c.read[c.path].now }

// text gives the file at path, which is read once, with the changes that are not saved yet.
func (c *Cluster) text(path string) ([]byte, error) {
	if held, ok := c.read[path]; ok {
		return held.now, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c.read[path] = &heldText{raw, raw}
	return raw, nil
}

// change plans the text of a file that was read.
func (c *Cluster) change(path string, text []byte) {
	held := c.read[path]
	if bytes.Equal(held.now, text) {
		return
	}
	held.now = text
	if !slices.Contains(c.changed, path) {
		c.changed = append(c.changed, path)
	}
}

// create plans a new file, once.
func (c *Cluster) create(file project.FileText) {
	if !slices.ContainsFunc(c.created, func(f project.FileText) bool { return f.Path == file.Path }) {
		c.created = append(c.created, file)
	}
}

// SignalChange is what adding signals to a cluster's list, or removing them, did.
type SignalChange struct {
	Was, Is  []string // the signals the cluster sends, before and after
	Changed  []string // the names added or removed
	NoChange []string // the names that were listed already, or not listed
}

// AddSignals puts each signal the cluster does not list after those it lists.
func (c *Cluster) AddSignals(names ...string) (SignalChange, error) {
	return c.changeSignals(names, false, func(root *yamledit.Node, name string) {
		root.Append(name, "telemetry", "signals")
	})
}

// RemoveSignals takes each listed signal out; without its last one the list stays, empty.
func (c *Cluster) RemoveSignals(names ...string) (SignalChange, error) {
	return c.changeSignals(names, true, func(root *yamledit.Node, name string) {
		for _, item := range root.Get("telemetry", "signals").Items() {
			if listed, _ := item.Text(); listed == name {
				item.Remove()
			}
		}
	})
}

// changeSignals runs edit for each of the names whose being listed is as said.
func (c *Cluster) changeSignals(names []string, listed bool, edit func(root *yamledit.Node, name string)) (SignalChange, error) {
	var done SignalChange
	if err := topology.CheckSignals(names); err != nil {
		return done, err
	}
	var err error
	if done.Was, err = c.signals(); err != nil {
		return done, err
	}
	for _, name := range names {
		switch {
		case slices.Contains(done.Changed, name) || slices.Contains(done.NoChange, name):
		case slices.Contains(done.Was, name) == listed:
			done.Changed = append(done.Changed, name)
		default:
			done.NoChange = append(done.NoChange, name)
		}
	}
	if len(done.Changed) > 0 {
		err := c.edit(func(root *yamledit.Node) {
			for _, name := range done.Changed {
				edit(root, name)
			}
		}, "telemetry")
		if err != nil {
			return done, err
		}
	}
	done.Is, err = c.signals()
	return done, err
}

// edit plans a change of the named top-level fields of the topology file.
func (c *Cluster) edit(change func(root *yamledit.Node), parts ...string) error {
	file, err := yamledit.Parse(c.Topology())
	if err != nil {
		return fmt.Errorf("%s: %w", c.rel, err)
	}
	change(file.Docs()[0])
	text, err := file.Bytes()
	if err != nil {
		return fmt.Errorf("%s: %w", c.rel, err)
	}
	c.change(c.path, text)
	for _, part := range parts {
		c.parts[part] = true
	}
	return nil
}

func (c *Cluster) signals() ([]string, error) {
	stated, err := c.Read("telemetry")
	if err != nil {
		return nil, err
	}
	return stated.Signals()
}

// AddRetention states how long each of the signals is kept, and refuses one that has a period already.
func (c *Cluster) AddRetention(periods topology.Retention) error {
	stated, err := c.retention()
	if err != nil {
		return err
	}
	signals := slices.Sorted(maps.Keys(periods))
	for _, signal := range signals {
		if period, has := stated[signal]; has {
			return fmt.Errorf("%s: telemetry.retention.%s is %s already", c.rel, signal, period)
		}
	}
	err = c.edit(func(root *yamledit.Node) {
		for _, signal := range signals {
			root.Set(periods[signal], "telemetry", "retention", signal)
		}
	}, "telemetry")
	if err != nil {
		return err
	}
	_, err = c.retention()
	return err
}

func (c *Cluster) retention() (topology.Retention, error) {
	stated, err := c.Read("telemetry")
	if err != nil {
		return nil, err
	}
	return stated.Retention()
}

// Placed is the cluster's hosts and its VMs, each with its host; it refuses a fault in them.
func (c *Cluster) Placed() (topology.Cluster, error) {
	fields, err := c.placedFields()
	if err != nil {
		return topology.Cluster{}, err
	}
	return c.Read(fields...)
}

// placedFields is what Placed judges. This is the one place that passes the empty cluster a removal of its last host leaves,
// which `autark8s check` refuses.
func (c *Cluster) placedFields() ([]string, error) {
	file, err := yamledit.Parse(c.Topology())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c.rel, err)
	}
	root := file.Docs()[0]
	var pools map[string]any
	var hosts []any
	switch {
	case root.Get("node_pools").Decode(&pools) != nil || pools == nil || len(pools) > 0:
		return []string{"hosts", "node_pools"}, nil
	case root.Get("hosts").Decode(&hosts) != nil || hosts == nil || len(hosts) > 0:
		return []string{"hosts"}, nil
	}
	return nil, nil
}

// RemoveHost takes the host out of the cluster: each of its VMs that moves names gets the host given there, which joins the
// cluster's hosts, and each other one is dropped, with a node pool that is left without VMs.
func (c *Cluster) RemoveHost(host string, moves map[string]string) error {
	if _, err := c.Placed(); err != nil {
		return err
	}
	err := c.edit(func(root *yamledit.Node) {
		var pools map[string]struct {
			Nodes map[string]struct {
				Host string `yaml:"host"`
			} `yaml:"nodes"`
		}
		if root.Get("node_pools").Decode(&pools) != nil {
			return
		}
		var used []string
		for _, pool := range slices.Sorted(maps.Keys(pools)) {
			left := len(pools[pool].Nodes)
			for _, name := range slices.Sorted(maps.Keys(pools[pool].Nodes)) {
				node, on := root.Get("node_pools", pool, "nodes", name), pools[pool].Nodes[name].Host
				if on == host {
					on = moves[name]
				}
				switch {
				case on == "":
					node.Remove()
					left--
					continue
				case on != pools[pool].Nodes[name].Host:
					node.Set(on, "host")
				}
				used = append(used, on)
			}
			if left == 0 {
				root.Get("node_pools", pool).Remove()
			}
		}
		var listed []string
		for _, item := range root.Get("hosts").Items() {
			if name, _ := item.Text(); name != host {
				listed = append(listed, name)
				continue
			}
			item.Remove()
		}
		for _, name := range used {
			if !slices.Contains(listed, name) {
				root.Append(name, "hosts")
				listed = append(listed, name)
			}
		}
	}, "hosts", "node_pools")
	if err != nil {
		return fmt.Errorf("%s can't be edited: take %s out of it by hand, then run the command again; nothing was changed", c.rel, host)
	}
	_, err = c.Placed()
	return err
}

// onlyPlaced says that taking hosts out is all that was changed: a repair, which an unknown field does not stop.
func (c *Cluster) onlyPlaced() bool {
	return len(c.created) == 0 && slices.Equal(c.changed, []string{c.path}) && (c.parts["hosts"] || c.parts["node_pools"]) && !c.parts["telemetry"]
}

// AddComponent adds a component of the platform, and says what a person does next. A cluster that has it stays as it is.
func (c *Cluster) AddComponent(name string) (component.Guidance, error) {
	found, _ := component.Find(name)
	stated, err := c.Read(found.Reads...)
	if err != nil {
		return component.Guidance{}, err
	}
	files, err := project.AddComponent(c.text, c.project.root, stated, name)
	if err != nil {
		return component.Guidance{}, err
	}
	for _, file := range files.Starters {
		c.create(file)
	}
	for _, file := range files.Lists {
		c.change(file.Path, file.Text)
	}
	return files.Guidance, nil
}

// AddPatch adds a Talos config patch, which changes nothing until it is edited.
func (c *Cluster) AddPatch(patch project.Patch) error {
	stated, err := c.Read("node_pools")
	if err != nil {
		return err
	}
	file, err := patch.File(c.project.root, stated)
	if err != nil {
		return err
	}
	c.create(file)
	return nil
}

// Saved is the paths of the files a Save wrote.
type Saved struct{ Created, Changed []string }

// Save writes the new files and then the changed ones, once it has checked them all; with nothing changed it writes nothing.
// With an error, Saved is what it wrote before that.
func (c *Cluster) Save() (Saved, error) {
	var saved Saved
	if err := c.Check(); err != nil {
		return saved, err
	}
	for _, file := range c.created {
		if err := project.WriteNew(file.Path, file.Text); err != nil {
			return saved, err
		}
		saved.Created = append(saved.Created, file.Path)
	}
	for _, path := range c.changed {
		if err := replace(path, c.read[path].now); err != nil {
			return saved, err
		}
		saved.Changed = append(saved.Changed, path)
	}
	return saved, nil
}

// Check is what Save refuses, without writing: an unknown field of the topology file, a changed one that breaks a rule, two
// files to change that are one, and a file that changed since it was read.
func (c *Cluster) Check() error {
	if !c.onlyPlaced() {
		if err := topology.CheckKnownClusterFields(c.rel, c.Topology()); err != nil {
			return err
		}
	}
	if c.parts["telemetry"] {
		if _, err := c.signals(); err != nil {
			return err
		}
		if _, err := c.retention(); err != nil {
			return err
		}
	}
	for _, file := range c.created {
		if _, err := os.Lstat(file.Path); err == nil {
			return fmt.Errorf("%s: %w", file.Path, project.ErrExists)
		}
	}
	writes := map[string]string{}
	for _, path := range c.changed {
		target, err := filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		if other, twice := writes[target]; twice {
			return fmt.Errorf("%s and %s are the same file, and each needs its own change: make them two files", other, path)
		}
		writes[target] = path
	}
	for path, held := range c.read {
		now, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(now, held.was) {
			return errors.Join(fmt.Errorf("%s changed during operation", path), err)
		}
	}
	return nil
}

// replace writes text to the file at path, or the one it links to, whole and with the mode it has.
func replace(path string, text []byte) error {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	return atomicfile.Write(target, text, info.Mode().Perm())
}
