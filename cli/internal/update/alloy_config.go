// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
)

// alloyConfigs is what ownConfig reads of a kustomization.
type alloyConfigs struct {
	Components []string      `yaml:"components"`
	ConfigMaps []alloyConfig `yaml:"configMapGenerator"`
}

// alloyConfig is a generator that adds to a ConfigMap, or replaces it.
type alloyConfig struct {
	Name      string   `yaml:"name"`
	Namespace string   `yaml:"namespace"`
	Behavior  string   `yaml:"behavior"`
	Files     []string `yaml:"files"`
	Literals  []string `yaml:"literals"`
}

// wins says whether the generator replaces a ConfigMap of the platform's Alloy, or one of the files its writer and signals put there.
func (g alloyConfig) wins(signals []string) bool {
	if g.Name != "alloy-node" && g.Name != "alloy-rules" || g.Namespace != "" && g.Namespace != "alloy" {
		return false
	}
	if g.Behavior == "replace" {
		return true
	}
	platforms := []string{"write.alloy", "rules.alloy"}
	for _, s := range signals {
		platforms = append(platforms, s+".alloy")
	}
	return slices.ContainsFunc(slices.Concat(g.Files, g.Literals), func(entry string) bool {
		key, _, _ := strings.Cut(entry, "=")
		return slices.Contains(platforms, path.Base(key))
	})
}

// ownConfig says which ConfigMap of the platform's Alloy the cluster's own config would win over once Alloy is in the generated
// folder: kustomize runs the generators of the cluster, and its components before the platform's last one, ahead of the platform's
// components now, and after them then. It is empty when there is none.
func (c alloyOf) ownConfig(root string) (string, error) {
	folder := filepath.Join(root, path.Dir(c.own))
	k, err := readConfigs(folder)
	if err != nil {
		return "", err
	}
	last := 0
	for i, e := range k.Components {
		if strings.HasPrefix(path.Clean(e), alloyEntry+"/") {
			last = i
		}
	}
	k.Components = k.Components[:min(last, len(k.Components))]
	return k.winner(folder, c.signals, map[string]bool{})
}

// winner is the first ConfigMap that a generator of k, or of the components it takes in, wins over.
func (k alloyConfigs) winner(folder string, signals []string, seen map[string]bool) (string, error) {
	for _, g := range k.ConfigMaps {
		if g.wins(signals) {
			return g.Name, nil
		}
	}
	for _, e := range k.Components {
		at := filepath.Join(folder, e)
		if info, err := os.Stat(at); seen[at] || strings.Contains(e, "autark8s/") || err != nil || !info.IsDir() {
			continue
		}
		seen[at] = true
		inner, err := readConfigs(at)
		if err != nil {
			return "", err
		}
		if name, err := inner.winner(at, signals, seen); err != nil || name != "" {
			return name, err
		}
	}
	return "", nil
}

func readConfigs(folder string) (alloyConfigs, error) {
	var k alloyConfigs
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
