// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package entail renders the Kubernetes files a cluster's topology and the project file entail, the DNS bridge with its
// TSIG keys included, and the shared settings.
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
	"github.com/a-h-i/autark8s/cli/internal/trustroots"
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
	// edit changes the file in place, when the file is not rewritten whole.
	edit func(file string) error
	// secret says the change is to a TSIG file, a credential or the ingest's list, which sops writes.
	secret bool
}

// Plan is what would bring a cluster's files in line with its topology.
type Plan struct {
	Changes []Change
	// RemovesTopoLVM says the cluster's files have TopoLVM and its topology has no data disk.
	RemovesTopoLVM bool
	// Unwritten are the DNS providers the cluster writes to whose writer file its controllers folder lacks: no external-dns
	// (and no DNS-01 solver when the cluster opted into an ACME issuer) serves them.
	Unwritten []string
	// HasACMEIssuers says the cluster opted into at least one ACME DNS-01 issuer.
	HasACMEIssuers bool
	// WaitingACMEIssuers lists opted-in ACME issuer names waiting because no DNS provider covers the cluster.
	WaitingACMEIssuers []string
	// TrustRoots is Create when the plan adds the trusted roots' part, Remove when it takes it out, else "".
	TrustRoots Action
	// Alloy is what to say of the cluster's Alloy.
	Alloy Alloy
	// Passwords is what to say of the passwords of the ingest's writers.
	Passwords Passwords
	// Tenants is what to say of the ingest's tenants.
	Tenants Tenants
	// Retention is what to say of how long telemetry is kept.
	Retention Retention
	// Resent are the credentials the plan sends to an address the shared settings do not have yet.
	Resent Resent

	root      string
	cluster   string
	ingest    project.Ingest
	tsig      tsig
	periods   Periods
	passwords passwords
	// changed is the topology of the plan's cluster, as it will be.
	changed topology.Cluster
	// sends is the cluster, when it sends to the project's own ingest with a password.
	sends []writer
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

// For compares the cluster's files with what its topology, its DNS providers and the project's ingest entail. It changes
// nothing, and refuses a project that has not moved to observability.ingest.
func For(root, cluster string, dns []DNSProvider) (Plan, error) {
	ingest, err := project.ReadIngest(root)
	if err != nil {
		return Plan{root: root}, err
	}
	return ForIngest(root, cluster, dns, ingest)
}

// ForIngest is For as if the project stated this ingest.
func ForIngest(root, cluster string, dns []DNSProvider, ingest project.Ingest) (Plan, error) {
	c, err := topology.ReadCluster(root, cluster)
	if err != nil {
		return Plan{root: root}, err
	}
	return forCluster(root, cluster, c, dns, ingest)
}

// ForTopology is For as if the cluster's topology file held raw.
func ForTopology(root, cluster string, raw []byte, dns []DNSProvider) (Plan, error) {
	ingest, err := project.ReadIngest(root)
	if err != nil {
		return Plan{root: root}, err
	}
	c, err := topology.ParseCluster(topology.ClusterFile(root, cluster), raw)
	if err != nil {
		return Plan{root: root}, err
	}
	return forCluster(root, cluster, c, dns, ingest)
}

func forCluster(root, cluster string, c topology.Cluster, dns []DNSProvider, ingest project.Ingest) (Plan, error) {
	p := Plan{root: root, cluster: cluster, ingest: ingest}
	return p, p.planCluster(c, dns)
}

// planCluster plans every file of the plan's cluster, whose topology is c, and the tenants of the project's ingest.
func (p *Plan) planCluster(c topology.Cluster, dns []DNSProvider) error {
	root, cluster, ingest := p.root, p.cluster, p.ingest
	p.lists, p.changed = map[string][]kustomization.Entry{}, c
	folder := filepath.ToSlash(topology.KubernetesDir("", cluster))
	controllers := path.Join(folder, "controllers")
	own := path.Join(controllers, "kustomization.yaml")
	if err := p.compareList(own); err != nil {
		return err
	}
	configs := path.Join(folder, "configs")
	ownConfigs := path.Join(configs, "kustomization.yaml")
	d, err := readDomain(root, c)
	if err != nil {
		return err
	}
	if err := p.refuseLegacyDNS(cluster, own, ownConfigs); err != nil {
		return err
	}
	if err := p.refuseSelfSignedComponent(cluster, ownConfigs); err != nil {
		return err
	}
	selectedACME, selfSigned, err := selectIssuers(cluster, c, d.certs)
	if err != nil {
		return err
	}
	bridge, err := p.planDNS(controllers, configs, dns, selectedACME, selfSigned)
	if err != nil {
		return err
	}

	if !ingest.Stated() {
		if err := refuseNoIngest(root); err != nil {
			return err
		}
	}
	url, err := ingest.Address(d.zone)
	if err != nil {
		return err
	}
	alloy, err := p.planAlloy(controllers, c, ingest)
	if err != nil {
		return err
	}
	blocks, err := topology.AddressBlocks(root, cluster)
	if err != nil {
		return err
	}
	disks, err := clusterDisks(root, c)
	if err != nil {
		return err
	}
	if err := refuseConflicts(disks); err != nil {
		return err
	}
	roots, err := trustroots.Read(root)
	if err != nil {
		return err
	}

	source := "topology/clusters/" + cluster + ".yaml"
	generated := path.Join(controllers, Folder)
	kustomizationFile := path.Join(generated, "kustomization.yaml")
	files := []entailed{
		{path.Join(folder, "cluster-vars.yaml"), source + " and autark8s.yaml", []any{clusterVars(c, d)}, false},
		{path.Join(folder, "lb-pools.yaml"), "the cluster's address blocks in topology/vswitches/", pools(blocks), false},
		{kustomizationFile, source, []any{generatedKustomization(len(disks) > 0, roots != nil, bridge, alloy)}, false},
		{path.Join(generated, classesFile), source + " and the hosts' storage", classes(disks), len(disks) == 0},
		{path.Join(generated, nodesFile), source + " and the hosts' storage", []any{nodesPatch(disks)}, len(disks) == 0},
		{path.Join(generated, rootsFile), "the files trust.roots lists in autark8s.yaml", []any{rootsConfigMap(roots)}, roots == nil},
	}
	files = append(files, dnsFiles(generated, path.Join(configs, Folder), bridge)...)
	if err := p.removeInstances(generated, bridge.providers); err != nil {
		return err
	}
	if len(disks) == 0 {
		if p.RemovesTopoLVM, err = lists(filepath.Join(root, kustomizationFile), "resources", topolvm); err != nil {
			return err
		}
	}
	if p.TrustRoots, err = trustRootsAction(filepath.Join(root, kustomizationFile), roots != nil); err != nil {
		return err
	}
	for _, f := range files {
		var content []byte
		if !f.absent {
			if content, err = render(f.source, f.docs); err != nil {
				return fmt.Errorf("%s: %w", f.path, err)
			}
		}
		if err := p.compare(f.path, content); err != nil {
			return err
		}
	}
	if err := p.compareIngest(url); err != nil {
		return err
	}
	if err := p.compareRepo(); err != nil {
		return err
	}
	p.Changes = append(p.Changes, p.tsig.changes()...)
	for _, file := range slices.Sorted(maps.Keys(p.lists)) {
		p.edit(file, addEntries(p.lists[file]...))
	}
	for _, layer := range []string{"apps", "controllers"} {
		if err := p.compareCallers(folder, layer, roots != nil); err != nil {
			return err
		}
	}
	if err := p.planRetention(c); err != nil {
		return err
	}
	return p.planTenants(c)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// edit adds an edit of the file at rel to the plan, after any edit of it the plan already has.
func (p *Plan) edit(rel string, edit func(file string) error) {
	i := slices.IndexFunc(p.Changes, func(c Change) bool { return c.Path == rel && c.edit != nil })
	if i < 0 {
		p.Changes = append(p.Changes, Change{Path: rel, Action: Update, edit: edit})
		return
	}
	first := p.Changes[i].edit
	p.Changes[i].edit = func(file string) error {
		if err := first(file); err != nil {
			return err
		}
		return edit(file)
	}
}

// ForSettings compares the shared settings that hold the ingest's address, for a project with no cluster.
func ForSettings(root string, ingest project.Ingest) (Plan, error) {
	p := Plan{root: root, ingest: ingest}
	d, err := project.ReadDNS(root)
	if err != nil {
		return p, err
	}
	url, err := ingest.Address(d.Infra.Zone)
	if err != nil {
		return p, err
	}
	return p, p.compareIngest(url)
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

// Write makes the plan's changes; a secret is encrypted with the project's keys in env, and changing a file of them that exists
// needs an age key.
func (p Plan) Write(ctx context.Context, env tool.Env) error {
	if err := p.tsig.write(ctx, env); err != nil {
		return err
	}
	if err := p.passwords.write(ctx, env); err != nil {
		return err
	}
	for _, c := range p.Changes {
		if c.secret {
			continue
		}
		file := filepath.Join(p.root, c.Path)
		var err error
		switch {
		case c.edit != nil:
			err = c.edit(file)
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

// addEntries is an edit that adds entries to a kustomization.
func addEntries(entries ...kustomization.Entry) func(string) error {
	return func(file string) error {
		_, err := kustomization.Add(file, entries)
		return err
	}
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
