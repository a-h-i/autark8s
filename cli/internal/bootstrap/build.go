// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package bootstrap installs what must exist in a cluster before Flux can run: Cilium, the security policies and Flux. All
// of it is built from the files Flux applies, so Flux adopts it unchanged.
package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/gitrepo"
	"github.com/a-h-i/autark8s/cli/internal/platform"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/update"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// Phase is one part of the bootstrap.
type Phase string

const (
	CNI      Phase = "cni"
	Security Phase = "security"
	Flux     Phase = "flux"
)

// Phases are all the parts, in the order they run.
var Phases = []Phase{CNI, Security, Flux}

// Bootstrap is what the phases install in one cluster, built from the project's files.
type Bootstrap struct {
	// Repo is where Flux will sync from, KnownHosts every known_hosts entry it gets, for other hosts too.
	Repo       project.Repo
	KnownHosts []gitrepo.KnownHost

	env     tool.Env
	cluster string
	phases  []Phase

	ciliumVersion string
	ciliumValues  []string
	nodes         int

	policiesFrom string
	policies     []byte

	operatorVersion string
	instance        []byte
	syncRef         string
	knownHosts      string

	deployKey, ageKey []byte
}

// Build reads and builds everything the phases need, in the private folder work. It reaches no cluster, and decrypts nothing.
func Build(ctx context.Context, env tool.Env, github update.GitHub, cluster string, phases []Phase, work string) (*Bootstrap, error) {
	b := &Bootstrap{env: env, cluster: cluster, phases: phases}
	root := env.Root()
	topo, err := topology.ReadCluster(root, cluster)
	if err != nil {
		return nil, err
	}
	b.nodes = len(topo.Nodes)
	for _, rel := range []string{"kustomization.yaml", "cluster-vars.yaml", "controllers/cilium/values.yaml"} {
		rel = filepath.Join("kubernetes", cluster, rel)
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			return nil, fmt.Errorf("no %s", rel)
		}
	}
	if slices.Contains(phases, Flux) {
		if err := b.readRepo(); err != nil {
			return nil, err
		}
	}
	tree := filepath.Join(work, "tree")
	if err := platform.Compose(ctx, env, github, cluster, tree); err != nil {
		return nil, err
	}
	vars, err := substitutions(root, cluster)
	if err != nil {
		return nil, err
	}
	for _, p := range phases {
		switch p {
		case CNI:
			err = b.buildCilium(filepath.Join(tree, "kubernetes"))
		case Security:
			err = b.buildPolicies(ctx, filepath.Join(tree, "kubernetes"), vars)
		case Flux:
			err = b.buildFlux(ctx, filepath.Join(tree, "kubernetes"), vars)
		}
		if err != nil {
			return nil, err
		}
	}
	return b, nil
}

func (b *Bootstrap) readRepo() error {
	var err error
	if b.Repo, err = project.ReadRepo(b.env.Root()); err != nil {
		return err
	}
	lines, err := gitrepo.FluxLines(b.Repo.URL, b.Repo.KnownHosts)
	if errors.Is(err, gitrepo.ErrNoKeys) {
		return fmt.Errorf("repo.known_hosts in %s has %w, so Flux could not check the repository's host: run `autark8s repo host-keys`", project.File, err)
	} else if err != nil {
		return fmt.Errorf("repo.%w", err)
	}
	if len(lines) == 0 {
		return nil
	}
	b.knownHosts = strings.Join(lines, "\n") + "\n"
	b.KnownHosts, err = gitrepo.KnownHosts(lines)
	return err
}

func (b *Bootstrap) buildCilium(kubernetes string) error {
	folder := filepath.Join(kubernetes, "autark8s", "controllers", "cilium")
	docs, err := yamledit.Read(filepath.Join(folder, "helmrelease.yaml"))
	if err != nil {
		return err
	}
	if b.ciliumVersion = scalar(docs[0], "spec", "chart", "spec", "version"); b.ciliumVersion == "" {
		return errors.New("the platform's Cilium HelmRelease names no chart version")
	}
	b.ciliumValues = []string{filepath.Join(folder, "values.yaml"), filepath.Join(kubernetes, b.cluster, "controllers", "cilium", "values.yaml")}
	return nil
}

func (b *Bootstrap) buildPolicies(ctx context.Context, kubernetes string, vars []string) error {
	b.policiesFrom = filepath.Join(b.cluster, "configs", "security")
	if _, err := os.Stat(filepath.Join(kubernetes, b.policiesFrom)); errors.Is(err, os.ErrNotExist) {
		b.policiesFrom = filepath.Join("autark8s", "configs", "security")
	}
	var err error
	b.policies, err = b.build(ctx, filepath.Join(kubernetes, b.policiesFrom), vars)
	return err
}

// buildFlux builds the platform's cluster/ folder as the cluster's own Kustomization does, with the Components it lists.
func (b *Bootstrap) buildFlux(ctx context.Context, kubernetes string, vars []string) error {
	components, err := fluxComponents(topology.EntryFile(b.env.Root(), b.cluster))
	if err != nil {
		return err
	}
	folder, err := os.MkdirTemp(kubernetes, ".bootstrap.")
	if err != nil {
		return err
	}
	kustomization, err := yaml.Marshal(map[string]any{
		"apiVersion": "kustomize.config.k8s.io/v1beta1", "kind": "Kustomization",
		"resources": []string{"../autark8s/cluster"}, "components": components,
	})
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(folder, "kustomization.yaml"), kustomization, 0o600); err != nil {
		return err
	}
	built, err := b.build(ctx, folder, vars)
	if err != nil {
		return err
	}
	docs, err := yamledit.Decode(built)
	if err != nil {
		return err
	}
	for _, d := range docs {
		switch scalar(d, "kind") + " " + scalar(d, "metadata", "name") {
		case "FluxInstance flux":
			if b.instance, err = yaml.Marshal(d); err != nil {
				return err
			}
			b.syncRef = scalar(d, "spec", "sync", "ref")
			if url := scalar(d, "spec", "sync", "url"); url != b.Repo.URL.String() {
				return fmt.Errorf("kubernetes/settings/repo-vars.yaml makes Flux sync from %s, and repo.url in %s is %s: run `autark8s cluster sync %s --files-only`, then commit and push", url, project.File, b.Repo.URL, b.cluster)
			}
		case "ResourceSet flux-operator":
			if inputs := yamledit.Get(yamledit.Get(d.Content[0], "spec"), "inputs"); inputs != nil && len(inputs.Content) > 0 {
				b.operatorVersion = yamledit.Scalar(inputs.Content[0], "version")
			}
		}
	}
	if b.instance == nil {
		return errors.New("the platform's cluster/ builds no FluxInstance named flux")
	}
	if b.operatorVersion == "" {
		return errors.New("the platform's cluster/ builds no ResourceSet named flux-operator with a version")
	}
	return nil
}

// build builds a kustomize folder and substitutes vars in it as Flux does; a variable vars lacks is an error.
func (b *Bootstrap) build(ctx context.Context, folder string, vars []string) ([]byte, error) {
	built, err := b.env.Output(ctx, nil, "kustomize", "build", folder)
	if err != nil {
		return nil, err
	}
	out, err := b.env.OnlyVars(vars).Output(ctx, built, "flux", "envsubst", "--strict")
	if err != nil {
		return nil, fmt.Errorf("substitute the variables of %s: %w", b.cluster, err)
	}
	return out, nil
}

// substitutions are the variables Flux substitutes, as KEY=value: cluster-vars and the settings of kubernetes/settings.
func substitutions(root, cluster string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(root, "kubernetes", "settings", "*-vars.yaml"))
	if err != nil {
		return nil, err
	}
	var vars []string
	for _, file := range append([]string{filepath.Join(root, "kubernetes", cluster, "cluster-vars.yaml")}, files...) {
		raw, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		var m struct {
			Data map[string]string `yaml:"data"`
		}
		if err := yaml.Unmarshal(raw, &m); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		for k, v := range m.Data {
			vars = append(vars, k+"="+v)
		}
	}
	return vars, nil
}

// fluxComponents are the Components of the platform's cluster/ folder that a cluster's entry file lists.
func fluxComponents(entry string) ([]string, error) {
	raw, err := os.ReadFile(entry)
	if err != nil {
		return nil, err
	}
	docs, err := yamledit.Decode(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", entry, err)
	}
	paths := []string{}
	for _, d := range docs {
		if scalar(d, "kind") != "Kustomization" {
			continue
		}
		if list := yamledit.Get(yamledit.Get(d.Content[0], "spec"), "components"); list != nil {
			for _, c := range list.Content {
				paths = append(paths, "../autark8s/cluster/"+c.Value)
			}
		}
	}
	return paths, nil
}

// scalar is the text at path in a document, or empty.
func scalar(doc *yaml.Node, path ...string) string {
	if len(doc.Content) == 0 {
		return ""
	}
	at := doc.Content[0]
	for _, key := range path[:len(path)-1] {
		at = yamledit.Get(at, key)
	}
	return yamledit.Scalar(at, path[len(path)-1])
}

// object is a Kubernetes object to apply, in YAML.
func object(o map[string]any) ([]byte, error) {
	var out bytes.Buffer
	err := yaml.NewEncoder(&out).Encode(o)
	return out.Bytes(), err
}
