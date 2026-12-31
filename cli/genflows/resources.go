// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"errors"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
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

// decode reads the one document of raw into v.
func decode(raw []byte, v any) error {
	file, err := yamledit.Parse(raw)
	if err != nil {
		return err
	}
	return file.Docs()[0].Decode(v)
}

func loadComponentCatalog(catalogPath string) (componentCatalog, error) {
	raw, err := os.ReadFile(catalogPath)
	if err != nil {
		return componentCatalog{}, err
	}
	var cf componentsFile
	if err := decode(raw, &cf); err != nil {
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

// extractClusterOutcome collects added components and Kubernetes resources from changed kustomizations without running kustomize build.
func extractClusterOutcome(root, repoDir, cluster string, files []ChangedFile, catalog componentCatalog) ([]ComponentInfo, []ResourceInfo, error) {
	compSeen := map[string]ComponentInfo{}
	resSeen := map[ResourceInfo]bool{}

	changedKustomizations := map[string]bool{}
	modifiedFiles := map[string]bool{}
	for _, f := range files {
		if f.Status == "M" {
			modifiedFiles[filepath.ToSlash(f.Path)] = true
		}
		if (f.Status == "M" || f.Status == "A") && isClusterLayerKustomization(f.Path, cluster) {
			changedKustomizations[filepath.ToSlash(filepath.Dir(f.Path))] = true
		}
	}

	for _, f := range files {
		if (f.Status != "M" && f.Status != "A") || !isClusterLayerKustomization(f.Path, cluster) {
			continue
		}
		layerDir := filepath.ToSlash(filepath.Dir(f.Path))
		layer := clusterLayer(layerDir, cluster)
		addedDirs, addedFiles, keptFiles, addedCMs, nameSuffix, err := addedKustomizationDiff(repoDir, f.Path, f.Status == "A")
		if err != nil {
			return nil, nil, err
		}
		for _, cm := range addedCMs {
			if cm.Name != "" {
				resSeen[ResourceInfo{Kind: "ConfigMap", Name: applyNameSuffix("ConfigMap", cm.Name, nameSuffix), Namespace: cm.Namespace}] = true
			}
		}
		for _, resFile := range addedFiles {
			target := filepath.Join(repoDir, filepath.FromSlash(layerDir), filepath.FromSlash(resFile))
			if err := readYAMLResources(target, nameSuffix, resSeen); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, nil, err
			}
		}
		for _, resFile := range keptFiles {
			rel := path.Clean(path.Join(layerDir, resFile))
			if !modifiedFiles[rel] {
				continue
			}
			if err := addedYAMLResources(repoDir, rel, nameSuffix, resSeen); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, nil, err
			}
		}
		for _, entry := range addedDirs {
			if !strings.Contains(entry, "autark8s/") && changedKustomizations[path.Clean(path.Join(layerDir, entry))] {
				continue
			}
			id, platformSubdir := resolveEntry(entry)
			if id != "" && !catalog.hidden[id] {
				if info, ok := catalog.shown[id]; ok {
					compSeen[id] = info
				} else if _, exists := compSeen[id]; !exists {
					compSeen[id] = ComponentInfo{ID: id, Label: id, Layer: layer}
				}
			}
			if platformSubdir != "" {
				if err := collectKustomizationResources(filepath.Join(root, "kubernetes", filepath.FromSlash(platformSubdir)), nameSuffix, resSeen, map[string]bool{}); err != nil {
					return nil, nil, err
				}
			} else if id != "" && (strings.HasPrefix(entry, "./") || !strings.Contains(entry, "autark8s/")) {
				baseDir := filepath.Join(root, "kubernetes", layer, id)
				if err := collectKustomizationResources(baseDir, nameSuffix, resSeen, map[string]bool{}); err != nil {
					return nil, nil, err
				}
			}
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

func clusterLayer(layerDir, cluster string) string {
	rest := strings.TrimPrefix(layerDir, "kubernetes/"+cluster+"/")
	if layer, _, ok := strings.Cut(rest, "/"); ok {
		return layer
	}
	return rest
}

func addedKustomizationDiff(repoDir, relPath string, isNew bool) (dirs, files, keptFiles []string, configMaps []configMapGenEntry, nameSuffix string, err error) {
	var before kustomizationFile
	if !isNew {
		show := exec.Command("git", "show", "HEAD:"+relPath)
		show.Dir = repoDir
		beforeRaw, err := show.Output()
		if err != nil {
			return nil, nil, nil, nil, "", err
		}
		if err := decode(beforeRaw, &before); err != nil {
			return nil, nil, nil, nil, "", err
		}
	}
	afterRaw, err := os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(relPath)))
	if err != nil {
		return nil, nil, nil, nil, "", err
	}
	var after kustomizationFile
	if err := decode(afterRaw, &after); err != nil {
		return nil, nil, nil, nil, "", err
	}
	seenRes := map[string]bool{}
	for _, v := range before.Resources {
		seenRes[v] = true
	}
	for _, v := range after.Resources {
		isYAML := strings.HasSuffix(v, ".yaml") || strings.HasSuffix(v, ".yml")
		if seenRes[v] {
			if isYAML {
				keptFiles = append(keptFiles, v)
			}
			continue
		}
		if isYAML {
			files = append(files, v)
		} else {
			dirs = append(dirs, v)
		}
	}
	seenComp := map[string]bool{}
	for _, v := range before.Components {
		seenComp[v] = true
	}
	for _, v := range after.Components {
		if !seenComp[v] && !strings.HasSuffix(v, ".yaml") && !strings.HasSuffix(v, ".yml") {
			dirs = append(dirs, v)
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
	return dirs, files, keptFiles, configMaps, after.NameSuffix, nil
}

func resolveEntry(entry string) (id string, platformSubdir string) {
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
	return "", ""
}

// collectKustomizationResources follows resources and components in a platform kustomization tree, skipping patches.
func collectKustomizationResources(dir, nameSuffix string, out map[ResourceInfo]bool, visited map[string]bool) error {
	cleanDir := filepath.Clean(dir)
	if visited[cleanDir] {
		return nil
	}
	visited[cleanDir] = true

	var raw []byte
	var err error
	for _, name := range []string{"kustomization.yaml", "kustomization.yml"} {
		raw, err = os.ReadFile(filepath.Join(cleanDir, name))
		if err == nil {
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var kf kustomizationFile
	if err := decode(raw, &kf); err != nil {
		return err
	}
	effectiveSuffix := kf.NameSuffix + nameSuffix
	for _, cm := range kf.ConfigMapGenerator {
		if cm.Name != "" {
			out[ResourceInfo{Kind: "ConfigMap", Name: applyNameSuffix("ConfigMap", cm.Name, effectiveSuffix), Namespace: cm.Namespace}] = true
		}
	}
	for _, entry := range append(kf.Resources, kf.Components...) {
		target := filepath.Join(cleanDir, filepath.FromSlash(entry))
		info, err := os.Stat(target)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if info.IsDir() {
			if err := collectKustomizationResources(target, effectiveSuffix, out, visited); err != nil {
				return err
			}
			continue
		}
		if err := readYAMLResources(target, effectiveSuffix, out); err != nil {
			return err
		}
	}
	return nil
}

func applyNameSuffix(kind, name, suffix string) string {
	if suffix == "" || kind == "Namespace" || kind == "CustomResourceDefinition" {
		return name
	}
	return name + suffix
}

func addedYAMLResources(repoDir, relPath, nameSuffix string, out map[ResourceInfo]bool) error {
	show := exec.Command("git", "show", "HEAD:"+relPath)
	show.Dir = repoDir
	beforeRaw, err := show.Output()
	if err != nil {
		return err
	}
	before := map[ResourceInfo]bool{}
	if err := readYAMLResourcesBytes(beforeRaw, nameSuffix, before); err != nil {
		return err
	}
	afterRaw, err := os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(relPath)))
	if err != nil {
		return err
	}
	after := map[ResourceInfo]bool{}
	if err := readYAMLResourcesBytes(afterRaw, nameSuffix, after); err != nil {
		return err
	}
	for r := range after {
		if !before[r] {
			out[r] = true
		}
	}
	return nil
}

func readYAMLResources(filePath, nameSuffix string, out map[ResourceInfo]bool) error {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return err
	}
	return readYAMLResourcesBytes(raw, nameSuffix, out)
}

func readYAMLResourcesBytes(raw []byte, nameSuffix string, out map[ResourceInfo]bool) error {
	file, err := yamledit.Parse(raw)
	if err != nil {
		return err
	}
	for _, doc := range file.Docs() {
		// Skip empty documents or JSON-patch sequences that are not Kubernetes objects.
		if len(doc.Keys()) == 0 {
			continue
		}
		var obj kubeObject
		if err := doc.Decode(&obj); err != nil {
			return err
		}
		if obj.Kind == "" || obj.Metadata.Name == "" {
			continue
		}
		if obj.Kind == "Kustomization" && strings.HasPrefix(obj.APIVersion, "kustomize.config.k8s.io/") {
			continue
		}
		out[ResourceInfo{Kind: obj.Kind, Name: applyNameSuffix(obj.Kind, obj.Metadata.Name, nameSuffix), Namespace: obj.Metadata.Namespace}] = true
	}
	return nil
}
