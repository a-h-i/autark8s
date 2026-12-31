// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// Cluster is a cluster's topology file and its folders under kubernetes/ and talos/, held to be changed and saved.
type Cluster struct {
	project *Project
	name    string
	path    string // of the topology file
	rel     string // the same, relative to the project
	files   *Files
	parts   map[string]bool // the top-level fields of the topology file that were changed
}

// Cluster reads the cluster's topology file, and refuses a wrong name and what is not one YAML document.
func (p *Project) Cluster(name string) (*Cluster, error) {
	c := p.newCluster(name)
	raw, err := topology.ReadClusterText(c.files.Text, p.root, name)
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

// newCluster is the cluster of that name before its files are read.
func (p *Project) newCluster(name string) *Cluster {
	return &Cluster{
		project: p, name: name, path: topology.ClusterFile(p.root, name),
		rel: filepath.ToSlash(topology.ClusterFile("", name)), files: p.NewFiles(), parts: map[string]bool{},
	}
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

// Name is the name of the cluster.
func (c *Cluster) Name() string { return c.name }

// Topology is the text of the topology file, with the changes that are not saved yet.
func (c *Cluster) Topology() []byte { return c.files.held[c.path].now }

// Files are the files of the cluster that were read, with the changes that Save writes; what follows from them is planned there too.
func (c *Cluster) Files() *Files { return c.files }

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
	c.files.Put(c.path, text)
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
func (c *Cluster) Placed() (topology.Cluster, error) { return c.Read("hosts", "node_pools") }

// RemoveHost takes the host out of the cluster: each of its VMs that moves names gets the host given there, which joins the
// cluster's hosts, and each other one is dropped, with a node pool that is left without VMs. A cluster left without any is refused.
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
	planned := c.files.Changes()
	return len(planned.Created)+len(planned.Removed) == 0 && slices.Equal(planned.Changed, []string{c.path}) && (c.parts["hosts"] || c.parts["node_pools"]) && !c.parts["telemetry"]
}

// AddComponent adds a component of the platform, and says what a person does next. A cluster that has it stays as it is.
func (c *Cluster) AddComponent(name string) (component.Guidance, error) {
	found, _ := component.Find(name)
	stated, err := c.Read(found.Reads...)
	if err != nil {
		return component.Guidance{}, err
	}
	ingest := func() (project.Ingest, error) {
		settings, err := c.project.Settings()
		if err != nil {
			return project.Ingest{}, err
		}
		return settings.Ingest()
	}
	files, err := project.AddComponent(c.files.Text, c.project.root, stated, ingest, name)
	if err != nil {
		return component.Guidance{}, err
	}
	for _, file := range files.Starters {
		c.files.Put(file.Path, file.Text)
	}
	for _, file := range files.Lists {
		c.files.Put(file.Path, file.Text)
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
	c.files.Put(file.Path, file.Text)
	return nil
}

// Save writes what is planned, as Files.Save does, once Check has passed.
func (c *Cluster) Save() (Saved, error) {
	if err := c.Check(); err != nil {
		return Saved{}, err
	}
	return c.files.Save()
}

// Check is what Save refuses, without writing: an unknown field of the topology file, a changed one that breaks a rule, and what
// Files.Check refuses.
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
	return c.files.Check()
}
