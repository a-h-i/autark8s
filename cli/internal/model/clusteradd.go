// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// NewCluster is a new cluster with every part of it but its secrets, to be saved.
type NewCluster struct {
	spec    project.NewCluster
	cluster *Cluster
	used    *Resolved
	// stateDefault says the cluster's state backend becomes the project's default.
	stateDefault bool
}

// ClusterAdded is what saving a new cluster wrote.
type ClusterAdded struct {
	// Created lists every file of the cluster written, in order.
	Created []string
	// DeployKey is the public half of Flux's deploy key, for the Git host.
	DeployKey string
	// Skeletons lists the secrets files written with empty values, for a person to fill in.
	Skeletons []string
	// StateDefault says the cluster's state backend became the project's default.
	StateDefault bool
}

// Entailed is the files that follow from a cluster's topology, planned and not yet written.
type Entailed interface {
	// Paths are the files Write creates, changes or removes, relative to the project's root.
	Paths() []string
	Write(ctx context.Context, env tool.Env) error
}

// AddCluster plans a new cluster, and refuses what Resolve refuses of one that is there. A state backend that the spec leaves empty
// is the project's default. An artifact is verified only once everything else has passed.
func (p *Project) AddCluster(spec project.NewCluster, verify project.ArtifactVerifier) (*NewCluster, error) {
	settings, err := p.Settings()
	if err != nil {
		return nil, err
	}
	keys, err := settings.Keys()
	if err != nil {
		return nil, err
	}
	if err := spec.Topology.CheckNewCluster(p.root, keys); err != nil {
		return nil, err
	}
	name := spec.Topology.Name
	n := &NewCluster{cluster: p.newCluster(name)}
	used, err := settings.forClusters(n.cluster.files.Text)
	if err != nil {
		return nil, err
	}
	if _, err := used.Ingest.Address(used.DNS.Infra.Zone); err != nil {
		return nil, err
	}
	if err := used.DNS.CheckInfraName(name, spec.Topology.APIHostname); err != nil {
		return nil, err
	}
	if current, err := project.SOPSIsCurrent(p.root, keys); err != nil {
		return nil, err
	} else if !current {
		return nil, fmt.Errorf("%s is not what %s says: run `autark8s secret sync` first", project.SOPSFile, project.File)
	}
	spec.Topology.Issuers = used.Certificates.Names()
	// The cluster's age key is made with its secrets, which nothing is refused after.
	if err := settings.SetClusterKey(name, project.StandInAgeKey); err != nil {
		return nil, err
	}
	if n.stateDefault, err = settings.stateFor(&spec.Tofu); err != nil {
		return nil, err
	}
	if err := n.cluster.start(spec.Topology); err != nil {
		return nil, err
	}
	if n.used, err = n.cluster.Resolve(); err != nil {
		return nil, err
	}
	if n.spec, err = spec.Pinned(verify); err != nil {
		return nil, err
	}
	files, err := n.spec.Files(p.root, n.used.Cluster)
	if err != nil {
		return nil, err
	}
	n.put(files)
	return n, nil
}

// stateFor gives the root the project's default state backend when it has none, and else makes its own the default of a project
// without one, which it reports.
func (s *Settings) stateFor(root *project.TofuRoot) (becomesDefault bool, err error) {
	stated, err := s.DefaultState()
	switch {
	case err != nil:
		return false, err
	case stated != nil:
		if root.State.Empty() {
			root.State = *stated
		}
		return false, nil
	case root.State.Empty():
		return false, fmt.Errorf("no state backend: give the cluster's, or set state.default in %s", project.File)
	}
	return true, s.SetDefaultState(root.State)
}

// start plans the topology file of a cluster that has none.
func (c *Cluster) start(spec project.Cluster) error {
	h, err := c.project.Host(spec.Hosts[0])
	if err != nil {
		return err
	}
	first, err := h.Read("storage")
	if err != nil {
		return err
	}
	others, err := c.others()
	if err != nil {
		return err
	}
	taken := map[int]string{}
	for _, other := range others {
		taken[other.ID] = other.Name
	}
	text, err := spec.Text(first.VolumeGroups, taken)
	if err != nil {
		return err
	}
	c.files.Put(c.path, text)
	return nil
}

func (n *NewCluster) put(files []project.FileText) {
	for _, file := range files {
		n.cluster.files.Put(file.Path, file.Text)
	}
}

// Save makes the cluster's secrets and writes all of it: its files, its age key in the project file, .sops.yaml, and then what entail
// plans from the cluster. It writes all of it or nothing.
func (n *NewCluster) Save(ctx context.Context, env tool.Env, entail func(used *Resolved) (Entailed, error)) (added ClusterAdded, err error) {
	root, files := n.cluster.project.root, n.cluster.files
	settings, err := n.cluster.project.Settings()
	if err != nil {
		return added, err
	}
	if err := errors.Join(settings.checkUnchanged(), files.Check()); err != nil {
		return added, err
	}
	made, err := n.spec.Secrets(ctx, env)
	if err != nil {
		return added, err
	}
	n.put(made.Files)
	if err := settings.SetClusterKey(n.cluster.name, made.AgeKey); err != nil {
		return added, err
	}

	var before []snapshot
	defer func() {
		if err == nil {
			return
		}
		added = ClusterAdded{}
		var undo error
		for i := len(before) - 1; i >= 0; i-- {
			undo = errors.Join(undo, before[i].restore())
		}
		if undo != nil {
			err = errors.Join(err, fmt.Errorf("undo: %w", undo))
		}
	}()
	hold := func(paths ...string) error {
		held, err := keep(root, paths)
		before = append(before, held)
		return err
	}

	if err := hold(project.ClusterPaths(root, n.cluster.name)...); err != nil {
		return added, err
	}
	saved, err := files.Save()
	if err != nil {
		return added, err
	}
	if err := hold(filepath.Join(root, project.SOPSFile)); err != nil {
		return added, err
	}
	err = settings.save(func() {
		before = append(before, snapshot{root: root, paths: []string{settings.path}, content: map[string][]byte{settings.path: settings.raw}})
	})
	if err != nil {
		return added, err
	}
	before[len(before)-1].wrote = map[string][]byte{settings.path: settings.raw}
	files.hold(settings.path, settings.raw)
	keys, err := settings.Keys()
	if err != nil {
		return added, err
	}
	if _, err := project.RenderSOPS(root, keys); err != nil {
		return added, err
	}
	entailed, err := entail(n.used)
	if err != nil {
		return added, err
	}
	var paths []string
	for _, rel := range entailed.Paths() {
		paths = append(paths, filepath.Join(root, rel))
	}
	if err := hold(paths...); err != nil {
		return added, err
	}
	added = ClusterAdded{Created: saved.Created, DeployKey: made.DeployKey, Skeletons: made.Skeletons, StateDefault: n.stateDefault}
	return added, entailed.Write(ctx, env)
}
