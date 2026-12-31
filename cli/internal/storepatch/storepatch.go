// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package storepatch reads the patches a person has for the stores of a cluster's LGTM, and lays them over a part of a HelmRelease as
// Kustomize does.
package storepatch

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// Releases are the HelmReleases of the stores that keep telemetry.
var Releases = []string{"mimir", "loki", "tempo"}

// Patch is a patch of a person's own of a store's HelmRelease: a merge patch, or the operations of a JSON patch.
type Patch struct {
	// File has the patch, relative to the project's root: the kustomization for a patch written in place.
	File    string
	Release string

	// sure says that the patch is of the platform's release: it names it in full, where LGTM is built. Kustomize refuses it where there is none.
	sure  bool
	merge map[string]any
	ops   []Operation
}

// Operation is one operation of a JSON patch.
type Operation struct {
	Op    string `yaml:"op"`
	Path  string `yaml:"path"`
	From  string `yaml:"from"`
	Value any    `yaml:"value"`
}

// Read reads the person's patches of the stores in the kustomizations of the folders and those they take in, but for that in the folder
// derived; all are relative to the project's root. They are in the order Kustomize applies them. A store that a patch deletes has
// none. What can't be read is no patch: the kustomize check reports it.
func Read(root, derived string, from ...string) ([]Patch, error) {
	var folders []string
	for _, folder := range from {
		more, err := kustomization.Folders(filepath.Join(root, folder))
		if err != nil {
			return nil, err
		}
		folders = append(folders, more...)
	}
	slices.Sort(folders)
	folders = slices.Compact(folders)
	// A folder that takes another in patches what the other built.
	slices.SortStableFunc(folders, func(a, b string) int { return strings.Count(b, "/") - strings.Count(a, "/") })
	lgtm := filepath.Dir(filepath.Join(root, derived)) + string(filepath.Separator)
	var out []Patch
	for _, folder := range folders {
		if folder == filepath.Join(root, derived) {
			continue
		}
		var k struct {
			Strategic []string      `yaml:"patchesStrategicMerge"`
			Patches   []listedPatch `yaml:"patches"`
			JSON      []listedPatch `yaml:"patchesJson6902"`
		}
		file := kustomization.File(folder)
		raw, err := os.ReadFile(file)
		if errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		}
		docs, err := yamledit.Decode(raw)
		if err != nil || len(docs) == 0 || docs[0].Decode(&k) != nil {
			continue
		}
		var listed []listedPatch
		for _, entry := range k.Strategic {
			if strings.Contains(entry, "\n") {
				listed = append(listed, listedPatch{Patch: entry})
			} else {
				listed = append(listed, listedPatch{Path: entry})
			}
		}
		for _, p := range slices.Concat(listed, k.Patches, k.JSON) {
			at, text := file, []byte(p.Patch)
			if p.Path != "" {
				at = filepath.Join(folder, p.Path)
				if text, err = os.ReadFile(at); err != nil {
					continue
				}
			}
			rel, err := filepath.Rel(root, at)
			if err != nil {
				return nil, err
			}
			for _, patch := range p.ofStores(filepath.ToSlash(rel), text) {
				patch.sure = p.Target == nil && At(patch.merge, "metadata", "namespace") == "lgtm" && strings.HasPrefix(lgtm, folder+string(filepath.Separator))
				out = append(out, patch)
			}
		}
	}
	return ofKeptStores(out), nil
}

// ofKeptStores are the patches without those of a store that one of them deletes: it keeps no telemetry. A patch with a target may
// match no store, and one in a folder beside LGTM's, or without a namespace, may be of another release.
func ofKeptStores(patches []Patch) []Patch {
	var deleted []string
	for _, p := range patches {
		if p.sure && p.merge["$patch"] == "delete" {
			deleted = append(deleted, p.Release)
		}
	}
	return slices.DeleteFunc(patches, func(p Patch) bool { return slices.Contains(deleted, p.Release) })
}

// listedPatch is a patch as a kustomization lists it.
type listedPatch struct {
	Path   string  `yaml:"path"`
	Patch  string  `yaml:"patch"`
	Target *target `yaml:"target"`
}

type target struct {
	Kind      string `yaml:"kind"`
	Name      string `yaml:"name"`
	Namespace string `yaml:"namespace"`
}

// ofStores are the patches of the stores' HelmReleases in the text of the patch.
func (p listedPatch) ofStores(file string, text []byte) []Patch {
	docs, err := yamledit.Decode(text)
	if err != nil {
		return nil
	}
	var out []Patch
	for _, doc := range docs {
		patch := Patch{File: file}
		var of target
		if p.Target != nil {
			of = *p.Target
		}
		if doc.Decode(&patch.ops) != nil {
			var named struct {
				Kind     string
				Metadata struct{ Name, Namespace string }
			}
			if doc.Decode(&patch.merge) != nil || doc.Decode(&named) != nil {
				continue
			}
			if of == (target{}) {
				of = target{Kind: named.Kind, Name: regexp.QuoteMeta(named.Metadata.Name), Namespace: named.Metadata.Namespace}
			}
		}
		for _, release := range Releases {
			if selects(of.Kind, "HelmRelease") && selects(of.Namespace, "lgtm") && selects(of.Name, release) {
				patch.Release = release
				out = append(out, patch)
			}
		}
	}
	return out
}

// selects says whether a field of a patch's target takes the value in: it is an anchored pattern, and empty for any.
func selects(pattern, value string) bool {
	matched, err := regexp.MatchString("^(?:"+pattern+")$", value)
	return pattern == "" || err == nil && matched
}

// Apply lays the patch over object, a part of the HelmRelease, and returns the operations that find no such path in it. The rest
// apply without them.
func (p Patch) Apply(object map[string]any) (map[string]any, []Operation) {
	if p.merge != nil {
		return merged(object, p.merge), nil
	}
	var failed []Operation
	var patched any = object
	for _, op := range p.ops {
		after, err := op.apply(copied(patched))
		if err != nil {
			failed = append(failed, op)
			continue
		}
		patched = after
	}
	object, _ = patched.(map[string]any)
	return object, failed
}

// merged is a merge patch laid over a map: maps merge, null takes a key out, and anything else is replaced.
func merged(under, over map[string]any) map[string]any {
	if over["$patch"] == "delete" {
		return nil
	}
	out := map[string]any{}
	if over["$patch"] != "replace" {
		maps.Copy(out, under)
	}
	for key, value := range over {
		inner, isMap := value.(map[string]any)
		switch {
		case key == "$patch":
		case value == nil, isMap && inner["$patch"] == "delete":
			delete(out, key)
		case isMap:
			below, _ := out[key].(map[string]any)
			out[key] = merged(below, inner)
		default:
			out[key] = value
		}
	}
	return out
}

// copied is a copy of a value of maps and lists.
func copied(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, inner := range v {
			out[key] = copied(inner)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, inner := range v {
			out[i] = copied(inner)
		}
		return out
	}
	return value
}

var errNoPath = errors.New("no such path")

// apply changes object as the operation says.
func (o Operation) apply(object any) (any, error) {
	at := pointer(o.Path)
	switch o.Op {
	case "add":
		return put(object, at, copied(o.Value), true)
	case "replace":
		return put(object, at, copied(o.Value), false)
	case "remove":
		return take(object, at)
	case "test":
		if value, ok := find(object, at); !ok || !reflect.DeepEqual(value, o.Value) {
			return nil, errNoPath
		}
		return object, nil
	case "copy", "move":
		value, ok := find(object, pointer(o.From))
		if !ok {
			return nil, errNoPath
		}
		value = copied(value)
		if o.Op == "move" {
			var err error
			if object, err = take(object, pointer(o.From)); err != nil {
				return nil, err
			}
		}
		return put(object, at, value, true)
	}
	return nil, fmt.Errorf("%q is no operation", o.Op)
}

// pointer is the path of a JSON pointer.
func pointer(text string) []string {
	if text == "" {
		return nil
	}
	steps := strings.Split(strings.TrimPrefix(text, "/"), "/")
	for i, s := range steps {
		steps[i] = strings.ReplaceAll(strings.ReplaceAll(s, "~1", "/"), "~0", "~")
	}
	return steps
}

func find(object any, at []string) (any, bool) {
	for _, step := range at {
		switch v := object.(type) {
		case map[string]any:
			inner, ok := v[step]
			if !ok {
				return nil, false
			}
			object = inner
		case []any:
			i, err := strconv.Atoi(step)
			if err != nil || i < 0 || i >= len(v) {
				return nil, false
			}
			object = v[i]
		default:
			return nil, false
		}
	}
	return object, true
}

// put sets the value at the path. add takes a path whose last step is new, and puts an item into a list before the one there.
func put(object any, at []string, value any, add bool) (any, error) {
	if len(at) == 0 {
		return value, nil
	}
	step, last := at[0], len(at) == 1
	switch v := object.(type) {
	case map[string]any:
		inner, there := v[step]
		if !there && !(add && last) {
			return nil, errNoPath
		}
		changed, err := put(inner, at[1:], value, add)
		if err != nil {
			return nil, err
		}
		v[step] = changed
		return v, nil
	case []any:
		if step == "-" && add && last {
			return append(v, value), nil
		}
		i, err := strconv.Atoi(step)
		if err != nil || i < 0 || i > len(v) || i == len(v) && !(add && last) {
			return nil, errNoPath
		}
		if add && last {
			return slices.Insert(v, i, value), nil
		}
		changed, err := put(v[i], at[1:], value, add)
		if err != nil {
			return nil, err
		}
		v[i] = changed
		return v, nil
	}
	return nil, errNoPath
}

// take takes what is at the path out.
func take(object any, at []string) (any, error) {
	if len(at) == 0 {
		return nil, errNoPath
	}
	parent, ok := find(object, at[:len(at)-1])
	if !ok {
		return nil, errNoPath
	}
	if _, ok := find(object, at); !ok {
		return nil, errNoPath
	}
	step := at[len(at)-1]
	if list, isList := parent.([]any); isList {
		i, _ := strconv.Atoi(step)
		return put(object, at[:len(at)-1], slices.Delete(slices.Clone(list), i, i+1), false)
	}
	delete(parent.(map[string]any), step)
	return object, nil
}

// At is the value at the path of keys, or nil.
func At(object any, keys ...string) any {
	value, _ := find(object, keys)
	return value
}
