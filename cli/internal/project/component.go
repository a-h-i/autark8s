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
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// DNSDocs is the page that says how a project states its DNS.
var DNSDocs = release.DocsURL("") + "/project/dns/#the-clusters-records-and-certificates"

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
	// Guidance is what a person does next; its paths are relative to the project.
	component.Guidance
}

// AddComponent adds a component of the platform to a cluster's layers in the project at root. The
// cluster's folder under kubernetes/ must exist. A cluster that already has it is left as it is.
func AddComponent(root, cluster, name string) (Added, error) {
	if component.Removed(name) {
		return Added{}, fmt.Errorf("%s is not offered: state `dns` in autark8s.yaml, and `autark8s cluster sync` makes the cluster's external-dns and DNS-01 issuer through its writer file (%s)", name, DNSDocs)
	}
	c, ok := component.Find(name)
	if !ok {
		return Added{}, fmt.Errorf("no component %q; there are:\n  %s", name, strings.Join(Components(), "\n  "))
	}
	dir := topology.KubernetesDir(root, cluster)
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return Added{}, fmt.Errorf("the project has no kubernetes folder for cluster %s (%s)", cluster, dir)
	} else if err != nil {
		return Added{}, err
	}
	if err := checkFits(root, cluster, c); err != nil {
		return Added{}, err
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
		entry := topology.EntryFile(root, cluster)
		n, err := addFluxComponents(entry, c.Flux)
		if err != nil {
			return added, err
		}
		if n > 0 {
			added.Changed = append(added.Changed, entry)
		}
	}
	added.Guidance = c.Guidance(about)
	return added, nil
}

// checkFits refuses a cluster that cannot take the component: it fails Requires, has a component
// the new one conflicts with, or lacks one it needs.
func checkFits(root, cluster string, c component.Component) error {
	if c.Requires != nil {
		if err := c.Requires(root, cluster); err != nil {
			return err
		}
	}
	dir := topology.KubernetesDir(root, cluster)
	if err := checkHas(dir, c.Name, c.ConflictsWith, false, func(other string) error {
		return fmt.Errorf("%s has %s, and a cluster has one of the two: remove its entries first", cluster, other)
	}); err != nil {
		return err
	}
	return checkHas(dir, c.Name, c.Needs, true, func(other string) error {
		return fmt.Errorf("%s needs %s: add it to %s first", c.Name, other, cluster)
	})
}

// checkHas returns refuse(name) for the first of names whose presence in dir differs from want.
func checkHas(dir, of string, names []string, want bool, refuse func(name string) error) error {
	for _, name := range names {
		o, ok := component.Find(name)
		if !ok {
			return fmt.Errorf("component %s names %s, which does not exist", of, name)
		}
		has, err := hasComponent(dir, o)
		if err != nil {
			return err
		}
		if has != want {
			return refuse(name)
		}
	}
	return nil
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
