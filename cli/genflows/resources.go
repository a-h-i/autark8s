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
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

type componentsFile struct {
	Components map[string]struct {
		Label  string `yaml:"label"`
		Layer  string `yaml:"layer"`
		Hidden bool   `yaml:"hidden"`
	} `yaml:"components"`
}

type kustomizationFile struct {
	Resources  []string `yaml:"resources"`
	Components []string `yaml:"components"`
}

type kubeObject struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	Metadata   struct {
		Name      string `yaml:"name"`
		Namespace string `yaml:"namespace"`
	} `yaml:"metadata"`
}

func loadComponentCatalog(path string) (map[string]ComponentInfo, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cf componentsFile
	if err := yaml.Unmarshal(raw, &cf); err != nil {
		return nil, err
	}
	out := make(map[string]ComponentInfo, len(cf.Components))
	for id, c := range cf.Components {
		if c.Hidden {
			continue
		}
		out[id] = ComponentInfo{ID: id, Label: c.Label, Layer: c.Layer}
	}
	return out, nil
}

// extractClusterOutcome collects added components and Kubernetes resources from modified kustomizations
// and newly added starter YAML files without running kustomize build (starters may reference uncreated secrets).
func extractClusterOutcome(root, repoDir, cluster string, files []ChangedFile, catalog map[string]ComponentInfo) ([]ComponentInfo, []ResourceInfo, error) {
	compSeen := map[string]ComponentInfo{}
	resSeen := map[ResourceInfo]bool{}

	for _, f := range files {
		if f.Status == "M" && isClusterLayerKustomization(f.Path, cluster) {
			layerDir := filepath.ToSlash(filepath.Dir(f.Path))
			added, err := addedKustomizationEntries(repoDir, f.Path)
			if err != nil {
				return nil, nil, err
			}
			for _, entry := range added {
				id, platformSubdir := resolveEntry(layerDir, entry)
				if id != "" {
					if info, ok := catalog[id]; ok {
						compSeen[id] = info
					} else if _, exists := compSeen[id]; !exists {
						compSeen[id] = ComponentInfo{ID: id, Label: id, Layer: filepath.Base(layerDir)}
					}
				}
				if platformSubdir != "" {
					if err := collectYAMLResources(filepath.Join(root, "kubernetes", filepath.FromSlash(platformSubdir)), resSeen); err != nil {
						return nil, nil, err
					}
				} else if id != "" && strings.HasPrefix(entry, "./") || !strings.Contains(entry, "autark8s/") {
					// Local app entry pointing to a starter directory; also check the platform base kubernetes/apps/<id>.
					baseDir := filepath.Join(root, "kubernetes", filepath.Base(layerDir), id)
					if err := collectYAMLResources(baseDir, resSeen); err != nil {
						return nil, nil, err
					}
				}
			}
		}
	}

	// Also read resources from newly added YAML manifests inside the temp repo (e.g. starter network policies).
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
		if err := readYAMLResources(filepath.Join(repoDir, filepath.FromSlash(f.Path)), resSeen); err != nil {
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

func addedKustomizationEntries(repoDir, relPath string) ([]string, error) {
	show := exec.Command("git", "show", "HEAD:"+relPath)
	show.Dir = repoDir
	beforeRaw, err := show.Output()
	if err != nil {
		return nil, err
	}
	afterRaw, err := os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(relPath)))
	if err != nil {
		return nil, err
	}
	var before, after kustomizationFile
	if err := yaml.Unmarshal(beforeRaw, &before); err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(afterRaw, &after); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, v := range append(before.Resources, before.Components...) {
		seen[v] = true
	}
	var added []string
	for _, v := range append(after.Resources, after.Components...) {
		if !seen[v] && !strings.HasSuffix(v, ".yaml") && !strings.HasSuffix(v, ".yml") {
			added = append(added, v)
		}
	}
	return added, nil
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

func collectYAMLResources(dir string, out map[ResourceInfo]bool) error {
	info, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) || (err == nil && !info.IsDir()) {
		return nil
	}
	if err != nil {
		return err
	}
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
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
		return readYAMLResources(path, out)
	})
}

func readYAMLResources(path string, out map[ResourceInfo]bool) error {
	raw, err := os.ReadFile(path)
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
		out[ResourceInfo{Kind: obj.Kind, Name: obj.Metadata.Name, Namespace: obj.Metadata.Namespace}] = true
	}
}
