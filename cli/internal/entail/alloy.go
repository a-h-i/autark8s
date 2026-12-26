// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

const (
	// CredentialFile is the credential a cluster's Alloy writes to the ingest with, in its controllers folder: the Secret
	// alloy/alloy-ingest.
	CredentialFile = "alloy/alloy-ingest.sops.yaml"

	platformAlloy  = platform + "/controllers/alloy"
	alloyNamespace = "alloy"

	settingsFolder    = "kubernetes/settings"
	settingsGenerated = settingsFolder + "/" + Folder
	ingestVarsFile    = "observability-vars.yaml"
)

// alloyNames are the objects of the platform's Alloy that a patch can name without a namespace.
var alloyNames = []string{"alloy", "alloy-node", "alloy-rules"}

var credentialEntry = kustomization.Entry{List: "resources", Value: CredentialFile, Comment: "The credential Alloy writes to the observability cluster with."}

// Alloy is what a person is told about a cluster's Alloy; the zero value is nothing.
type Alloy struct {
	// ByHand says the cluster's own kustomization lists Alloy, so none is derived for it.
	ByHand bool
	// Lacks is the credential file, relative to the project's root, that the cluster needs before it runs Alloy.
	Lacks string
	// NoSignals says the project has an ingest, and the cluster's topology file does not say what it sends there.
	NoSignals bool
	// NoCluster is the ingest's cluster while the project does not have it.
	NoCluster string
}

// alloyParts are what the generated kustomization lists of Alloy; without a writer it lists none.
type alloyParts struct {
	signals []string
	writer  string // write/local or write/remote
}

func (a alloyParts) components() []string {
	if a.writer == "" {
		return nil
	}
	var out []string
	for _, s := range a.signals {
		out = append(out, platformAlloy+"/signals/"+s)
	}
	return append(out, platformAlloy+"/"+a.writer)
}

// planAlloy derives the cluster's Alloy from the ingest and its signals, and lists its credential in the cluster's own
// kustomization while the remote writer reads it. It refuses to leave the cluster's own additions to Alloy without one.
func (p *Plan) planAlloy(controllers string, c topology.Cluster, ingest project.Ingest) (alloyParts, error) {
	signals, err := c.Signals()
	if err != nil {
		return alloyParts{}, err
	}
	if ingest.Cluster != "" {
		if _, err := os.Stat(topology.ClusterFile(p.root, ingest.Cluster)); errors.Is(err, os.ErrNotExist) {
			p.Alloy.NoCluster = ingest.Cluster
		} else if err != nil {
			return alloyParts{}, err
		}
	}
	if p.Alloy.ByHand, err = project.ListsAlloy(p.root, c.Name); err != nil || p.Alloy.ByHand {
		return alloyParts{}, err
	}
	p.Alloy.NoSignals = ingest.Stated() && !c.StatesSignals()
	credential := path.Join(controllers, CredentialFile)
	parts := alloyParts{signals: signals}
	switch {
	case !ingest.Stated() || len(signals) == 0:
	case ingest.Cluster == c.Name:
		parts.writer = "write/local"
	case exists(filepath.Join(p.root, credential)):
		parts.writer = "write/remote"
	default:
		p.Alloy.Lacks = credential
	}
	if parts.writer == "" {
		if err := p.refuseAdditions(controllers, c.Name); err != nil {
			return parts, err
		}
	}
	own := path.Join(controllers, "kustomization.yaml")
	listed, err := lists(filepath.Join(p.root, own), credentialEntry.List, CredentialFile)
	switch {
	case err != nil:
		return parts, err
	case parts.writer == "write/remote" && !listed:
		p.lists[own] = append(p.lists[own], credentialEntry)
	case parts.writer != "write/remote" && listed:
		p.edit(own, func(file string) error { return kustomization.Remove(file, credentialEntry) })
	}
	return parts, nil
}

// refuseAdditions refuses a cluster that adds to Alloy in its own kustomization, for a plan that gives it none.
func (p *Plan) refuseAdditions(controllers, cluster string) error {
	added, err := additions(filepath.Join(p.root, controllers))
	if err != nil || len(added) == 0 {
		return err
	}
	why := "it would run none"
	if p.Alloy.NoSignals {
		why = "it would run none without telemetry.signals in its topology file"
	}
	if p.Alloy.Lacks != "" {
		why = "it would run none without its credential, " + p.Alloy.Lacks
	}
	return fmt.Errorf("the cluster %s adds to Alloy, and %s: take %s out of %s first", cluster, why, strings.Join(added, ", "), path.Join(controllers, "kustomization.yaml"))
}

// refuseNoIngest refuses to leave a project without an ingest while a cluster lists Alloy itself, adds to it or runs LGTM.
func refuseNoIngest(root string) error {
	clusters, err := topology.EntryFiles(root)
	if err != nil {
		return err
	}
	var needs []string
	for _, c := range clusters {
		byHand, err := project.ListsAlloy(root, c.Cluster)
		if err != nil {
			return err
		}
		if byHand {
			needs = append(needs, fmt.Sprintf("the cluster %s lists Alloy itself: take the entries of %s and %s out of %s first", c.Cluster, project.PlatformAlloy, CredentialFile, project.OwnControllers(c.Cluster)))
		} else {
			added, err := additions(filepath.Join(root, "kubernetes", c.Cluster, "controllers"))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if len(added) > 0 {
				needs = append(needs, fmt.Sprintf("the cluster %s adds to Alloy, and it would run none: take %s out of %s first", c.Cluster, strings.Join(added, ", "), project.OwnControllers(c.Cluster)))
			}
		}
		lgtm, err := project.RunsLGTM(root, c.Cluster)
		if err != nil {
			return err
		}
		if lgtm {
			needs = append(needs, fmt.Sprintf("the cluster %s runs LGTM, whose listener and certificate take the ingest's name: take lgtm out of kubernetes/%s/apps/kustomization.yaml first", c.Cluster, c.Cluster))
		}
	}
	if len(needs) == 0 {
		return nil
	}
	return fmt.Errorf("the project would have no observability.ingest:\n  %s", strings.Join(needs, "\n  "))
}

// compareIngest compares the settings that hold the ingest's address, which move to the generated folder from where
// v0.2 kept them.
func (p *Plan) compareIngest(url string) error {
	vars, err := render(project.File, []any{observabilityVars(url)})
	if err != nil {
		return err
	}
	list, err := render(project.File, []any{struct {
		APIVersion string   `yaml:"apiVersion"`
		Kind       string   `yaml:"kind"`
		Resources  []string `yaml:"resources"`
	}{"kustomize.config.k8s.io/v1beta1", "Kustomization", []string{ingestVarsFile}}})
	if err != nil {
		return err
	}
	for _, f := range []struct {
		path    string
		content []byte
	}{{settingsGenerated + "/" + ingestVarsFile, vars}, {settingsGenerated + "/kustomization.yaml", list}, {settingsFolder + "/" + ingestVarsFile, nil}} {
		if err := p.compare(f.path, f.content); err != nil {
			return err
		}
	}
	file := settingsFolder + "/kustomization.yaml"
	entries, err := kustomization.Values(filepath.Join(p.root, file), "resources")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	for i, e := range entries {
		entries[i] = path.Clean(e)
	}
	if slices.Contains(entries, ingestVarsFile) || !slices.Contains(entries, Folder) {
		p.edit(file, func(file string) error { return kustomization.Replace(file, "resources", ingestVarsFile, Folder) })
	}
	return nil
}

// overlay is what additions reads of a kustomization.
type overlay struct {
	Namespace  string   `yaml:"namespace"`
	Resources  []string `yaml:"resources"`
	Components []string `yaml:"components"`
	Strategic  []string `yaml:"patchesStrategicMerge"`
	Patches    []struct {
		Path   string `yaml:"path"`
		Patch  string `yaml:"patch"`
		Target target `yaml:"target"`
	} `yaml:"patches"`
	ConfigMaps []target `yaml:"configMapGenerator"`
	Secrets    []target `yaml:"secretGenerator"`
}

// target is what a patch is aimed at, or what a generator makes.
type target struct {
	Name      string `yaml:"name"`
	Namespace string `yaml:"namespace"`
}

// isAlloy says whether a patch aimed at t can be for Alloy: by the namespace, or by a name of its own without one.
func (t target) isAlloy() bool {
	return t.inAlloy() || t.Namespace == "" && slices.Contains(alloyNames, t.Name)
}

func (t target) inAlloy() bool { return t.Namespace == alloyNamespace }

// additions are the entries of the kustomization in folder that are in the platform's Alloy or aimed at it, but for the
// credential and the generated folder: they do not build, or do not apply, without it.
func additions(folder string) ([]string, error) {
	k, err := readOverlay(folder)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range slices.Concat(k.Resources, k.Components, k.Strategic) {
		if name := path.Clean(e); name != Folder && name != CredentialFile && aimsAtAlloy(folder, e, 0) {
			out = append(out, e)
		}
	}
	for _, p := range k.Patches {
		if p.Target.isAlloy() || p.Path != "" && aimsAtAlloy(folder, p.Path, 0) || inAlloy([]byte(p.Patch)) {
			name := p.Path
			if name == "" {
				name = strings.TrimSpace("the patch of " + p.Target.Name)
			}
			out = append(out, name)
		}
	}
	for _, g := range slices.Concat(k.ConfigMaps, k.Secrets) {
		if g.inAlloy() {
			out = append(out, "the generator of "+g.Name)
		}
	}
	return out, nil
}

// maxDepth is how many folders deep an entry is followed: a kustomization that takes itself in ends there.
const maxDepth = 8

// aimsAtAlloy says whether the entry, a file or a folder relative to folder, is part of the platform's Alloy, or holds an
// object of its namespace. What can't be read is not: the kustomize check reports it.
func aimsAtAlloy(folder, entry string, depth int) bool {
	if _, part, ok := strings.Cut(path.Clean(entry), "autark8s/controllers/"); ok {
		return part == "alloy" || strings.HasPrefix(part, "alloy/")
	}
	at := filepath.Join(folder, filepath.FromSlash(entry))
	info, err := os.Stat(at)
	if err != nil || depth == maxDepth {
		return false
	}
	if !info.IsDir() {
		raw, err := os.ReadFile(at)
		return err == nil && inAlloy(raw)
	}
	k, err := readOverlay(at)
	if err != nil {
		return false
	}
	if k.Namespace == alloyNamespace || slices.ContainsFunc(slices.Concat(k.ConfigMaps, k.Secrets), target.inAlloy) {
		return true
	}
	files := slices.Concat(k.Resources, k.Components, k.Strategic)
	for _, p := range k.Patches {
		if p.Target.isAlloy() || inAlloy([]byte(p.Patch)) {
			return true
		}
		if p.Path != "" {
			files = append(files, p.Path)
		}
	}
	return slices.ContainsFunc(files, func(e string) bool { return aimsAtAlloy(at, e, depth+1) })
}

// inAlloy says whether a document of raw is an object in Alloy's namespace.
func inAlloy(raw []byte) bool {
	docs, err := yamledit.Decode(raw)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(docs, func(d *yaml.Node) bool {
		return len(d.Content) > 0 && yamledit.Scalar(yamledit.Get(d.Content[0], "metadata"), "namespace") == alloyNamespace
	})
}

func readOverlay(folder string) (overlay, error) {
	var k overlay
	file := kustomization.File(folder)
	raw, err := os.ReadFile(file)
	if err != nil {
		return k, err
	}
	if err := yaml.Unmarshal(raw, &k); err != nil {
		return k, fmt.Errorf("%s: %w", file, err)
	}
	return k, nil
}
