// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package yamledit

import (
	"encoding"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"
)

// Change is one value at Path that differed between before and after; nil is absent.
type Change struct {
	Path    []string
	Was, Is any
}

// Update decodes the section at path into two copies of T, passes the second to edit, and applies the differences to root.
// It walks structs and string-keyed maps only; nil is absent and non-nil empty values stay. Write errors stay on the File.
func Update[T any](root *Node, path []string, edit func(*T) error) ([]Change, error) {
	if err := checkType(reflect.TypeFor[T](), map[reflect.Type]bool{}); err != nil {
		return nil, err
	}
	target := root.Get(path...)
	var was, is T
	if err := target.Decode(&was); err != nil {
		return nil, err
	}
	if err := target.Decode(&is); err != nil {
		return nil, err
	}
	if err := edit(&is); err != nil {
		return nil, err
	}
	var changes []Change
	diff(root, path, reflect.ValueOf(&was).Elem(), reflect.ValueOf(&is).Elem(), 0, &changes)
	return changes, nil
}

var (
	yamlMarshalerType   = reflect.TypeFor[yaml.Marshaler]()
	yamlUnmarshalerType = reflect.TypeFor[yaml.Unmarshaler]()
	textMarshalerType   = reflect.TypeFor[encoding.TextMarshaler]()
	textUnmarshalerType = reflect.TypeFor[encoding.TextUnmarshaler]()
)

func hasMarshaler(t reflect.Type) bool {
	if t == nil {
		return false
	}
	for _, candidate := range []reflect.Type{t, reflect.PointerTo(t)} {
		if candidate.Implements(yamlMarshalerType) || candidate.Implements(yamlUnmarshalerType) ||
			candidate.Implements(textMarshalerType) || candidate.Implements(textUnmarshalerType) {
			return true
		}
	}
	return false
}

// isWalkable reports whether t is a struct or map (or pointer to one) without its own YAML or text form.
func isWalkable(t reflect.Type) bool {
	if t == nil || hasMarshaler(t) {
		return false
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
		if hasMarshaler(t) {
			return false
		}
	}
	return t.Kind() == reflect.Struct || t.Kind() == reflect.Map
}

type structField struct {
	index int
	key   string
}

func structFields(t reflect.Type) ([]structField, error) {
	var fields []structField
	seen := map[string]bool{}
	for i := range t.NumField() {
		f := t.Field(i)
		if f.Anonymous {
			return nil, fmt.Errorf("yamledit: embedded field %s in %s is not supported", f.Name, t)
		}
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("yaml")
		if tag == "-" {
			continue
		}
		name, opts, hasOpts := strings.Cut(tag, ",")
		if hasOpts {
			return nil, fmt.Errorf("yamledit: yaml tag option %q on %s.%s is not supported", opts, t, f.Name)
		}
		if name == "" {
			name = strings.ToLower(f.Name)
		}
		if seen[name] {
			return nil, fmt.Errorf("yamledit: duplicate yaml key %q in %s", name, t)
		}
		seen[name] = true
		fields = append(fields, structField{index: i, key: name})
	}
	return fields, nil
}

func checkType(t reflect.Type, seen map[reflect.Type]bool) error {
	if !isWalkable(t) {
		return nil
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if seen[t] {
		return nil
	}
	seen[t] = true
	switch t.Kind() {
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			return fmt.Errorf("yamledit: map key type %s must be string", t.Key())
		}
		return checkType(t.Elem(), seen)
	case reflect.Struct:
		fields, err := structFields(t)
		if err != nil {
			return err
		}
		for _, f := range fields {
			if err := checkType(t.Field(f.index).Type, seen); err != nil {
				return err
			}
		}
	}
	return nil
}

func diff(root *Node, path []string, was, is reflect.Value, keepDepth int, changes *[]Change) {
	wv, iv := derefValue(was), derefValue(is)
	wHas, iHas := present(wv), present(iv)
	switch {
	case !wHas && !iHas:
		return
	case !wHas:
		diffAdded(root, path, iv, keepDepth, changes)
	case !iHas:
		diffRemoved(root, path, wv, keepDepth, changes)
	case wv.Type() == iv.Type() && isWalkable(wv.Type()):
		if wv.Kind() == reflect.Struct {
			fields, _ := structFields(wv.Type())
			for _, f := range fields {
				diff(root, appendPath(path, f.key), wv.Field(f.index), iv.Field(f.index), keepDepth, changes)
			}
			return
		}
		diffMap(root, path, wv, iv, changes)
	case wv.Type() == iv.Type() && wv.Kind() == reflect.Slice:
		diffSlice(root, path, wv, iv, changes)
	default:
		wVal, iVal := wv.Interface(), iv.Interface()
		if !reflect.DeepEqual(wVal, iVal) {
			*changes = append(*changes, Change{Path: slices.Clone(path), Was: wVal, Is: iVal})
			setLeaf(root, path, iVal)
		}
	}
}

func diffAdded(root *Node, path []string, iv reflect.Value, keepDepth int, changes *[]Change) {
	if !isWalkable(iv.Type()) {
		val := iv.Interface()
		*changes = append(*changes, Change{Path: slices.Clone(path), Is: val})
		setLeaf(root, path, val)
		return
	}
	if iv.Kind() == reflect.Struct {
		fields, _ := structFields(iv.Type())
		for _, f := range fields {
			diff(root, appendPath(path, f.key), reflect.Value{}, iv.Field(f.index), keepDepth, changes)
		}
		return
	}
	if iv.Len() == 0 {
		val := iv.Interface()
		*changes = append(*changes, Change{Path: slices.Clone(path), Is: val})
		root.Set(val, path...)
		return
	}
	for _, k := range mapKeys(iv) {
		rk := reflect.ValueOf(k).Convert(iv.Type().Key())
		diff(root, appendPath(path, k), reflect.Value{}, iv.MapIndex(rk), len(path), changes)
	}
}

func diffRemoved(root *Node, path []string, wv reflect.Value, keepDepth int, changes *[]Change) {
	if !isWalkable(wv.Type()) {
		*changes = append(*changes, Change{Path: slices.Clone(path), Was: wv.Interface()})
		root.Get(path...).Remove()
		pruneEmpty(root, parentPath(path), keepDepth)
		return
	}
	if wv.Kind() == reflect.Struct {
		fields, _ := structFields(wv.Type())
		for _, f := range fields {
			diff(root, appendPath(path, f.key), wv.Field(f.index), reflect.Value{}, keepDepth, changes)
		}
		pruneEmpty(root, path, keepDepth)
		return
	}
	if wv.Len() == 0 {
		*changes = append(*changes, Change{Path: slices.Clone(path), Was: wv.Interface()})
		pruneEmpty(root, path, keepDepth)
		return
	}
	for _, k := range mapKeys(wv) {
		rk := reflect.ValueOf(k).Convert(wv.Type().Key())
		ep := appendPath(path, k)
		*changes = append(*changes, Change{Path: ep, Was: wv.MapIndex(rk).Interface()})
		root.Get(ep...).Remove()
	}
	pruneEmpty(root, path, keepDepth)
}

func diffMap(root *Node, path []string, was, is reflect.Value, changes *[]Change) {
	childKeep := len(path)
	for _, k := range mapKeys(was, is) {
		rk := reflect.ValueOf(k).Convert(was.Type().Key())
		wv, iv := was.MapIndex(rk), is.MapIndex(rk)
		ep := appendPath(path, k)
		switch {
		case wv.IsValid() && !iv.IsValid():
			*changes = append(*changes, Change{Path: ep, Was: wv.Interface()})
			root.Get(ep...).Remove()
		case !wv.IsValid() && iv.IsValid():
			diff(root, ep, reflect.Value{}, iv, childKeep, changes)
		case reflect.DeepEqual(wv.Interface(), iv.Interface()):
		case iv.Kind() == reflect.Interface && iv.IsNil():
			*changes = append(*changes, Change{Path: ep, Was: wv.Interface()})
			setLeaf(root, ep, nil)
		default:
			diff(root, ep, wv, iv, childKeep, changes)
		}
	}
}

func diffSlice(root *Node, path []string, was, is reflect.Value, changes *[]Change) {
	wasVal, isVal := was.Interface(), is.Interface()
	if reflect.DeepEqual(wasVal, isVal) {
		return
	}
	*changes = append(*changes, Change{Path: slices.Clone(path), Was: wasVal, Is: isVal})
	target := root.Get(path...)
	if !target.Exists() || !target.live() {
		root.file.fail(errors.New("cannot change a list that is not in the file"))
		return
	}
	if target.inside() {
		root.file.fail(errShared)
		return
	}
	seq := deref(target.raw)
	if seq.Kind != yaml.SequenceNode || len(seq.Content) != was.Len() {
		root.file.fail(fmt.Errorf("line %d: cannot change what is not the expected list", seq.Line))
		return
	}
	cursor := 0
	kept := make([]bool, was.Len())
	next := make([]*yaml.Node, 0, is.Len())
	for j := range is.Len() {
		want := is.Index(j).Interface()
		idx := -1
		for i := cursor; i < was.Len(); i++ {
			if reflect.DeepEqual(was.Index(i).Interface(), want) {
				idx = i
				break
			}
		}
		if idx >= 0 {
			kept[idx] = true
			next = append(next, seq.Content[idx])
			cursor = idx + 1
			continue
		}
		v := root.file.node(want)
		if v == nil {
			return
		}
		next = append(next, v)
	}
	for i, keep := range kept {
		if !keep && root.file.aliased(seq.Content[i]) {
			root.file.fail(errShared)
			return
		}
	}
	seq.Content = next
}

// setLeaf writes value at path, keeping any comments on a scalar node it replaces.
func setLeaf(root *Node, path []string, value any) {
	old := root.Get(path...).raw
	root.Set(value, path...)
	if at := root.Get(path...).raw; old != nil && at != nil && old.Kind == yaml.ScalarNode && at.Kind == yaml.ScalarNode {
		at.HeadComment, at.LineComment, at.FootComment = old.HeadComment, old.LineComment, old.FootComment
	}
}

// pruneEmpty removes the map at path and any empty ancestor map above keepDepth.
func pruneEmpty(root *Node, path []string, keepDepth int) {
	for end := len(path); end > keepDepth; end-- {
		node := root.Get(path[:end]...)
		if !node.Exists() || deref(node.raw).Kind != yaml.MappingNode || len(deref(node.raw).Content) > 0 {
			return
		}
		node.Remove()
	}
}

func derefValue(v reflect.Value) reflect.Value {
	for v.IsValid() && (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) {
		if v.IsNil() {
			return reflect.Value{}
		}
		v = v.Elem()
	}
	return v
}

func present(v reflect.Value) bool {
	if !v.IsValid() {
		return false
	}
	if v.Kind() == reflect.Map || v.Kind() == reflect.Slice {
		return !v.IsNil()
	}
	return true
}

func mapKeys(maps ...reflect.Value) []string {
	seen := map[string]bool{}
	var keys []string
	for _, m := range maps {
		if m.IsNil() {
			continue
		}
		for _, k := range m.MapKeys() {
			name := k.String()
			if !seen[name] {
				seen[name] = true
				keys = append(keys, name)
			}
		}
	}
	slices.Sort(keys)
	return keys
}

func appendPath(path []string, key string) []string {
	out := make([]string, len(path)+1)
	copy(out, path)
	out[len(path)] = key
	return out
}

func parentPath(path []string) []string {
	if len(path) == 0 {
		return nil
	}
	return path[:len(path)-1]
}
