// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// alloyConfigs is what ownConfig reads of a kustomization.
type alloyConfigs struct {
	Components []string      `yaml:"components"`
	ConfigMaps []alloyConfig `yaml:"configMapGenerator"`
	Patches    []alloyPatch  `yaml:"patches"`
	JSON       []alloyPatch  `yaml:"patchesJson6902"`
	Strategic  []string      `yaml:"patchesStrategicMerge"`
}

// alloyPatch is a patch in a file or written in place; without a target it names its object itself.
type alloyPatch struct {
	Path   string       `yaml:"path"`
	Patch  string       `yaml:"patch"`
	Target *patchTarget `yaml:"target"`
}

type patchTarget struct {
	Kind      string `yaml:"kind"`
	Name      string `yaml:"name"`
	Namespace string `yaml:"namespace"`
}

// canBeAlloy says whether an object of the platform's Alloy can match: by the namespace, by the name without one, or by the kind alone.
func (t patchTarget) canBeAlloy() bool {
	switch {
	case t.Namespace != "":
		return admits(t.Namespace, "alloy")
	case t.Name != "":
		return admits(t.Name, "alloy", "alloy-node", "alloy-rules")
	}
	return t.Kind == "" || admits(t.Kind, "HelmRelease", "ConfigMap")
}

// admits says whether the pattern of a patch's target, a regular expression for the whole value, matches one of the values.
func admits(pattern string, values ...string) bool {
	re, err := regexp.Compile("^(?:" + pattern + ")$")
	return err == nil && slices.ContainsFunc(values, re.MatchString)
}

// patchesAlloy says whether a patch of k, whose folder is given, can be for the platform's Alloy.
func (k alloyConfigs) patchesAlloy(folder string) bool {
	patches := slices.Concat(k.Patches, k.JSON)
	for _, s := range k.Strategic {
		patches = append(patches, alloyPatch{Path: s, Patch: s})
	}
	return slices.ContainsFunc(patches, func(p alloyPatch) bool {
		if p.Target != nil {
			return p.Target.canBeAlloy()
		}
		text := []byte(p.Patch)
		if raw, err := os.ReadFile(filepath.Join(folder, p.Path)); err == nil {
			text = raw
		}
		docs, err := yamledit.Decode(text)
		return err == nil && slices.ContainsFunc(docs, func(d *yaml.Node) bool {
			var object struct {
				Kind     string      `yaml:"kind"`
				Metadata patchTarget `yaml:"metadata"`
			}
			return d.Decode(&object) == nil && object.Kind != "" && object.Metadata.canBeAlloy()
		})
	})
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

// ownConfig says what of the cluster's own would win over the platform's Alloy once that is in the generated folder: kustomize runs
// the generators of the cluster, and its components before the platform's last one, ahead of the platform's components now, and
// after them then. It is empty when there is nothing.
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

// winner is the first generator of k, or generator or patch of the components it takes in, that wins over the platform's.
func (k alloyConfigs) winner(folder string, signals []string, seen map[string]bool) (string, error) {
	for _, g := range k.ConfigMaps {
		if g.wins(signals) {
			return "its own config for the platform's " + g.Name + " would win over the platform's", nil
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
		if inner.patchesAlloy(at) {
			return "its component " + path.Clean(e) + " patches the platform's Alloy, and would do so after the platform's writer and signals", nil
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
	docs, err := yamledit.Read(file)
	if err != nil {
		return k, err
	}
	if err := yamledit.DecodeNode(docs[0], &k); err != nil {
		return k, fmt.Errorf("%s: %w", file, err)
	}
	return k, nil
}
