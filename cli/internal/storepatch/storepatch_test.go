// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package storepatch

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"go.yaml.in/yaml/v4"
)

func write(t *testing.T, root, rel, text string) {
	t.Helper()
	file := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadFindsEachPatchOfAStore(t *testing.T) {
	root := t.TempDir()
	write(t, root, "kubernetes/mon/apps/kustomization.yaml", `resources: [lgtm, ../../autark8s/apps/zot]
patches:
- { target: { kind: HelmRelease, name: loki|tempo }, patch: "[{ op: add, path: /spec/values/a, value: 1 }]" }
`)
	write(t, root, "kubernetes/mon/apps/lgtm/kustomization.yaml", `components: [generated]
patches:
- { path: mimir.yaml }
- { path: gone.yaml }
- { path: other.yaml }
- { path: elsewhere.yaml }
- { path: broken.yaml, target: { name: loki } }
patchesStrategicMerge:
- two.yaml
- "kind: HelmRelease\nmetadata: { name: mimir }\n"
patchesJson6902:
- { path: json.yaml, target: { group: helm.toolkit.fluxcd.io, version: v2, kind: HelmRelease, name: tempo } }
`)
	write(t, root, "kubernetes/mon/apps/lgtm/generated/kustomization.yaml", "patches: [{ path: derived.yaml }]\n")
	release := func(name, more string) string { return "kind: HelmRelease\nmetadata: { name: " + name + more + " }\n" }
	write(t, root, "kubernetes/mon/apps/lgtm/generated/derived.yaml", release("mimir", ""))
	write(t, root, "kubernetes/mon/apps/lgtm/mimir.yaml", release("mimir", ", namespace: lgtm"))
	write(t, root, "kubernetes/mon/apps/lgtm/other.yaml", release("grafana", ""))
	write(t, root, "kubernetes/mon/apps/lgtm/elsewhere.yaml", release("tempo", ", namespace: mine"))
	write(t, root, "kubernetes/mon/apps/lgtm/broken.yaml", "a: [\n")
	write(t, root, "kubernetes/mon/apps/lgtm/two.yaml", release("loki", "")+"---\n"+release("tempo", ""))
	write(t, root, "kubernetes/mon/apps/lgtm/json.yaml", `[{ "op": "remove", "path": "/spec/values/b" }]`)

	patches, err := Read(root, "kubernetes/mon/apps/lgtm/generated", "kubernetes/mon/apps")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range patches {
		got = append(got, p.File+" "+p.Release)
	}
	want := []string{
		"kubernetes/mon/apps/lgtm/two.yaml loki", "kubernetes/mon/apps/lgtm/two.yaml tempo", "kubernetes/mon/apps/lgtm/kustomization.yaml mimir",
		"kubernetes/mon/apps/lgtm/mimir.yaml mimir",
		"kubernetes/mon/apps/lgtm/json.yaml tempo", "kubernetes/mon/apps/kustomization.yaml loki", "kubernetes/mon/apps/kustomization.yaml tempo",
	}
	if !slices.Equal(got, want) {
		t.Errorf("the patches are\n%q, want\n%q", got, want)
	}
}

func parsed(t *testing.T, text string) (value map[string]any) {
	t.Helper()
	if err := yaml.Unmarshal([]byte(text), &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestAMergePatch(t *testing.T) {
	for patch, want := range map[string]string{
		"a: { x: 2, z: { deep: 1 } }":     "{ a: { x: 2, y: 1, z: { deep: 1 } }, l: [1, 2] }",
		"a: { x: }":                       "{ a: { y: 1 }, l: [1, 2] }",
		"{ a: , l: [3] }":                 "{ l: [3] }",
		"a: { $patch: delete }":           "{ l: [1, 2] }",
		"a: { $patch: replace, z: 1 }":    "{ a: { z: 1 }, l: [1, 2] }",
		"b: { new: , kept: { also: 1 } }": "{ a: { x: 1, y: 1 }, b: { kept: { also: 1 } }, l: [1, 2] }",
	} {
		under := parsed(t, "{ a: { x: 1, y: 1 }, l: [1, 2] }")
		got, failed := Patch{merge: parsed(t, patch)}.Apply(under)
		if len(failed) > 0 || !reflect.DeepEqual(got, parsed(t, want)) {
			t.Errorf("%s gives %v, %v; want %s", patch, got, failed, want)
		}
		if !reflect.DeepEqual(under, parsed(t, "{ a: { x: 1, y: 1 }, l: [1, 2] }")) {
			t.Errorf("%s changes what it is laid over: %v", patch, under)
		}
	}
}

func TestAJSONPatch(t *testing.T) {
	const under = "{ a: { x: 1 }, l: [{ p: 1 }, { p: 2 }], c/d: { ~e: 1 } }"
	for ops, want := range map[string]struct {
		after  string
		failed int
	}{
		"[{ op: add, path: /a/y, value: { z: 1 } }, { op: replace, path: /a/y/z, value: 2 }]": {"{ a: { x: 1, y: { z: 2 } }, l: [{ p: 1 }, { p: 2 }], c/d: { ~e: 1 } }", 0},
		"[{ op: add, path: /a, value: 1 }]":                                                   {"{ a: 1, l: [{ p: 1 }, { p: 2 }], c/d: { ~e: 1 } }", 0},
		"[{ op: replace, path: /a/y, value: 1 }, { op: add, path: /b/y, value: 1 }]":          {under, 2},
		"[{ op: remove, path: /a/x }, { op: remove, path: /a/x }]":                            {"{ a: {}, l: [{ p: 1 }, { p: 2 }], c/d: { ~e: 1 } }", 1},
		"[{ op: replace, path: /l/1/p, value: 3 }, { op: add, path: /l/-, value: 4 }]":        {"{ a: { x: 1 }, l: [{ p: 1 }, { p: 3 }, 4], c/d: { ~e: 1 } }", 0},
		"[{ op: add, path: /l/0, value: 0 }, { op: remove, path: /l/1 }]":                     {"{ a: { x: 1 }, l: [0, { p: 2 }], c/d: { ~e: 1 } }", 0},
		"[{ op: replace, path: /l/2, value: 0 }, { op: replace, path: /l/-, value: 0 }]":      {under, 2},
		"[{ op: test, path: /a/x, value: 1 }, { op: test, path: /a/x, value: 2 }]":            {under, 1},
		"[{ op: move, from: /a/x, path: /x }, { op: copy, from: /gone, path: /y }]":           {"{ a: {}, x: 1, l: [{ p: 1 }, { p: 2 }], c/d: { ~e: 1 } }", 1},
		"[{ op: replace, path: /c~1d/~0e, value: 2 }, { op: other, path: /a }]":               {"{ a: { x: 1 }, l: [{ p: 1 }, { p: 2 }], c/d: { ~e: 2 } }", 1},
	} {
		var patch Patch
		if err := yaml.Unmarshal([]byte(ops), &patch.ops); err != nil {
			t.Fatal(err)
		}
		got, failed := patch.Apply(parsed(t, under))
		if len(failed) != want.failed || !reflect.DeepEqual(got, parsed(t, want.after)) {
			t.Errorf("%s gives %v, %v; want %s and %d failed", ops, got, failed, want.after, want.failed)
		}
	}
}
