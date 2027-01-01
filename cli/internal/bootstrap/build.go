// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package bootstrap installs what must exist in a cluster before Flux can run: Cilium, the security policies and Flux. All
// of it is built from the files Flux applies, so Flux adopts it unchanged.
package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/gitrepo"
	"github.com/a-h-i/autark8s/cli/internal/platform"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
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
func Build(ctx context.Context, env tool.Env, github release.GitHub, c topology.Cluster, phases []Phase, work string) (*Bootstrap, error) {
	cluster := c.Name
	b := &Bootstrap{env: env, cluster: cluster, phases: phases, nodes: len(c.Nodes)}
	root := env.Root()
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
	if err := platform.Compose(ctx, env, github, platform.Unreached{}, cluster, tree); err != nil {
		return nil, err
	}
	vars, err := substitutions(root, cluster)
	if err != nil {
		return nil, err
	}
	kubernetes := filepath.Join(tree, "kubernetes")
	for _, p := range phases {
		switch p {
		case CNI:
			err = b.buildCilium(kubernetes)
		case Security:
			err = b.buildPolicies(ctx, kubernetes, vars)
		case Flux:
			err = b.buildFlux(ctx, kubernetes, vars)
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
	docs, err := documents(filepath.Join(folder, "helmrelease.yaml"))
	if err != nil {
		return err
	}
	if b.ciliumVersion, _ = docs[0].Get("spec", "chart", "spec", "version").Text(); b.ciliumVersion == "" {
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
	kustomization, err := yamledit.Marshal(map[string]any{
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
	file, err := yamledit.Parse(built)
	if err != nil {
		return err
	}
	for _, d := range file.Docs() {
		kind, _ := d.Get("kind").Text()
		name, _ := d.Get("metadata", "name").Text()
		switch kind + " " + name {
		case "FluxInstance flux":
			var instance any
			if err := d.Decode(&instance); err != nil {
				return err
			}
			if b.instance, err = yamledit.Marshal(instance); err != nil {
				return err
			}
			b.syncRef, _ = d.Get("spec", "sync", "ref").Text()
			if url, _ := d.Get("spec", "sync", "url").Text(); url != b.Repo.URL.String() {
				return fmt.Errorf("kubernetes/settings/repo-vars.yaml makes Flux sync from %s, and repo.url in %s is %s: run `autark8s cluster sync %s --files-only`, then commit and push", url, project.File, b.Repo.URL, b.cluster)
			}
		case "ResourceSet flux-operator":
			if inputs := d.Get("spec", "inputs").Items(); len(inputs) > 0 {
				b.operatorVersion, _ = inputs[0].Get("version").Text()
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
	files, err := fs.Glob(os.DirFS(root), "kubernetes/settings/*-vars.yaml")
	if err != nil {
		return nil, err
	}
	var vars []string
	for _, file := range append([]string{filepath.Join("kubernetes", cluster, "cluster-vars.yaml")}, files...) {
		file = filepath.Join(root, file)
		docs, err := documents(file)
		if err != nil {
			return nil, err
		}
		var m struct {
			Data map[string]string `yaml:"data"`
		}
		if err := docs[0].Decode(&m); err != nil {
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
	docs, err := documents(entry)
	if err != nil {
		return nil, err
	}
	paths := []string{}
	for _, d := range docs {
		if kind, _ := d.Get("kind").Text(); kind != "Kustomization" {
			continue
		}
		for _, item := range d.Get("spec", "components").Items() {
			component, _ := item.Text()
			paths = append(paths, "../autark8s/cluster/"+component)
		}
	}
	return paths, nil
}

// documents is the content of each document of the YAML file at path.
func documents(path string) ([]*yamledit.Node, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	file, err := yamledit.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return file.Docs(), nil
}
