// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
// Package component holds the optional parts of the platform a cluster can add, one file each.
package component

import (
	"bytes"
	"embed"
	"io/fs"
	"sort"
	"strings"
	"text/template"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Component is an optional part of the platform a cluster can add.
type Component struct {
	// Name is how a command names it: its layer, then the third party's own name, as infra:openbao.
	Name string
	// Summary says what it is, in one line.
	Summary string
	// Reads are the top-level fields of the cluster's topology file that Requires judges.
	Reads []string
	// Requires refuses a cluster the component cannot work on.
	Requires func(topology.Cluster) error
	// Entries are what it adds to the cluster's kustomization.yaml of each layer: controllers, configs or apps.
	Entries map[string][]kustomization.Entry
	// Flux are the components of the platform's cluster base that the cluster's entry lists, as
	// flux-system/image-automation.
	Flux []string
	// Mark is the layer whose entries show a cluster has the component, when a cluster may replace
	// the others with folders of its own; empty means every layer's.
	Mark string
	// Needs names the components a cluster must have first.
	Needs []string
	// Starters are the folders of files the cluster gets and then owns.
	Starters []Starter
	// Secrets are the encrypted files a person adds before the cluster applies the component.
	Secrets []Secret
	// Changes are the values a person changes in the files the cluster has.
	Changes []Change
}

// ClusterToken stands for the cluster's name in Secret.File and Change.File.
const ClusterToken = "%s"

// Secret is an encrypted file of a Kubernetes Secret that a component expects and does not write.
type Secret struct {
	// File is its path in the project, as kubernetes/%s/apps/zot/zot-sync-credentials.sops.yaml.
	File string
	// Name is the Secret's namespace and name, as zot/zot-sync-credentials.
	Name string
	// Keys are the keys it holds, separated by spaces.
	Keys string
}

// Change is a value in a file of the project that a person sets for their own setup.
type Change struct {
	// File is its path in the project, with ClusterToken for the cluster.
	File string
	// What says which values, in a few words.
	What string
}

// Guidance is what a person does after a component is added, with the cluster filled in.
type Guidance struct {
	// Secrets are the encrypted files to add, with their paths in the project.
	Secrets []Secret
	// Changes are the values to change, with their paths in the project.
	Changes []Change
}

// Guidance returns what a person does after adding the component to p.Cluster.
func (c Component) Guidance(p Project) Guidance {
	var g Guidance
	for _, s := range c.Secrets {
		s.File = strings.ReplaceAll(s.File, ClusterToken, p.Cluster)
		g.Secrets = append(g.Secrets, s)
	}
	for _, ch := range c.Changes {
		ch.File = strings.ReplaceAll(ch.File, ClusterToken, p.Cluster)
		g.Changes = append(g.Changes, ch)
	}
	return g
}

//go:embed all:starters
var starters embed.FS

// StarterFile returns a file of the starters as it is embedded, by its path under starters/.
func StarterFile(name string) ([]byte, error) { return starters.ReadFile("starters/" + name) }

// Project is what a starter's templates know about the project.
type Project struct {
	// Cluster is the cluster the component is added to.
	Cluster string
}

// Starter is one folder of files a cluster gets and then owns.
type Starter struct {
	// From is the folder under starters/.
	From string
	// To is where it goes inside the cluster's folder, as apps/lgtm; it is left alone when it is there.
	To string
}

// Files returns the starter's files for the project, by path inside its folder. A
// file named *.tmpl is a template, with [[ ]] around its actions.
func (c Starter) Files(p Project) (map[string][]byte, error) {
	files := map[string][]byte{}
	root := "starters/" + c.From
	err := fs.WalkDir(starters, root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := starters.ReadFile(path)
		if err != nil {
			return err
		}
		name, isTemplate := strings.CutSuffix(path[len(root)+1:], ".tmpl")
		if !isTemplate {
			files[name] = raw
			return nil
		}
		tmpl, err := template.New(path).Delims("[[", "]]").Parse(string(raw))
		if err != nil {
			return err
		}
		var out bytes.Buffer
		if err := tmpl.Execute(&out, p); err != nil {
			return err
		}
		files[name] = out.Bytes()
		return nil
	})
	return files, err
}

// all is every component; a new one is a file with its variable, added here.
var all = []Component{
	actionsRunnerController,
	arcRunners,
	buildkit,
	cloudNativePG,
	envoyGateway,
	externalSecrets,
	forgejo,
	imageAutomation,
	lgtm,
	openBao,
	radar,
	zot,
}

// Find returns the component with the name.
func Find(name string) (Component, bool) {
	for _, c := range all {
		if c.Name == name {
			return c, true
		}
	}
	return Component{}, false
}

// List returns every component, by name.
func List() []Component {
	out := append([]Component(nil), all...)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
