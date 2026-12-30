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

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/trustroots"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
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

	root    string
	cluster string
	// files are the texts the plan reads and changes, but for the secrets.
	files     *model.Files
	ingest    project.Ingest
	tsig      []tsig
	periods   Periods
	passwords passwords
	// changed is the topology of the plan's cluster, as it will be.
	changed topology.Cluster
	// sends is the cluster, when it sends to the project's own ingest with a password.
	sends []writer
	// lists are the entries each of the cluster's own kustomizations lacks, by file.
	lists map[string][]kustomization.Entry
}

// newPlan is an empty plan for the project at root.
func newPlan(root string) Plan { return Plan{root: root, files: model.NewFiles()} }

// text is the file at rel as the plan leaves it.
func (p *Plan) text(rel string) ([]byte, error) { return p.files.Text(filepath.Join(p.root, rel)) }

// CheckRepoVars fails when the project's repo-vars.yaml holds a key that writing it from the repo block would lose.
func CheckRepoVars(root string) error {
	p := newPlan(root)
	return p.checkRepoVars()
}

func (p *Plan) checkRepoVars() error {
	raw, err := p.text(RepoVars)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	var m struct {
		Data map[string]any `yaml:"data"`
	}
	if err := decode(raw, &m); err != nil {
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
	p := newPlan(root)
	return p, p.compareRepo()
}

func (p *Plan) compareRepo() error {
	if err := p.checkRepoVars(); err != nil {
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
	p := newPlan(root)
	p.cluster, p.ingest = cluster, ingest
	return p, p.planCluster(c, dns)
}

// ForCluster is ForIngest for the cluster as it was read and changed; the plan's changes join those that c.Save writes.
func ForCluster(root string, c *model.Cluster, dns []DNSProvider, ingest project.Ingest) (Plan, error) {
	stated, err := topology.ParseCluster(topology.ClusterFile(root, c.Name()), c.Topology())
	if err != nil {
		return Plan{root: root}, err
	}
	p := Plan{root: root, files: c.Files(), cluster: stated.Name, ingest: ingest}
	return p, p.planCluster(stated, dns)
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
		if p.RemovesTopoLVM, err = p.listed(kustomizationFile, "resources", topolvm); err != nil {
			return err
		}
	}
	if p.TrustRoots, err = p.trustRootsAction(kustomizationFile, roots != nil); err != nil {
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
	for _, t := range p.tsig {
		p.Changes = append(p.Changes, t.changes()...)
	}
	for _, file := range slices.Sorted(maps.Keys(p.lists)) {
		if err := p.addEntries(file, p.lists[file]...); err != nil {
			return err
		}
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

// edit plans a change of the text of the file at rel, after those the plan already has.
func (p *Plan) edit(rel string, change func(path string, raw []byte) ([]byte, error)) error {
	path := filepath.Join(p.root, rel)
	raw, err := p.files.Text(path)
	if err != nil {
		return err
	}
	text, err := change(path, raw)
	if err != nil || bytes.Equal(text, raw) {
		return err
	}
	p.files.Put(path, text)
	if !slices.ContainsFunc(p.Changes, func(c Change) bool { return c.Path == rel }) {
		p.Changes = append(p.Changes, Change{Path: rel, Action: Update})
	}
	return nil
}

func (p *Plan) addEntries(rel string, entries ...kustomization.Entry) error {
	return p.edit(rel, func(path string, raw []byte) ([]byte, error) { return kustomization.AddText(path, raw, entries) })
}

func (p *Plan) removeEntry(rel string, e kustomization.Entry) error {
	return p.edit(rel, func(path string, raw []byte) ([]byte, error) { return kustomization.RemoveText(path, raw, e) })
}

// ForSettings compares the shared settings that hold the ingest's address, for a project with no cluster.
func ForSettings(root string, ingest project.Ingest) (Plan, error) {
	p := newPlan(root)
	p.ingest = ingest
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
	if _, err := p.text(own); errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("no %s: `autark8s cluster add` makes a cluster's Kubernetes folder", own)
	}
	for _, e := range [][2]string{{"resources", "../../autark8s/controllers/topolvm"}, {"resources", "topolvm/" + classesFile}, {"patches", "topolvm/" + nodesFile}} {
		listed, err := p.listed(own, e[0], e[1])
		if err != nil {
			return err
		}
		if listed {
			return fmt.Errorf("%s lists %s under %s, which comes from the topology: remove it there, as controllers/%s lists it", own, e[1], e[0], Folder)
		}
	}
	listed, err := p.listed(own, "resources", Folder)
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
	return holds(values, entry), err
}

func holds(values []string, entry string) bool {
	return slices.ContainsFunc(values, func(v string) bool { return path.Clean(v) == entry })
}

// listed is lists for the kustomization at rel as the plan leaves it.
func (p *Plan) listed(rel, list, entry string) (bool, error) {
	raw, err := p.text(rel)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	values, err := kustomization.ValuesText(filepath.Join(p.root, rel), raw, list)
	return holds(values, entry), err
}

// compare adds a change when the file at rel is not content; nil content is no file.
func (p *Plan) compare(rel string, content []byte) error {
	path := filepath.Join(p.root, rel)
	have, err := p.files.Text(path)
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && !missing {
		return err
	}
	var action Action
	switch {
	case content == nil && missing, content != nil && !missing && bytes.Equal(have, content):
		return nil
	case content == nil:
		action = Remove
		p.files.Remove(path)
	case missing:
		action = Create
		p.files.Put(path, content)
	default:
		action = Update
		p.files.Put(path, content)
	}
	p.Changes = append(p.Changes, Change{Path: rel, Action: action})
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

// Join is the changes of the plans for one project as one plan, which makes each once. What the plans say to a person stays with them.
func Join(first Plan, others ...Plan) (Plan, error) {
	all := newPlan(first.root)
	for _, p := range append([]Plan{first}, others...) {
		if p.files != nil {
			if err := all.files.Join(p.files); err != nil {
				return Plan{}, err
			}
		}
		for _, c := range p.Changes {
			if !slices.Contains(all.Paths(), c.Path) {
				all.Changes = append(all.Changes, c)
			}
		}
		all.tsig = append(all.tsig, p.tsig...)
		all.passwords.join(p.passwords)
	}
	return all, nil
}

// Check is what Save refuses before it writes: a file that changed since the plan read it, and two to change that are one, the
// cluster's own among them. The others are files that the caller changes along with the plan.
func (p Plan) Check(others ...string) error {
	if p.files == nil {
		return nil
	}
	if err := p.files.Check(); err != nil {
		return err
	}
	for _, rel := range p.Paths() {
		others = append(others, filepath.Join(p.root, rel))
	}
	planned := p.files.Changes()
	others = slices.Concat(others, planned.Created, planned.Changed, planned.Removed)
	slices.Sort(others)
	one, other, err := model.OneFile(slices.Compact(others)...)
	if err == nil && one != "" {
		err = fmt.Errorf("%s and %s are the same file, and each needs its own change: make them two files", one, other)
	}
	return err
}

// Save makes the plan's changes once Check has passed: the secrets, as WriteSecrets does, and then the files. With an error, the
// changes are those it made before that.
func (p Plan) Save(ctx context.Context, env tool.Env) ([]Change, error) {
	if err := p.Check(); err != nil {
		return nil, err
	}
	if err := p.WriteSecrets(ctx, env); err != nil {
		return nil, err
	}
	if p.files == nil {
		return nil, nil
	}
	saved, err := p.files.Save()
	written := slices.Concat(saved.Created, saved.Changed, saved.Removed)
	return slices.DeleteFunc(slices.Clone(p.Changes), func(c Change) bool {
		return !c.secret && !slices.Contains(written, filepath.Join(p.root, c.Path))
	}), err
}

// Write is Save for a caller that undoes a write that fails.
func (p Plan) Write(ctx context.Context, env tool.Env) error {
	_, err := p.Save(ctx, env)
	return err
}

// WriteSecrets makes the plan's changes of secrets, all or none. A secret is encrypted with the project's keys in env, and changing
// a file of them that exists needs an age key.
func (p Plan) WriteSecrets(ctx context.Context, env tool.Env) error {
	var staged []secrets.Staged
	defer func() {
		for _, s := range staged {
			s.Discard()
		}
	}()
	if p.passwords.makes() {
		unlock, err := lock(ctx, env.Root())
		if err != nil {
			return err
		}
		defer unlock()
	}
	stages := []func(context.Context, tool.Env) ([]secrets.Staged, error){}
	for _, t := range p.tsig {
		stages = append(stages, t.stage)
	}
	for _, stage := range append(stages, p.passwords.stage) {
		more, err := stage(ctx, env)
		staged = append(staged, more...)
		if err != nil {
			return err
		}
	}
	return secrets.Commit(staged...)
}

// Secrets are the changes WriteSecrets makes.
func (p Plan) Secrets() []Change {
	return slices.DeleteFunc(slices.Clone(p.Changes), func(c Change) bool { return !c.secret })
}

// render writes the generated file's header and its documents.
func render(source string, docs []any) ([]byte, error) {
	var out bytes.Buffer
	fmt.Fprintf(&out, "# Generated by autark8s cluster sync from %s. Don't edit.\n", source)
	for i, d := range docs {
		if i > 0 {
			out.WriteString("---\n")
		}
		text, err := yamledit.Marshal(d)
		if err != nil {
			return nil, err
		}
		out.Write(text)
	}
	return out.Bytes(), nil
}

// decode reads the first document of raw into v, and leaves v alone when there is none.
func decode(raw []byte, v any) error {
	file, err := yamledit.Parse(raw)
	if err != nil {
		return err
	}
	return file.Docs()[0].Decode(v)
}

// WithCA adds the cluster's Kubernetes CA certificate, at file relative to the project's root, when the file differs from ca.
func (p *Plan) WithCA(file string, ca []byte) error {
	return p.compare(file, ca)
}
