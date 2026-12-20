// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

type componentCatalog struct {
	shown  map[string]ComponentInfo
	hidden map[string]bool
}

type componentsFile struct {
	Components map[string]struct {
		Label  string `yaml:"label"`
		Layer  string `yaml:"layer"`
		Hidden bool   `yaml:"hidden"`
	} `yaml:"components"`
}

type configMapGenEntry struct {
	Name      string `yaml:"name"`
	Namespace string `yaml:"namespace"`
}

type kustomizationFile struct {
	Resources          []string            `yaml:"resources"`
	Components         []string            `yaml:"components"`
	NameSuffix         string              `yaml:"nameSuffix"`
	ConfigMapGenerator []configMapGenEntry `yaml:"configMapGenerator"`
}

type kubeObject struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	Metadata   struct {
		Name      string `yaml:"name"`
		Namespace string `yaml:"namespace"`
	} `yaml:"metadata"`
}

func loadComponentCatalog(catalogPath string) (componentCatalog, error) {
	raw, err := os.ReadFile(catalogPath)
	if err != nil {
		return componentCatalog{}, err
	}
	var cf componentsFile
	if err := yaml.Unmarshal(raw, &cf); err != nil {
		return componentCatalog{}, err
	}
	cat := componentCatalog{
		shown:  make(map[string]ComponentInfo, len(cf.Components)),
		hidden: make(map[string]bool),
	}
	for id, c := range cf.Components {
		if c.Hidden {
			cat.hidden[id] = true
			continue
		}
		cat.shown[id] = ComponentInfo{ID: id, Label: c.Label, Layer: c.Layer}
	}
	return cat, nil
}

// extractClusterOutcome collects added components and Kubernetes resources from modified or added
// kustomizations and newly added YAML files without running kustomize build.
func extractClusterOutcome(root, repoDir, cluster string, files []ChangedFile, catalog componentCatalog) ([]ComponentInfo, []ResourceInfo, error) {
	compSeen := map[string]ComponentInfo{}
	resSeen := map[ResourceInfo]bool{}

	changedKustomizations := map[string]bool{}
	for _, f := range files {
		if (f.Status == "M" || f.Status == "A") && isClusterLayerKustomization(f.Path, cluster) {
			changedKustomizations[filepath.ToSlash(filepath.Dir(f.Path))] = true
		}
	}

	for _, f := range files {
		if (f.Status != "M" && f.Status != "A") || !isClusterLayerKustomization(f.Path, cluster) {
			continue
		}
		layerDir := filepath.ToSlash(filepath.Dir(f.Path))
		added, addedCMs, nameSuffix, err := addedKustomizationDiff(repoDir, f.Path, f.Status == "A")
		if err != nil {
			return nil, nil, err
		}
		for _, cm := range addedCMs {
			if cm.Name != "" {
				resSeen[ResourceInfo{Kind: "ConfigMap", Name: cm.Name, Namespace: cm.Namespace}] = true
			}
		}
		for _, entry := range added {
			if !strings.Contains(entry, "autark8s/") && changedKustomizations[path.Clean(path.Join(layerDir, entry))] {
				continue
			}
			id, platformSubdir := resolveEntry(layerDir, entry)
			if id != "" && !catalog.hidden[id] {
				if info, ok := catalog.shown[id]; ok {
					compSeen[id] = info
				} else if _, exists := compSeen[id]; !exists {
					compSeen[id] = ComponentInfo{ID: id, Label: id, Layer: filepath.Base(layerDir)}
				}
			}
			if platformSubdir != "" {
				if err := collectYAMLResources(filepath.Join(root, "kubernetes", filepath.FromSlash(platformSubdir)), nameSuffix, resSeen); err != nil {
					return nil, nil, err
				}
			} else if id != "" && (strings.HasPrefix(entry, "./") || !strings.Contains(entry, "autark8s/")) {
				baseDir := filepath.Join(root, "kubernetes", filepath.Base(layerDir), id)
				if err := collectYAMLResources(baseDir, nameSuffix, resSeen); err != nil {
					return nil, nil, err
				}
			}
		}
	}

	for _, f := range files {
		if f.Status != "A" {
			continue
		}
		base := filepath.Base(f.Path)
		if base == "kustomization.yaml" || base == "kustomization.yml" {
			continue
		}
		if !strings.HasSuffix(base, ".yaml") && !strings.HasSuffix(base, ".yml") {
			continue
		}
		if err := readYAMLResources(filepath.Join(repoDir, filepath.FromSlash(f.Path)), "", resSeen); err != nil {
			return nil, nil, err
		}
	}

	comps := make([]ComponentInfo, 0, len(compSeen))
	for _, c := range compSeen {
		comps = append(comps, c)
	}
	slices.SortFunc(comps, func(a, b ComponentInfo) int {
		return strings.Compare(a.ID, b.ID)
	})

	resources := make([]ResourceInfo, 0, len(resSeen))
	for r := range resSeen {
		resources = append(resources, r)
	}
	slices.SortFunc(resources, func(a, b ResourceInfo) int {
		if a.Kind != b.Kind {
			return strings.Compare(a.Kind, b.Kind)
		}
		if a.Namespace != b.Namespace {
			return strings.Compare(a.Namespace, b.Namespace)
		}
		return strings.Compare(a.Name, b.Name)
	})
	return comps, resources, nil
}

func isClusterLayerKustomization(relPath, cluster string) bool {
	prefix := "kubernetes/" + cluster + "/"
	if !strings.HasPrefix(relPath, prefix) {
		return false
	}
	base := filepath.Base(relPath)
	return base == "kustomization.yaml" || base == "kustomization.yml"
}

func addedKustomizationDiff(repoDir, relPath string, isNew bool) (entries []string, configMaps []configMapGenEntry, nameSuffix string, err error) {
	var before kustomizationFile
	if !isNew {
		show := exec.Command("git", "show", "HEAD:"+relPath)
		show.Dir = repoDir
		beforeRaw, err := show.Output()
		if err != nil {
			return nil, nil, "", err
		}
		if err := yaml.Unmarshal(beforeRaw, &before); err != nil {
			return nil, nil, "", err
		}
	}
	afterRaw, err := os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(relPath)))
	if err != nil {
		return nil, nil, "", err
	}
	var after kustomizationFile
	if err := yaml.Unmarshal(afterRaw, &after); err != nil {
		return nil, nil, "", err
	}
	seen := map[string]bool{}
	for _, v := range append(before.Resources, before.Components...) {
		seen[v] = true
	}
	for _, v := range append(after.Resources, after.Components...) {
		if !seen[v] && !strings.HasSuffix(v, ".yaml") && !strings.HasSuffix(v, ".yml") {
			entries = append(entries, v)
		}
	}
	seenCM := map[configMapGenEntry]bool{}
	for _, cm := range before.ConfigMapGenerator {
		seenCM[cm] = true
	}
	for _, cm := range after.ConfigMapGenerator {
		if !seenCM[cm] {
			configMaps = append(configMaps, cm)
		}
	}
	return entries, configMaps, after.NameSuffix, nil
}

func resolveEntry(layerDir, entry string) (id string, platformSubdir string) {
	trimmed := strings.TrimPrefix(entry, "./")
	parts := strings.Split(trimmed, "/")
	for i := 0; i < len(parts)-2; i++ {
		if parts[i] == "autark8s" && (parts[i+1] == "apps" || parts[i+1] == "controllers" || parts[i+1] == "configs") {
			return parts[i+2], strings.Join(parts[i+1:], "/")
		}
	}
	if len(parts) > 0 && parts[0] != "" && parts[0] != "." && parts[0] != ".." {
		return parts[0], ""
	}
	_ = layerDir
	return "", ""
}

func collectYAMLResources(dir, nameSuffix string, out map[ResourceInfo]bool) error {
	info, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) || (err == nil && !info.IsDir()) {
		return nil
	}
	if err != nil {
		return err
	}
	return filepath.WalkDir(dir, func(filePath string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		base := d.Name()
		if base == "kustomization.yaml" || base == "kustomization.yml" {
			return nil
		}
		if !strings.HasSuffix(base, ".yaml") && !strings.HasSuffix(base, ".yml") {
			return nil
		}
		return readYAMLResources(filePath, nameSuffix, out)
	})
}

func readYAMLResources(filePath, nameSuffix string, out map[ResourceInfo]bool) error {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	for {
		var node yaml.Node
		err := dec.Decode(&node)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		// Skip empty documents or JSON-patch sequences that are not Kubernetes objects.
		if node.Kind != yaml.DocumentNode || len(node.Content) == 0 || node.Content[0].Kind != yaml.MappingNode {
			continue
		}
		var obj kubeObject
		if err := node.Decode(&obj); err != nil {
			return err
		}
		if obj.Kind == "" || obj.Metadata.Name == "" {
			continue
		}
		if obj.Kind == "Kustomization" && strings.HasPrefix(obj.APIVersion, "kustomize.config.k8s.io/") {
			continue
		}
		name := obj.Metadata.Name
		if nameSuffix != "" && obj.Kind != "Namespace" {
			name += nameSuffix
		}
		out[ResourceInfo{Kind: obj.Kind, Name: name, Namespace: obj.Metadata.Namespace}] = true
	}
}
