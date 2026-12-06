// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Components lists the components a cluster can add, each with its summary.
func Components() []string {
	var out []string
	for _, c := range component.List() {
		out = append(out, c.Name+"  "+c.Summary)
	}
	return out
}

// Added is what adding a component did.
type Added struct {
	// Changed are the files it added entries to; empty when the cluster already had the component.
	Changed []string
	// Created are the starter files it wrote, which the cluster owns from then on.
	Created []string
	// Secrets are the encrypted files a person adds, with their paths in the project.
	Secrets []component.Secret
	// Changes are the values a person changes, with their paths in the project.
	Changes []component.Change
	// Next is what is left to do.
	Next string
}

// AddComponent adds a component of the platform to a cluster's layers in the project at root. The
// cluster's folder under kubernetes/ must exist. A cluster that already has it is left as it is.
func AddComponent(root, cluster, name string) (Added, error) {
	c, ok := component.Find(name)
	if !ok {
		return Added{}, fmt.Errorf("no component %q; there are:\n  %s", name, strings.Join(Components(), "\n  "))
	}
	dir := filepath.Join(root, "kubernetes", cluster)
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return Added{}, fmt.Errorf("the project has no kubernetes folder for cluster %s (%s)", cluster, dir)
	} else if err != nil {
		return Added{}, err
	}
	if c.Requires != nil {
		if err := c.Requires(root, cluster); err != nil {
			return Added{}, err
		}
	}
	for _, other := range c.ConflictsWith {
		o, ok := component.Find(other)
		if !ok {
			return Added{}, fmt.Errorf("component %s names %s, which does not exist", name, other)
		}
		if has, err := hasComponent(dir, o); err != nil {
			return Added{}, err
		} else if has {
			return Added{}, fmt.Errorf("%s has %s, and a cluster has one of the two: remove its entries first", cluster, other)
		}
	}
	for _, other := range c.Needs {
		o, ok := component.Find(other)
		if !ok {
			return Added{}, fmt.Errorf("component %s names %s, which does not exist", name, other)
		}
		if has, err := hasComponent(dir, o); err != nil {
			return Added{}, err
		} else if !has {
			return Added{}, fmt.Errorf("%s needs %s: add it to %s first", name, other, cluster)
		}
	}
	clusters, err := topology.Clusters(root)
	if err != nil {
		return Added{}, err
	}
	about := component.Project{Cluster: cluster, Clusters: clusters}
	var added Added
	for _, starter := range c.Starters {
		folder := filepath.Join(dir, filepath.FromSlash(starter.To))
		if _, err := os.Stat(folder); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return added, err
		}
		files, err := starter.Files(about)
		if err != nil {
			return added, err
		}
		paths := make([]string, 0, len(files))
		for path := range files {
			paths = append(paths, path)
		}
		sort.Strings(paths)
		for _, path := range paths {
			if err := writeNew(filepath.Join(folder, path), files[path]); err != nil {
				return added, err
			}
			added.Created = append(added.Created, filepath.Join(folder, path))
		}
	}
	layers := make([]string, 0, len(c.Entries))
	for layer := range c.Entries {
		layers = append(layers, layer)
	}
	sort.Strings(layers)
	for _, layer := range layers {
		path := filepath.Join(dir, layer, "kustomization.yaml")
		n, err := kustomization.Add(path, c.Entries[layer])
		if err != nil {
			return added, err
		}
		if n > 0 {
			added.Changed = append(added.Changed, path)
		}
	}
	if len(c.Flux) > 0 {
		entry := filepath.Join(dir, cluster+".autark8s.yaml")
		n, err := addFluxComponents(entry, c.Flux)
		if err != nil {
			return added, err
		}
		if n > 0 {
			added.Changed = append(added.Changed, entry)
		}
	}
	added.Next = strings.ReplaceAll(c.Next, "%s", cluster)
	for _, s := range c.Secrets {
		s.File = filepath.Join("kubernetes", cluster, s.File)
		s.Keys = strings.ReplaceAll(s.Keys, "%tenants", strings.Join(about.Tenants(), " "))
		added.Secrets = append(added.Secrets, s)
	}
	for _, ch := range c.Changes {
		ch.File = strings.ReplaceAll(ch.File, "%s", cluster)
		added.Changes = append(added.Changes, ch)
	}
	return added, nil
}

// hasComponent says whether the cluster in dir has every entry of the component.
func hasComponent(dir string, c component.Component) (bool, error) {
	for layer, entries := range c.Entries {
		if c.Mark != "" && layer != c.Mark {
			continue
		}
		has, err := kustomization.Has(filepath.Join(dir, layer, "kustomization.yaml"), entries)
		if err != nil || !has {
			return false, err
		}
	}
	return true, nil
}
