// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

const (
	// Gateway is the component whose kinds the stack uses.
	Gateway = "infra:envoy-gateway"

	listFile        = "ingest-htpasswd.sops.yaml"
	storeFile       = "object-storage.yaml"
	storeEgressFile = "object-storage-egress.yaml"
	alertEgressFile = "alertmanager-egress.yaml"
	storeEndpoint   = "S3_ENDPOINT"
	storeRegion     = "S3_REGION"

	signInFile = settingsFolder + "/operator-oidc-vars.yaml"
	// The hosts the starter's files name in place of a person's own.
	startersSignIn = "idp.example.com"
	startersSwitch = "deadman.example.com"
)

// Stack is what a person is told about the LGTM that a cluster gets as the project's ingest. The zero value is nothing: the cluster runs
// LGTM, or is not the ingest.
type Stack struct {
	Cluster string
	// Listed says the plan lists the stack, which waits for nothing.
	Listed bool
	// Others are the clusters that still list a stack.
	Others []OtherStack
	// Missing are the things the stack waits for.
	Missing []Missing
	// SignIn and Switch are the files that still have the starter's sign-in provider, and its host of the dead man's switch. The stack
	// does not wait for them.
	SignIn, Switch string
}

// OtherStack is a cluster that lists a stack in its apps' kustomization, File, relative to the project's root.
type OtherStack struct{ Cluster, File string }

// Lack is what is wrong with a thing the stack waits for.
type Lack int

const (
	// NoGateway is a cluster without the shared gateway.
	NoGateway Lack = iota + 1
	// NoFile is a file that a kustomization names, or that is to list the stack, and that is not there.
	NoFile
	// NoPlatform is a folder that does not take in the platform's stack.
	NoPlatform
	// NoValue is a Secret whose Keys are empty or not there.
	NoValue
	// StartersValue is the object store's ConfigMap whose Keys are the starter's, or empty.
	StartersValue
	// StartersHost is an egress policy that names the starter's object store, Host.
	StartersHost
	// NoPassword is the ingest's list, while no writer has a password to put in it.
	NoPassword
	// NeedsAdmin is the ingest's list, which only a key that opens the writers' passwords can make.
	NeedsAdmin
)

// Missing is one thing the stack waits for.
type Missing struct {
	Lack Lack
	// File is relative to the project's root.
	File string
	// NamedBy is the kustomization that names a missing file.
	NamedBy string
	// Secret is the namespace and name of the Secret a file is to hold.
	Secret string
	Keys   []string
	Host   string
}

// listState is what can be told of the ingest's list of users.
type listState struct {
	// ready says it is there with a user, or that the plan makes it.
	ready bool
	// sealed says a password is there for it, and none that this plan opens.
	sealed bool
}

// listOf tells of the ingest's list, for a plan whose stack otherwise can be listed or not.
type listOf func(p *Plan, ready bool) (listState, error)

// planStack writes the starter's folders of the stack for a cluster that is the ingest and runs none, works out what the stack waits
// for, and has the rest of the plan take the stack as running when that is nothing.
func (p *Plan) planStack(list listOf) error {
	if p.ingest.Cluster == "" || p.ingest.Cluster != p.cluster {
		return nil
	}
	if runs, err := project.RunsLGTM(p.root, p.cluster); err != nil || runs {
		return err
	}
	if err := p.examineStack(); err != nil {
		return err
	}
	ready := p.Stack.waitsForNothing()
	is, err := list(p, ready)
	if err != nil {
		return err
	}
	if !is.ready {
		lack := NoPassword
		if is.sealed {
			lack = NeedsAdmin
		}
		p.Stack.Missing = append(p.Stack.Missing, Missing{Lack: lack, File: listPath(p.cluster)})
	}
	p.Stack.Listed = ready && is.ready
	p.passwords.receives = p.Stack.Listed
	return nil
}

func (s Stack) waitsForNothing() bool { return len(s.Missing)+len(s.Others) == 0 }

func listPath(cluster string) string { return path.Join(LGTMFolder(cluster), listFile) }

// examineStack plans the starter's files that the ingest's cluster lacks, and notes what its stack waits for but for the ingest's list.
func (p *Plan) examineStack() error {
	cluster := p.ingest.Cluster
	p.Stack = Stack{Cluster: cluster}
	if err := p.addStarters(cluster); err != nil {
		return err
	}
	folder := topology.KubernetesDir(p.root, cluster)
	gateway, err := kustomization.Reaches(filepath.Join(folder, "controllers"), "controllers/envoy-gateway")
	if err != nil {
		return err
	}
	if !gateway {
		p.lacks(Missing{Lack: NoGateway})
	}
	for _, layer := range slices.Sorted(maps.Keys(component.LGTM.Entries)) {
		own := p.kustomizationIn(path.Join("kubernetes", cluster, layer))
		if there, err := p.has(own); err != nil {
			return err
		} else if !there {
			p.lacks(Missing{Lack: NoFile, File: own})
		}
	}
	named := stackFiles{plan: p, seen: map[string]bool{}}
	for _, s := range component.LGTM.Starters {
		if err := named.read(path.Join("kubernetes", cluster, s.To)); err != nil {
			return err
		}
	}
	if !named.platform {
		p.lacks(Missing{Lack: NoPlatform, File: p.kustomizationIn(LGTMFolder(cluster))})
	}
	starters, err := startersStore()
	if err != nil {
		return err
	}
	for _, file := range named.files {
		if err := p.examineFile(file, starters); err != nil {
			return err
		}
	}
	if there, err := p.names(signInFile, startersSignIn); err != nil {
		return err
	} else if there {
		p.Stack.SignIn = signInFile
	}
	return p.noteOtherStacks()
}

func (p *Plan) lacks(m Missing) { p.Stack.Missing = append(p.Stack.Missing, m) }

// noteOtherStacks notes the project's other clusters whose apps list a stack.
func (p *Plan) noteOtherStacks() error {
	all, _, err := LGTMStacks(p.root)
	for _, cluster := range all {
		if cluster != p.ingest.Cluster {
			p.Stack.Others = append(p.Stack.Others, OtherStack{cluster, p.kustomizationIn(path.Join("kubernetes", cluster, "apps"))})
		}
	}
	return err
}

// addStarters plans the files of the stack's starters that are not there, in each folder without a kustomization.
func (p *Plan) addStarters(cluster string) error {
	for _, s := range component.LGTM.Starters {
		folder := path.Join("kubernetes", cluster, s.To)
		if exists(filepath.Join(p.root, p.kustomizationIn(folder))) {
			continue
		}
		files, err := s.Files(component.Project{Cluster: cluster})
		if err != nil {
			return err
		}
		for _, name := range slices.Sorted(maps.Keys(files)) {
			rel := path.Join(folder, name)
			if there, err := p.has(rel); err != nil {
				return err
			} else if there {
				continue
			}
			if err := p.compare(rel, files[name]); err != nil {
				return err
			}
		}
	}
	return nil
}

// kustomizationIn is the kustomization of the folder, both relative to the project's root.
func (p *Plan) kustomizationIn(folder string) string {
	return path.Join(folder, filepath.Base(kustomization.File(filepath.Join(p.root, folder))))
}

// has says whether the file or folder at rel is there, or is one the plan makes.
func (p *Plan) has(rel string) (bool, error) {
	if _, err := os.Stat(filepath.Join(p.root, rel)); err == nil {
		return true, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	return slices.ContainsFunc(p.Changes, func(c Change) bool {
		return c.Action == Create && (c.Path == rel || strings.HasPrefix(c.Path, rel+"/"))
	}), nil
}

// namedFile is a file that a kustomization names, both relative to the project's root.
type namedFile struct{ file, by string }

// stackFiles are the files of the project that the stack's kustomizations name, and whether one takes in the platform's stack.
type stackFiles struct {
	plan     *Plan
	seen     map[string]bool
	files    []namedFile
	platform bool
}

// fileNames is what a kustomization names files in.
type fileNames struct {
	Resources       []string    `yaml:"resources"`
	Bases           []string    `yaml:"bases"`
	Components      []string    `yaml:"components"`
	Strategic       []string    `yaml:"patchesStrategicMerge"`
	CRDs            []string    `yaml:"crds"`
	Configurations  []string    `yaml:"configurations"`
	Generators      []string    `yaml:"generators"`
	Transformers    []string    `yaml:"transformers"`
	Validators      []string    `yaml:"validators"`
	Patches         []pathOf    `yaml:"patches"`
	JSON            []pathOf    `yaml:"patchesJson6902"`
	Replacements    []pathOf    `yaml:"replacements"`
	ConfigMaps      []filesFrom `yaml:"configMapGenerator"`
	SecretGenerator []filesFrom `yaml:"secretGenerator"`
	OpenAPI         pathOf      `yaml:"openapi"`
}

type pathOf struct {
	Path string `yaml:"path"`
}

type filesFrom struct {
	Files []string `yaml:"files"`
	Envs  []string `yaml:"envs"`
	Env   string   `yaml:"env"`
}

// all are the entries, without what is written in place and what is fetched.
func (k fileNames) all() []string {
	out := slices.DeleteFunc(slices.Concat(k.Resources, k.Bases, k.Components), isRepository)
	out = slices.Concat(out, k.Strategic, k.CRDs, k.Configurations, k.Generators, k.Transformers, k.Validators)
	for _, p := range slices.Concat(k.Patches, k.JSON, k.Replacements, []pathOf{k.OpenAPI}) {
		out = append(out, p.Path)
	}
	for _, g := range slices.Concat(k.ConfigMaps, k.SecretGenerator) {
		for _, entry := range g.Files {
			if _, file, keyed := strings.Cut(entry, "="); keyed {
				entry = file
			}
			out = append(out, entry)
		}
		out = append(append(out, g.Envs...), g.Env)
	}
	return slices.DeleteFunc(out, func(entry string) bool {
		return entry == "" || strings.HasPrefix(entry, "{") || strings.ContainsRune(entry, '\n') || strings.Contains(entry, "://")
	})
}

// isRepository says whether kustomize fetches the resource with git, in the forms that name no scheme.
func isRepository(entry string) bool {
	return strings.HasPrefix(entry, "git@") || strings.HasPrefix(entry, "git::") || strings.HasPrefix(entry, "github.com/") ||
		strings.Contains(entry, "?ref=") || strings.Contains(entry, "?version=")
}

// read takes in what the kustomization in folder names, and those of the folders it lists. A sync itself settles the entries of the
// derived folder, of the Slack file and of the ingest's list.
func (s *stackFiles) read(folder string) error {
	if s.seen[folder] {
		return nil
	}
	s.seen[folder] = true
	own := s.plan.kustomizationIn(folder)
	raw, err := s.plan.text(own)
	if errors.Is(err, os.ErrNotExist) {
		s.files = append(s.files, namedFile{file: own})
		return nil
	} else if err != nil {
		return err
	}
	var k fileNames
	if err := decode(raw, &k); err != nil {
		return fmt.Errorf("%s: %w", own, err)
	}
	lgtm := LGTMFolder(s.plan.ingest.Cluster)
	settled := []string{path.Join(lgtm, Folder), path.Join(lgtm, SlackFile), path.Join(lgtm, listFile)}
	for _, entry := range k.all() {
		file := path.Join(folder, entry)
		if within := "/" + path.Clean(entry); strings.Contains(within, "/autark8s/") {
			s.platform = s.platform || strings.HasSuffix(within, "/autark8s/apps/lgtm")
			continue
		}
		if slices.Contains(settled, file) {
			continue
		}
		if s.isFolder(file) {
			if err := s.read(file); err != nil {
				return err
			}
			continue
		}
		if named := (namedFile{file, own}); !slices.Contains(s.files, named) {
			s.files = append(s.files, named)
		}
	}
	return nil
}

func (s *stackFiles) isFolder(rel string) bool {
	if info, err := os.Stat(filepath.Join(s.plan.root, rel)); err == nil {
		return info.IsDir()
	}
	return slices.ContainsFunc(s.plan.Changes, func(c Change) bool { return strings.HasPrefix(c.Path, rel+"/") })
}

// examineFile notes what the stack waits for in a file its kustomizations name.
func (p *Plan) examineFile(named namedFile, starters map[string]string) error {
	folder := LGTMFolder(p.ingest.Cluster)
	secret := stackSecret(p.ingest.Cluster, named.file)
	keys := strings.Fields(secret.Keys)
	if there, err := p.has(named.file); err != nil {
		return err
	} else if !there {
		p.lacks(Missing{Lack: NoFile, File: named.file, NamedBy: named.by, Secret: secret.Name, Keys: keys})
		return nil
	}
	switch named.file {
	case secret.File:
		return p.examineSecret(secret, keys)
	case path.Join(folder, storeFile):
		return p.examineStore(named.file, starters)
	case path.Join(folder, storeEgressFile):
		if has, err := p.names(named.file, starters[storeEndpoint]); err != nil {
			return err
		} else if has {
			p.lacks(Missing{Lack: StartersHost, File: named.file, Host: starters[storeEndpoint]})
		}
	case path.Join(folder, alertEgressFile):
		if has, err := p.names(named.file, startersSwitch); err != nil {
			return err
		} else if has {
			p.Stack.Switch = named.file
		}
	}
	return nil
}

// stackSecret is the Secret of the stack that a person makes in the file, or the zero value.
func stackSecret(cluster, file string) component.Secret {
	for _, s := range component.LGTM.Guidance(component.Project{Cluster: cluster}).Secrets {
		if s.File == file {
			return s
		}
	}
	return component.Secret{}
}

// examineSecret notes the keys without a value, which needs no age key: sops leaves an empty value as it is.
func (p *Plan) examineSecret(secret component.Secret, keys []string) error {
	raw, err := p.text(secret.File)
	if err != nil {
		return err
	}
	s, err := parseSecret(secret.File, raw)
	if err != nil {
		return err
	}
	if empty := slices.DeleteFunc(keys, func(key string) bool { return s.value(key) != "" }); len(empty) > 0 {
		p.lacks(Missing{Lack: NoValue, File: secret.File, Secret: secret.Name, Keys: empty})
	}
	return nil
}

// examineStore notes the values of the object store that are the starter's or empty. The region is not judged: the starter's may be
// a real one.
func (p *Plan) examineStore(file string, starters map[string]string) error {
	raw, err := p.text(file)
	if err != nil {
		return err
	}
	have, err := configMapData(file, raw)
	if err != nil {
		return err
	}
	var left []string
	for _, key := range slices.Sorted(maps.Keys(starters)) {
		if key != storeRegion && (have[key] == "" || have[key] == starters[key]) {
			left = append(left, key)
		}
	}
	if len(left) > 0 {
		p.lacks(Missing{Lack: StartersValue, File: file, Keys: left})
	}
	return nil
}

// startersStore is the object store the starter has as an example.
func startersStore() (map[string]string, error) {
	raw, err := component.StarterFile("lgtm/" + storeFile)
	if err != nil {
		return nil, err
	}
	return configMapData(storeFile, raw)
}

func configMapData(file string, raw []byte) (map[string]string, error) {
	var m struct {
		Data map[string]string `yaml:"data"`
	}
	if err := decode(raw, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return m.Data, nil
}

// names says whether a value in the YAML file at rel has the text; a comment is no value, and a missing file has none.
func (p *Plan) names(rel, text string) (bool, error) {
	raw, err := p.text(rel)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	file, err := yamledit.Parse(raw)
	if err != nil {
		return false, fmt.Errorf("%s: %w", rel, err)
	}
	for _, doc := range file.Docs() {
		var value any
		if err := doc.Decode(&value); err != nil {
			return false, fmt.Errorf("%s: %w", rel, err)
		}
		if holdsText(value, text) {
			return true, nil
		}
	}
	return false, nil
}

func holdsText(value any, text string) bool {
	switch v := value.(type) {
	case string:
		return strings.Contains(v, text)
	case []any:
		return slices.ContainsFunc(v, func(item any) bool { return holdsText(item, text) })
	case map[string]any:
		return slices.ContainsFunc(slices.Collect(maps.Values(v)), func(item any) bool { return holdsText(item, text) })
	}
	return false
}

// listStack lists the stack in the cluster's apps, and its alert rules where no folder of the person's own takes them in.
func (p *Plan) listStack() error {
	for _, layer := range slices.Sorted(maps.Keys(component.LGTM.Entries)) {
		folder := path.Join("kubernetes", p.cluster, layer)
		taken, err := kustomization.Folders(filepath.Join(p.root, folder))
		if err != nil {
			return err
		}
		if slices.Contains(taken, filepath.Join(p.root, folder, "lgtm")) {
			continue
		}
		if err := p.addEntries(p.kustomizationIn(folder), component.LGTM.Entries[layer]...); err != nil {
			return err
		}
	}
	return nil
}

// listInFiles tells of the ingest's list without a key, and plans nothing.
func listInFiles(p *Plan, _ bool) (listState, error) {
	if ready, err := p.hasUsers(); err != nil || ready {
		return listState{ready: ready}, err
	}
	writers, err := p.writers()
	if err != nil {
		return listState{}, err
	}
	for _, w := range writers {
		if none, err := lacksPassword(p.root, w); err != nil {
			return listState{}, err
		} else if !none {
			return listState{sealed: true}, nil
		}
	}
	return listState{}, nil
}

// hasUsers says whether the ingest's list is there and not empty.
func (p *Plan) hasUsers() (bool, error) {
	list := listPath(p.ingest.Cluster)
	raw, err := os.ReadFile(filepath.Join(p.root, list))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	s, err := parseSecret(list, raw)
	return s.value(listKey) != "", err
}

// tryList plans the ingest's list with the writers in bring, as if the ingest ran LGTM. The plan keeps a new list only when the stack is
// ready but for it, so that a stack that waits gets none.
func (p *Plan) tryList(ctx context.Context, env tool.Env, bring []writer, ready bool) (listState, error) {
	there := exists(filepath.Join(p.root, listPath(p.ingest.Cluster)))
	made := *p
	made.passwords.receives = true
	if err := made.bringIn(ctx, env, bring); err != nil {
		return listState{}, err
	}
	is := listState{ready: made.passwords.list != "", sealed: len(made.Passwords.Unopened) > 0}
	if !is.ready {
		var err error
		if is.ready, err = made.hasUsers(); err != nil {
			return is, err
		}
	}
	if there || ready && is.ready {
		*p = made
		return is, nil
	}
	p.Passwords.Ingest, p.Passwords.NoReceiver = p.ingest.Cluster, true
	return is, nil
}

// StackNotes is what the LGTM of the project's ingest waits for, as its files are.
func StackNotes(root string) (Stack, error) {
	ingest, err := project.ReadIngest(root)
	if err != nil || ingest.Cluster == "" || !onFlux(root, ingest.Cluster) {
		return Stack{}, err
	}
	p := newPlan(root)
	p.ingest, p.cluster = ingest, ingest.Cluster
	err = p.planStack(listInFiles)
	return p.Stack, err
}

// onFlux says whether the project has the cluster, with its files for Flux.
func onFlux(root, cluster string) bool {
	return exists(topology.EntryFile(root, cluster)) && exists(topology.ClusterFile(root, cluster))
}
