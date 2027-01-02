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
	// Replace is an Update that takes a host's passphrase out.
	Replace Action = "replace the passphrase in"
)

// Change is a file that differs from what the topology entails.
type Change struct {
	// Path is relative to the project's root, with slashes.
	Path   string
	Action Action

	// secret says the change is to a TSIG file, a credential, a host's passphrase, the ingest's list or the Slack file, which sops writes.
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
	// StoppedDNS are the names that the cluster's external-dns writes now and no longer once the plan is applied.
	StoppedDNS []string
	// HasACMEIssuers says the cluster opted into at least one ACME DNS-01 issuer.
	HasACMEIssuers bool
	// WaitingACMEIssuers lists opted-in ACME issuer names waiting because no DNS provider covers the cluster.
	WaitingACMEIssuers []string
	// SelfSignsIngest says the plan makes selfsigned the default issuer of the cluster that receives the telemetry.
	SelfSignsIngest bool
	// TrustRoots is Create when the plan adds the trusted roots' part, Remove when it takes it out, else "".
	TrustRoots Action
	// Stack is what to say of the LGTM the cluster gets as the ingest.
	Stack Stack
	// Snapshots is what to say of the cluster's scheduled etcd snapshots.
	Snapshots Snapshots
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
	// tried is what ForWriters found of the ingest's list.
	tried listState
	// passphrases are those of hosts that the plan makes.
	passphrases []project.Passphrase
	// slack is the change of the tenants' places in the Slack file.
	slack slackEdit
	// clusters are all clusters of the project, as they will be; without them, each one's file is read when it is asked for.
	clusters []topology.Cluster
	// sends is the cluster, when it sends to the project's own ingest with a password.
	sends []writer
	// lists are the entries each of the cluster's own kustomizations lacks, by file.
	lists map[string][]kustomization.Entry
}

// newPlan is an empty plan for the project at root.
func newPlan(root string) Plan { return Plan{root: root, files: model.NewFiles()} }

// text is the file at rel as the plan leaves it.
func (p *Plan) text(rel string) ([]byte, error) { return p.files.Text(filepath.Join(p.root, rel)) }

// checkRepoVars fails when the project's repo-vars.yaml holds a key that writing it from the repo block would lose.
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

// ForRepo compares the settings file of the project's repository with the repository. It changes nothing.
func ForRepo(root string, repo project.Repo) (Plan, error) {
	p := newPlan(root)
	return p, p.compareRepo(repo)
}

func (p *Plan) compareRepo(repo project.Repo) error {
	if err := p.checkRepoVars(); err != nil {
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

// For compares the cluster's files with what its topology, its DNS providers and the project's settings entail, but for the ingest's
// list, which needs a key. It changes nothing; the plan's changes join those that Save of the cluster writes.
func For(used *model.Resolved, dns []DNSProvider) (Plan, error) {
	p := planOf(used)
	err := p.planCluster(used, dns, listInFiles)
	return p, err
}

// ForSync is For with what brings the cluster's user into the list of the project's own ingest, or every user when the cluster is the
// ingest. It refuses a password that has to go into a file no key here opens.
func ForSync(ctx context.Context, env tool.Env, used *model.Resolved, dns []DNSProvider) (Plan, error) {
	p := planOf(used)
	tried := false
	err := p.planCluster(used, dns, func(p *Plan, ready bool) (listState, error) {
		tried = true
		all, err := p.writers()
		if err != nil {
			return listState{}, err
		}
		return p.tryList(ctx, env, all, ready)
	})
	if err != nil || tried {
		return p, err
	}
	bring := p.sends
	if p.cluster == p.ingest.Cluster {
		if bring, err = p.writers(); err != nil {
			return p, err
		}
	}
	err = p.bringIn(ctx, env, bring)
	return p, err
}

// ForSet is For beside the plan of ForWriters, which has the ingest's list.
func ForSet(used *model.Resolved, dns []DNSProvider, writers Plan) (Plan, error) {
	p := planOf(used)
	err := p.planCluster(used, dns, func(*Plan, bool) (listState, error) { return writers.tried, nil })
	return p, err
}

// planOf is an empty plan for the cluster.
func planOf(used *model.Resolved) Plan {
	return Plan{root: used.Root(), files: used.Files(), cluster: used.Cluster.Name, ingest: used.Settings.Ingest, clusters: used.Clusters}
}

// planCluster plans every file of the plan's cluster, and the tenants of the project's ingest. list tells of the ingest's list.
func (p *Plan) planCluster(used *model.Resolved, dns []DNSProvider, list listOf) error {
	root, cluster, ingest, c := p.root, p.cluster, p.ingest, used.Cluster
	p.lists = map[string][]kustomization.Entry{}
	folder := filepath.ToSlash(topology.KubernetesDir("", cluster))
	controllers := path.Join(folder, "controllers")
	own := path.Join(controllers, "kustomization.yaml")
	if err := p.compareList(own); err != nil {
		return err
	}
	configs := path.Join(folder, "configs")
	ownConfigs := path.Join(configs, "kustomization.yaml")
	d, err := readDomain(root, c, used.Settings)
	if err != nil {
		return err
	}
	if err := p.refuseLegacyDNS(cluster, own, ownConfigs); err != nil {
		return err
	}
	if err := p.refuseSelfSignedComponent(cluster, ownConfigs); err != nil {
		return err
	}
	selectedACME, selfSigned, err := selectIssuers(c, d.certs)
	if err != nil {
		return err
	}
	issuer, err := p.writtenIssuer(path.Join(folder, "cluster-vars.yaml"))
	if err != nil {
		return err
	}
	p.SelfSignsIngest = SelfSignsIngest(cluster, ingest, issuer, d.issuer)
	bridge, err := p.planDNS(controllers, configs, dns, used.Settings.DNS.Providers, selectedACME, selfSigned)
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
	if err := p.planStack(list); err != nil {
		return err
	}
	alloy, err := p.planAlloy(controllers, c, ingest)
	if err != nil {
		return err
	}
	disks, err := clusterDisks(c, used.Hosts)
	if err != nil {
		return err
	}
	if err := refuseConflicts(disks); err != nil {
		return err
	}

	roots := used.Settings.TrustRoots
	source := "topology/clusters/" + cluster + ".yaml"
	generated := path.Join(controllers, Folder)
	kustomizationFile := path.Join(generated, "kustomization.yaml")
	files := []entailed{
		{path.Join(folder, "cluster-vars.yaml"), source + " and autark8s.yaml", []any{clusterVars(c, d)}, false},
		{path.Join(folder, "lb-pools.yaml"), "the cluster's address blocks in topology/vswitches/", pools(used.Blocks), false},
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
	if err := p.compareRepo(used.Settings.Repo); err != nil {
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
	if p.Stack.Listed {
		if err := p.listStack(); err != nil {
			return err
		}
	}
	for _, layer := range []string{"apps", "controllers"} {
		if err := p.compareCallers(folder, layer, roots != nil); err != nil {
			return err
		}
	}
	if err := p.planBackups(folder, used); err != nil {
		return err
	}
	if err := p.planRetention(used); err != nil {
		return err
	}
	return p.planTenants()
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

// ForSettings compares the shared settings that hold the ingest's address, for a project with no cluster. It reads through files.
func ForSettings(root string, files *model.Files, ingest project.Ingest, address string) (Plan, error) {
	p := newPlan(root)
	p.files, p.ingest = files, ingest
	return p, p.compareIngest(address)
}

// stated is the cluster as its topology file has it, or is to have it, and whether there is such a file.
func (p *Plan) stated(cluster string) (c topology.Cluster, there bool, err error) {
	if p.clusters != nil {
		i := slices.IndexFunc(p.clusters, func(c topology.Cluster) bool { return c.Name == cluster })
		if i < 0 {
			return c, false, nil
		}
		return p.clusters[i], true, nil
	}
	if !exists(topology.ClusterFile(p.root, cluster)) {
		return c, false, nil
	}
	c, err = topology.ReadCluster(p.root, cluster)
	return c, true, err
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

// ForFiles is the changes of files that a caller planned.
func ForFiles(root string, files *model.Files) Plan {
	p := Plan{root: root, files: files}
	add := func(action Action, paths []string) {
		for _, path := range paths {
			rel, _ := filepath.Rel(root, path)
			p.Changes = append(p.Changes, Change{Path: filepath.ToSlash(rel), Action: action})
		}
	}
	planned := files.Changes()
	add(Create, planned.Created)
	add(Update, planned.Changed)
	add(Remove, planned.Removed)
	return p
}

// ForPassphrases plans a new LUKS passphrase for each of the hosts that has none, or with replace for each one.
func ForPassphrases(root string, replace bool, hosts ...string) (Plan, error) {
	p := newPlan(root)
	actions := map[string]Action{project.PassphraseCreated: Create, project.PassphraseAdded: Update, project.PassphraseReplaced: Replace}
	for _, host := range hosts {
		passphrase, err := project.PlanPassphrase(root, host, replace)
		if err != nil {
			return p, err
		}
		if passphrase.Status == project.PassphraseKept {
			continue
		}
		p.passphrases = append(p.passphrases, passphrase)
		p.Changes = append(p.Changes, Change{Path: filepath.ToSlash(project.HostVarsSecrets(host)), Action: actions[passphrase.Status], secret: true})
	}
	return p, nil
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
		all.passphrases = append(all.passphrases, p.passphrases...)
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
	return p.oneFile(others...)
}

// Conflicts is what Overwrite refuses before it writes: a file to create that is there, and two to change that are one.
func (p Plan) Conflicts() error {
	for _, c := range p.Changes {
		if c.secret && c.Action == Create && exists(filepath.Join(p.root, c.Path)) {
			return fmt.Errorf("%s: %w", c.Path, project.ErrExists)
		}
	}
	if p.files == nil {
		return nil
	}
	if err := p.files.Conflicts(); err != nil {
		return err
	}
	return p.oneFile()
}

// oneFile refuses two paths to change that are one file, those of secrets and the others included.
func (p Plan) oneFile(others ...string) error {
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
	secret, err := p.WriteSecrets(ctx, env)
	if err != nil || p.files == nil {
		return secret, err
	}
	saved, err := p.files.Save()
	return p.made(secret, saved), err
}

// Overwrite is Save over files edited since the plan read them: it refuses only what Conflicts does.
func (p Plan) Overwrite(ctx context.Context, env tool.Env) ([]Change, error) {
	if err := p.Conflicts(); err != nil {
		return nil, err
	}
	secret, err := p.writeSecrets(ctx, env, true)
	if err != nil || p.files == nil {
		return secret, err
	}
	saved, err := p.files.Overwrite()
	return p.made(secret, saved), err
}

// made are the plan's changes that were made: those of the secrets, and of the files that were saved.
func (p Plan) made(secret []Change, saved model.Saved) []Change {
	written := slices.Concat(saved.Created, saved.Changed, saved.Removed)
	return slices.DeleteFunc(slices.Clone(p.Changes), func(c Change) bool {
		if c.secret {
			return !slices.Contains(secret, c)
		}
		return !slices.Contains(written, filepath.Join(p.root, c.Path))
	})
}

// Write is Save for a caller that undoes a write that fails.
func (p Plan) Write(ctx context.Context, env tool.Env) error {
	_, err := p.Save(ctx, env)
	return err
}

// WriteSecrets makes the plan's changes of secrets once every one is encrypted, and returns those it made, also with an error. A
// secret is encrypted with the project's keys in env, and changing a file of them that exists needs an age key.
func (p Plan) WriteSecrets(ctx context.Context, env tool.Env) ([]Change, error) {
	return p.writeSecrets(ctx, env, false)
}

// writeSecrets is WriteSecrets, or with overwrite the same over what was edited since the plan was made.
func (p Plan) writeSecrets(ctx context.Context, env tool.Env, overwrite bool) ([]Change, error) {
	var staged []secrets.Staged
	defer func() {
		for _, s := range staged {
			s.Discard()
		}
	}()
	if p.passwords.makes() {
		unlock, err := lock(ctx, env.Root())
		if err != nil {
			return nil, err
		}
		defer unlock()
	}
	stages := []func(context.Context, tool.Env) ([]secrets.Staged, error){}
	for _, t := range p.tsig {
		stages = append(stages, t.stage)
	}
	ofPasswords := func(ctx context.Context, env tool.Env) ([]secrets.Staged, error) {
		return p.passwords.stage(ctx, env, overwrite)
	}
	for _, stage := range append(stages, ofPasswords, p.slack.stage) {
		more, err := stage(ctx, env)
		staged = append(staged, more...)
		if err != nil {
			return nil, err
		}
	}
	for _, passphrase := range p.passphrases {
		s, err := passphrase.Stage(ctx, env)
		if err != nil {
			return nil, err
		}
		staged = append(staged, s)
	}
	commit := secrets.Commit
	if overwrite {
		commit = secrets.Replace
	}
	done, err := commit(staged...)
	return slices.DeleteFunc(slices.Clone(p.Changes), func(c Change) bool {
		return !c.secret || !slices.Contains(done, c.Path)
	}), err
}

// generatedHeader is what every generated file starts with.
const generatedHeader = "# Generated by autark8s cluster sync from "

// render writes the generated file's header and its documents.
func render(source string, docs []any) ([]byte, error) {
	var out bytes.Buffer
	fmt.Fprintf(&out, generatedHeader+"%s. Don't edit.\n", source)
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
