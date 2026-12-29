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
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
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

// AddComponent adds a component of the platform to a cluster's layers in the project at root. The cluster
// needs its topology file and its folder under kubernetes/. A cluster that already has it is left as it is.
func AddComponent(root, cluster, name string) (Added, error) {
	if fact, ok := component.Removed(name); ok {
		return Added{}, fmt.Errorf("%s is not offered: %s", name, instead(fact, cluster))
	}
	c, ok := component.Find(name)
	if !ok {
		return Added{}, fmt.Errorf("no component %q; there are:\n  %s", name, strings.Join(Components(), "\n  "))
	}
	if _, err := topology.ReadCluster(root, cluster); err != nil {
		return Added{}, err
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
	if name == "app:lgtm" {
		if err := topology.CheckFiles(root, topology.ClusterKind); err != nil {
			return Added{}, err
		}
		if err := checkIngestCluster(root, cluster); err != nil {
			return Added{}, err
		}
	}
	layers := make([]string, 0, len(c.Entries))
	for layer := range c.Entries {
		layers = append(layers, layer)
	}
	sort.Strings(layers)
	// Every layer is checked before the first write, so one that can't take its entries leaves nothing behind.
	for _, layer := range layers {
		if err := checkLayer(filepath.Join(dir, layer, "kustomization.yaml"), c.Entries[layer]); err != nil {
			return Added{}, err
		}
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

// instead says how a project gets what a component that left the catalogue gave the cluster.
func instead(fact component.Fact, cluster string) string {
	switch fact {
	case component.Ingest:
		return "state where the project's telemetry goes with `autark8s observability set`, and `autark8s cluster sync` gives each cluster's Alloy its writer"
	case component.Signals:
		return fmt.Sprintf("run `autark8s cluster signal add %s traces`", cluster)
	case component.SelfSigned:
		return fmt.Sprintf("list `selfsigned` under `certificates.issuers` in `topology/clusters/%s.yaml` (or run `autark8s update`), and `autark8s cluster sync` renders it", cluster)
	}
	return fmt.Sprintf("state `dns` in autark8s.yaml, and `autark8s cluster sync` makes the cluster's external-dns and DNS-01 issuer through its writer file (%s)", DNSDocs)
}

// checkIngestCluster refuses a cluster that is not the project's ingest: LGTM's listener and certificate take the ingest's name.
func checkIngestCluster(root, cluster string) error {
	ingest, err := ReadIngest(root)
	if err != nil {
		return err
	}
	if ingest.Cluster != cluster {
		return fmt.Errorf("%s is not the cluster of observability.ingest in %s, whose name LGTM's listener and certificate take: run `autark8s observability set --cluster %s` first", cluster, File, cluster)
	}
	return nil
}

// checkFits refuses a cluster that cannot take the component: it fails Requires, or lacks a component the new one needs.
func checkFits(root, cluster string, c component.Component) error {
	if c.Requires != nil {
		if err := c.Requires(root, cluster); err != nil {
			return err
		}
	}
	dir := topology.KubernetesDir(root, cluster)
	for _, name := range c.Needs {
		o, ok := component.Find(name)
		if !ok {
			return fmt.Errorf("component %s names %s, which does not exist", c.Name, name)
		}
		has, err := hasComponent(dir, o)
		if err != nil {
			return err
		}
		if !has {
			return fmt.Errorf("%s needs %s: add it to %s first", c.Name, name, cluster)
		}
	}
	return nil
}

// checkLayer refuses a kustomization that the entries can't be added to, and writes nothing.
func checkLayer(path string, entries []kustomization.Entry) error {
	if _, err := kustomization.Has(path, entries); err != nil {
		return err
	}
	docs, err := yamledit.Read(path)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if _, err := yamledit.EnsureSeq(docs[0].Content[0], e.List); err != nil {
			return fmt.Errorf("%s: %w", path, err)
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
