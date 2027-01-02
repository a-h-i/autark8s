// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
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

// FileText is a file and what it is to hold.
type FileText struct {
	Path string
	Text []byte
}

// ComponentFiles is what adding a component gives a cluster's files.
type ComponentFiles struct {
	// Starters are new files, which the cluster owns from then on.
	Starters []FileText
	// Lists are the files that list the component; one that lists it already has the text it had.
	Lists []FileText
	// Guidance is what a person does next; its paths are relative to the project.
	component.Guidance
}

// AddComponent plans adding a component of the platform to the cluster c of the project at root, whose folder under
// kubernetes/ must be there, and writes nothing. It takes each file it changes from read, and asks for the ingest to say how the cluster
// gets the LGTM that a component needs.
func AddComponent(read topology.Reader, root string, c topology.Cluster, ingest func() (Ingest, error), name string) (ComponentFiles, error) {
	if fact, ok := component.Removed(name); ok {
		return ComponentFiles{}, fmt.Errorf("%s is not offered: %s", name, instead(fact, c.Name))
	}
	added, ok := component.Find(name)
	if !ok {
		return ComponentFiles{}, fmt.Errorf("no component %q; there are:\n  %s", name, strings.Join(Components(), "\n  "))
	}
	dir := topology.KubernetesDir(root, c.Name)
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return ComponentFiles{}, fmt.Errorf("the project has no kubernetes folder for cluster %s (%s)", c.Name, dir)
	} else if err != nil {
		return ComponentFiles{}, err
	}
	if err := checkFits(read, root, c, added, ingest); err != nil {
		return ComponentFiles{}, err
	}
	about := component.Project{Cluster: c.Name}
	files := ComponentFiles{Guidance: added.Guidance(about)}
	var err error
	if files.Lists, err = listComponent(read, root, c.Name, added); err != nil {
		return ComponentFiles{}, err
	}
	for _, starter := range added.Starters {
		more, err := filesOfStarter(filepath.Join(dir, filepath.FromSlash(starter.To)), starter, about)
		if err != nil {
			return ComponentFiles{}, err
		}
		files.Starters = append(files.Starters, more...)
	}
	return files, nil
}

// listComponent gives the text of each file that lists the component, with its entries added.
func listComponent(read topology.Reader, root, cluster string, c component.Component) ([]FileText, error) {
	var lists []FileText
	for _, layer := range slices.Sorted(maps.Keys(c.Entries)) {
		path := filepath.Join(topology.KubernetesDir(root, cluster), layer, "kustomization.yaml")
		raw, err := read(path)
		if err != nil {
			return nil, err
		}
		text, err := kustomization.AddText(path, raw, c.Entries[layer])
		if err != nil {
			return nil, err
		}
		lists = append(lists, FileText{path, text})
	}
	if len(c.Flux) == 0 {
		return lists, nil
	}
	entry := topology.EntryFile(root, cluster)
	raw, err := read(entry)
	if err != nil {
		return nil, err
	}
	text, err := addFluxComponents(entry, raw, c.Flux)
	return append(lists, FileText{entry, text}), err
}

// filesOfStarter are the starter's files in folder, by path; none when the folder is there.
func filesOfStarter(folder string, starter component.Starter, about component.Project) ([]FileText, error) {
	if _, err := os.Stat(folder); err == nil {
		return nil, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	texts, err := starter.Files(about)
	if err != nil {
		return nil, err
	}
	files := make([]FileText, 0, len(texts))
	for _, path := range slices.Sorted(maps.Keys(texts)) {
		files = append(files, FileText{filepath.Join(folder, path), texts[path]})
	}
	return files, nil
}

// instead says how a project gets what a component that left the catalogue gave the cluster.
func instead(fact component.Fact, cluster string) string {
	switch fact {
	case component.Ingest:
		return "state where the project's telemetry goes with `autark8s observability set`, and `autark8s cluster sync` gives each cluster's Alloy its writer"
	case component.Signals:
		return fmt.Sprintf("run `autark8s cluster signal add %s traces`", cluster)
	case component.Stack:
		return fmt.Sprintf("state the cluster as where the project's telemetry goes with `autark8s observability set --cluster %s`, and `autark8s cluster sync %s` adds LGTM once nothing it waits for is missing", cluster, cluster)
	case component.SelfSigned:
		return fmt.Sprintf("run `autark8s cluster issuer add %[1]s selfsigned`, which lists it under `certificates.issuers` in `topology/clusters/%[1]s.yaml` (or run `autark8s update`)", cluster)
	}
	return fmt.Sprintf("state `dns` in autark8s.yaml, and `autark8s cluster sync` makes the cluster's external-dns and DNS-01 issuer through its writer file (%s)", DNSDocs)
}

// checkRunsLGTM refuses a cluster without LGTM, which the component needs, and says how the cluster gets it.
func checkRunsLGTM(root, cluster, name string, ingest func() (Ingest, error)) error {
	if runs, err := RunsLGTM(root, cluster); err != nil || runs {
		return err
	}
	stated, err := ingest()
	if err != nil {
		return err
	}
	if stated.Cluster != cluster {
		return fmt.Errorf("%s needs LGTM in %s: %s", name, cluster, instead(component.Stack, cluster))
	}
	return fmt.Errorf("%s needs LGTM, which %s does not run yet: `autark8s cluster sync %s` says what it waits for, and adds it", name, cluster, cluster)
}

// checkFits refuses a cluster that cannot take the component: it fails Requires, or lacks a component the new one needs.
func checkFits(read topology.Reader, root string, cluster topology.Cluster, c component.Component, ingest func() (Ingest, error)) error {
	if c.Requires != nil {
		if err := c.Requires(cluster); err != nil {
			return err
		}
	}
	for _, name := range c.Needs {
		if name == component.LGTM.Name {
			if err := checkRunsLGTM(root, cluster.Name, c.Name, ingest); err != nil {
				return err
			}
			continue
		}
		o, ok := component.Find(name)
		if !ok {
			return fmt.Errorf("component %s names %s, which does not exist", c.Name, name)
		}
		has, err := hasComponent(read, topology.KubernetesDir(root, cluster.Name), o)
		if err != nil {
			return err
		}
		if !has {
			return fmt.Errorf("%s needs %s: add it to %s first", c.Name, name, cluster.Name)
		}
	}
	return nil
}

// hasComponent says whether the cluster in dir has every entry of the component.
func hasComponent(read topology.Reader, dir string, c component.Component) (bool, error) {
	for layer, entries := range c.Entries {
		if c.Mark != "" && layer != c.Mark {
			continue
		}
		path := filepath.Join(dir, layer, "kustomization.yaml")
		raw, err := read(path)
		if err != nil {
			return false, err
		}
		has, err := kustomization.HasText(path, raw, entries)
		if err != nil || !has {
			return false, err
		}
	}
	return true, nil
}
