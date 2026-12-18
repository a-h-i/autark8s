// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package entail renders the Kubernetes files a cluster's topology entails: its variables, its load-balancer pools, and
// TopoLVM with its storage classes when a node has a data disk. It renders the settings every cluster shares from the project file too.
package entail

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

const (
	// Folder is the generated kustomization's folder, in the cluster's controllers folder.
	Folder = "generated"

	classesFile = "storage-classes.yaml"
	nodesFile   = "topolvm-nodes-patch.yaml"
	platform    = "../../../autark8s"
	topolvm     = platform + "/controllers/topolvm"
)

// Action is what a Change does to its file.
type Action string

const (
	Create Action = "create"
	Update Action = "change"
	Remove Action = "remove"
)

// Change is a file that differs from what the topology entails.
type Change struct {
	// Path is relative to the project's root, with slashes.
	Path   string
	Action Action

	content []byte
	// secret says the change is to a TSIG file, which sops writes.
	secret bool
}

// Plan is what would bring a cluster's files in line with its topology.
type Plan struct {
	Changes []Change
	// RemovesTopoLVM says the cluster's files have TopoLVM and its topology has no data disk.
	RemovesTopoLVM bool
	// Unwritten are the DNS providers the cluster writes to whose writer file its controllers folder lacks: no external-dns
	// and no DNS-01 solver serve them.
	Unwritten []string

	root string
	tsig tsig
	// lists are the entries each of the cluster's own kustomizations lacks, by file.
	lists map[string][]kustomization.Entry
}

// CheckRepoVars fails when the project's repo-vars.yaml holds a key that writing it from the repo block would lose.
func CheckRepoVars(root string) error {
	raw, err := os.ReadFile(filepath.Join(root, RepoVars))
	if os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	var m struct {
		Data map[string]any `yaml:"data"`
	}
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("%s: %w", RepoVars, err)
	}
	delete(m.Data, "REPO_URL")
	delete(m.Data, "REPO_SYNC_URL")
	if len(m.Data) == 0 {
		return nil
	}
	return fmt.Errorf("%s is written from repo.url in %s, which would lose %s: move an IMAGE_AUTOMATION_ key to kubernetes/settings/image-automation-vars.yaml, and any other to a settings file of yours",
		RepoVars, project.File, strings.Join(slices.Sorted(maps.Keys(m.Data)), ", "))
}

// RepoVars is the settings file rendered from the project file's repo block.
const RepoVars = "kubernetes/settings/repo-vars.yaml"

// ForRepo compares the settings file of the project's repository with the project file. It changes nothing.
func ForRepo(root string) (Plan, error) {
	p := Plan{root: root}
	return p, p.compareRepo()
}

func (p *Plan) compareRepo() error {
	if err := CheckRepoVars(p.root); err != nil {
		return err
	}
	repo, err := project.ReadRepo(p.root)
	if err != nil {
		return err
	}
	content, err := render(project.File, []any{repoVars(repo.URL)})
	if err != nil {
		return err
	}
	return p.compare(RepoVars, content)
}

// entailed is one file a cluster's topology entails, rendered from its source; an absent one is removed.
type entailed struct {
	path, source string
	docs         []any // none leaves the header alone
	absent       bool
}

var generatedEntry = kustomization.Entry{List: "resources", Value: Folder, Comment: "What the topology entails, written by `autark8s cluster sync`."}

// For compares the cluster's files with what its topology and its DNS providers entail. It changes nothing.
func For(root, cluster string, dns []DNSProvider) (Plan, error) {
	p := Plan{root: root, lists: map[string][]kustomization.Entry{}}
	c, err := topology.ReadCluster(root, cluster)
	if err != nil {
		return p, err
	}
	folder := filepath.ToSlash(topology.KubernetesDir("", cluster))
	controllers := path.Join(folder, "controllers")
	own := path.Join(controllers, "kustomization.yaml")
	if err := p.compareList(own); err != nil {
		return p, err
	}
	if err := refuseMissingWriters(root, own); err != nil {
		return p, err
	}
	providers, unwritten := written(filepath.Join(root, controllers), dns)
	p.Unwritten = unwritten
	var names []string
	for _, d := range providers {
		names = append(names, d.Name)
	}
	if p.tsig, err = readTSIG(root, cluster, names); err != nil {
		return p, err
	}
	configs := path.Join(folder, "configs")
	if err := p.compareDNSLists(own, path.Join(configs, "kustomization.yaml"), providers); err != nil {
		return p, err
	}
	// The configs' generated kustomization stays, with nothing in it, while the cluster's configs list it.
	configsListed, err := lists(filepath.Join(root, configs, "kustomization.yaml"), "resources", Folder)
	if err != nil {
		return p, err
	}

	url, err := project.IngestURL(root)
	if err != nil {
		return p, err
	}
	blocks, err := topology.AddressBlocks(root, cluster)
	if err != nil {
		return p, err
	}
	disks, err := clusterDisks(root, c)
	if err != nil {
		return p, err
	}
	if err := refuseConflicts(disks); err != nil {
		return p, err
	}

	source := "topology/clusters/" + cluster + ".yaml"
	generated := path.Join(controllers, Folder)
	kustomizationFile := path.Join(generated, "kustomization.yaml")
	files := []entailed{
		{path.Join(folder, "cluster-vars.yaml"), source, []any{clusterVars(c)}, false},
		{path.Join(folder, "lb-pools.yaml"), "the cluster's address blocks in topology/vswitches/", pools(blocks), false},
		{"kubernetes/settings/observability-vars.yaml", "autark8s.yaml and kubernetes/settings/dns-vars.yaml", []any{observabilityVars(url)}, false},
		{kustomizationFile, source, []any{generatedKustomization(len(disks) > 0, providers)}, false},
		{path.Join(generated, classesFile), source + " and the hosts' storage", classes(disks), len(disks) == 0},
		{path.Join(generated, nodesFile), source + " and the hosts' storage", []any{nodesPatch(disks)}, len(disks) == 0},
		{path.Join(generated, bridgeFile), dnsSource, []any{bridgeConfig(providers)}, len(providers) == 0},
		{path.Join(generated, bridgePatchFile), dnsSource, []any{bridgePatch(providers)}, len(providers) == 0},
		{path.Join(configs, Folder, "kustomization.yaml"), dnsSource, []any{configsKustomization(providers)}, len(providers) == 0 && !configsListed},
		{path.Join(configs, Folder, issuerPatchFile), dnsSource, []any{solverPatches(providers)}, len(providers) == 0},
	}
	for _, d := range providers {
		instance := path.Join(generated, instanceFolder(d.Name))
		files = append(files,
			entailed{path.Join(instance, "kustomization.yaml"), dnsSource, []any{instanceKustomization(d.Name)}, false},
			entailed{path.Join(instance, instancePatch), dnsSource, []any{instancePatches(d)}, false})
	}
	if err := p.removeInstances(generated, providers); err != nil {
		return p, err
	}
	if len(disks) == 0 {
		if p.RemovesTopoLVM, err = lists(filepath.Join(root, kustomizationFile), "resources", topolvm); err != nil {
			return p, err
		}
	}
	for _, f := range files {
		var content []byte
		if !f.absent {
			if content, err = render(f.source, f.docs); err != nil {
				return p, fmt.Errorf("%s: %w", f.path, err)
			}
		}
		if err := p.compare(f.path, content); err != nil {
			return p, err
		}
	}
	if err := p.compareRepo(); err != nil {
		return p, err
	}
	p.Changes = append(p.Changes, p.tsig.changes()...)
	for _, file := range slices.Sorted(maps.Keys(p.lists)) {
		p.Changes = append(p.Changes, Change{Path: file, Action: Update})
	}
	return p, nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// compareList notes whether own lists the generated kustomization, and refuses what both would list.
func (p *Plan) compareList(own string) error {
	path := filepath.Join(p.root, own)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("no %s: `autark8s cluster add` makes a cluster's Kubernetes folder", own)
	}
	for _, e := range [][2]string{{"resources", "../../autark8s/controllers/topolvm"}, {"resources", "topolvm/" + classesFile}, {"patches", "topolvm/" + nodesFile}} {
		listed, err := lists(path, e[0], e[1])
		if err != nil {
			return err
		}
		if listed {
			return fmt.Errorf("%s lists %s under %s, which comes from the topology: remove it there, as controllers/%s lists it", own, e[1], e[0], Folder)
		}
	}
	listed, err := lists(path, "resources", Folder)
	if err == nil && !listed {
		p.lists[own] = append(p.lists[own], generatedEntry)
	}
	return err
}

// lists says whether the kustomization at path has the entry under list; a missing file lists nothing.
func lists(file, list, entry string) (bool, error) {
	values, err := kustomization.Values(file, list)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return slices.ContainsFunc(values, func(v string) bool { return path.Clean(v) == entry }), err
}

// compare adds a change when the file at rel is not content; nil content is no file.
func (p *Plan) compare(rel string, content []byte) error {
	have, err := os.ReadFile(filepath.Join(p.root, rel))
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && !missing {
		return err
	}
	switch {
	case content == nil && !missing:
		p.Changes = append(p.Changes, Change{Path: rel, Action: Remove})
	case content != nil && missing:
		p.Changes = append(p.Changes, Change{Path: rel, Action: Create, content: content})
	case content != nil && !bytes.Equal(have, content):
		p.Changes = append(p.Changes, Change{Path: rel, Action: Update, content: content})
	}
	return nil
}

// Paths are the files Write creates, changes or removes, relative to the project's root.
func (p Plan) Paths() []string {
	var paths []string
	for _, c := range p.Changes {
		paths = append(paths, c.Path)
	}
	return paths
}

// Write makes the plan's changes; a TSIG file is encrypted with the project's keys in env, and adding a key to one that
// exists needs an age key.
func (p Plan) Write(ctx context.Context, env tool.Env) error {
	if err := p.tsig.write(ctx, env); err != nil {
		return err
	}
	for _, c := range p.Changes {
		if c.secret {
			continue
		}
		file := filepath.Join(p.root, c.Path)
		var err error
		switch {
		case p.lists[c.Path] != nil:
			_, err = kustomization.Add(file, p.lists[c.Path])
		case c.Action == Remove:
			err = os.Remove(file)
		default:
			if err = os.MkdirAll(filepath.Dir(file), 0o755); err == nil {
				err = os.WriteFile(file, c.content, 0o644)
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// render writes the generated file's header and its documents.
func render(source string, docs []any) ([]byte, error) {
	var out bytes.Buffer
	fmt.Fprintf(&out, "# Generated by autark8s cluster sync from %s. Don't edit.\n", source)
	if len(docs) == 0 {
		return out.Bytes(), nil
	}
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	for _, d := range docs {
		if err := enc.Encode(d); err != nil {
			return nil, err
		}
	}
	return out.Bytes(), enc.Close()
}

// WithCA adds the cluster's Kubernetes CA certificate, at file relative to the project's root, when the file differs from ca.
func (p *Plan) WithCA(file string, ca []byte) error {
	return p.compare(file, ca)
}
