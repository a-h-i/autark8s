// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package yamledit

import (
	"bytes"
	"errors"
	"io"
	"maps"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

// seeds are the shapes the repository writes, and the odd forms a text can take.
var seeds = []string{
	"",
	"# only a comment\n",
	"1: a\ntrue: b\n~: c\nm: {80: web}\n---\nb: 2\n",
	"a: {x: 1, y: 2}\nl:\n  - p\n  - q\nn:\nkeep: true\n",
	"m: # who\n  k: v\n",
	"l: # which\n  # first\n  - a # one\n",
	"# head\nm:\n  # who\n  k: v\n  # foot\nz: 1\n",
	"l:\n  - m: # who\n      k: v\n",
	"m: # who\n  {}\n",
	shared,
	shared + "over: {<<: *second, k: mine}\n",
	"base: &base {k: v}\nalias: *base\nmerged: {<<: *base}\n",
	"m: {v: &x 1}\nc: *x\n",
	"z: &x 0\nm: {v: &x 1}\nc: *x\n",
	"a: [b\n",
	"a: 1\na: 2\n",
	"a: &x [*x]\n",
	"a: {<<: 1}\n",
	"a: !!int hunter2\n",
	"a: *hunter2\n",
	"a: !!binary hunter2!\n",
	"{!!binary YQ==: b}\n",
	"{&k a: b, *k : c}\n",
	"{&k a: b}\n",
	"{1: b, a: c}\n",
	"<<: {!!binary YQ==: b}\nz: 1\n",
	"<<: [{!!binary YQ==: x}, {a: y}]\n",
	"{!!merge foo: {a: b}, !!merge bar: {a: c}}\n",
	"{!!merge foo: {a: b}}\n",
	"a: .nan\nb: -.inf\nc: -0.0\n",
	"a: !!binary /w==\nt: 2001-02-03T04:05:06+07:00\n",
	"? [1]\n: a\n",
	"? {a: 1}\n: b\n",
	"a: 1\r\nb:\n  - c\rd: 2\r\n",
	"a: \xff\xfe\n",
	"\xef\xbb\xbfa: 1\n",
	"a: |\n  one\n  two\nb: >-\n  three\n\n  four\n",
	"a: \"x\\ny\\u2028z\"\nb: 'it''s'\n",
	"%YAML 1.1\n---\na: yes\n",
	"--- !local\na: !local b\n...\n---\n",
	"dns:\n  default:\n    host:\n      primary: 9.9.9.9\n  providers:\n    main:\n      driver: route53\n      settings:\n        region: us-east-1\n" +
		"repo:\n  url: ssh://git@github.com/example/project\n  known_hosts:\n    - github.com ssh-ed25519 AAAAexample\n" +
		"admins:\n  example-admin:\n    age_key: age1example\nclusters:\n  ci:\n    age_key: age1example\n",
	"# Managed.\napiVersion: source.toolkit.fluxcd.io/v1\nkind: OCIRepository\nmetadata:\n  name: autark8s\nspec:\n  ref:\n    tag: v0.2.5\n" +
		"  verify:\n    matchOIDCIdentity:\n      - issuer: '^https://token\\.actions$'\n---\napiVersion: v1\nkind: ConfigMap\ndata: {}\n",
	"hosts:\n  ryzen:\n    address: 192.0.2.1\n    drives: [nvme-a, nvme-b]\n    vlans:\n      - {id: 4000, mtu: 1400}\n",
}

// documents is the data of every document of text as the library loads it, a text without one being one null.
func documents(text []byte) ([]any, error) {
	loader, err := yaml.NewLoader(bytes.NewReader(text), yaml.WithV4Defaults())
	if err != nil {
		return nil, err
	}
	var all []any
	for {
		var v any
		if err := loader.Load(&v); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, err
		}
		all = append(all, v)
	}
	if len(all) == 0 {
		all = []any{nil}
	}
	return all, nil
}

var (
	words      = regexp.MustCompile(`[\pL\pN_]{6,}`)
	lineNumber = regexp.MustCompile(`line \d+`)
)

// ownWords are the words of the layer's errors, which a text may hold too.
const ownWords = "yaml cannot read a value the changed YAML does not read back as other data " +
	"cannot use a map unless its keys are plain strings, each once change a value that an alias or a merge also reads " +
	"append to what is not a list set a key in what is not a map remove a document a key that a merge also gives " +
	"that is not in the file a Node is not a value: decode it first a key is not UTF-8"

// quotesNothing fails the test when err holds a word of the text, or of given, that is not one of the layer's own.
func quotesNothing(t *testing.T, err error, text []byte, given ...string) {
	t.Helper()
	if err == nil {
		return
	}
	message := lineNumber.ReplaceAllString(err.Error(), "")
	for _, source := range append(given, string(text)) {
		for _, word := range words.FindAllString(source, -1) {
			if strings.Contains(message, word) && !strings.Contains(ownWords, word) {
				t.Errorf("the error %q quotes %q", err, word)
			}
		}
	}
}

// FuzzParse holds that Parse and Decode return, and that their errors quote nothing of the text.
func FuzzParse(f *testing.F) {
	for _, seed := range seeds {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, text []byte) {
		file, err := Parse(text)
		quotesNothing(t, err, text)
		if (file == nil) == (err == nil) {
			t.Fatalf("file %v, error %v", file, err)
		}
		if err != nil {
			return
		}
		for _, doc := range file.Docs() {
			var number int
			var record struct{ A, B int }
			quotesNothing(t, doc.Decode(&number), text)
			quotesNothing(t, doc.Decode(&record), text)
		}
	})
}

// FuzzRoundTrip holds that Bytes refuses an accepted text, or writes one with the same data.
func FuzzRoundTrip(f *testing.F) {
	for _, seed := range seeds {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, text []byte) {
		file, err := Parse(text)
		if err != nil {
			return
		}
		want, err := documents(text)
		if err != nil {
			t.Fatalf("Parse accepted what the library does not load: %v", err)
		}
		out, err := file.Bytes()
		if err != nil {
			quotesNothing(t, err, text)
			return
		}
		if _, err := Parse(out); err != nil {
			t.Fatalf("wrote %q, which Parse refuses: %v", out, err)
		}
		if got, err := documents(out); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("wrote %q, which holds %#v (%v), not %#v", out, got, err, want)
		}
	})
}

// step is one move down a document: a key of a map, or else an item of a list.
type step struct {
	key  string
	item int
	list bool
}

// walk picks a path of the data, one move for each byte of picks.
func walk(data any, picks []byte) []step {
	var path []step
	for _, pick := range picks {
		switch v := data.(type) {
		case map[string]any:
			if len(v) == 0 {
				return path
			}
			key := slices.Sorted(maps.Keys(v))[int(pick)%len(v)]
			path, data = append(path, step{key: key}), v[key]
		case map[any]any:
			var keys []string
			for k := range v {
				if s, ok := k.(string); ok {
					keys = append(keys, s)
				}
			}
			if len(keys) == 0 {
				return path
			}
			slices.Sort(keys)
			key := keys[int(pick)%len(keys)]
			path, data = append(path, step{key: key}), v[key]
		case []any:
			if len(v) == 0 {
				return path
			}
			i := int(pick) % len(v)
			path, data = append(path, step{item: i, list: true}), v[i]
		default:
			return path
		}
	}
	return path
}

// changed is data with change made at the path, without touching data; false means the change has to be refused.
func changed(data any, path []step, change func(old any) (any, bool)) (any, bool) {
	if len(path) == 0 {
		return change(data)
	}
	s := path[0]
	if s.list {
		list, ok := data.([]any)
		if !ok || s.item >= len(list) {
			return nil, false
		}
		v, ok := changed(list[s.item], path[1:], change)
		out := slices.Clone(list)
		out[s.item] = v
		return out, ok
	}
	m, ok := data.(map[string]any)
	if !ok && data != nil {
		return nil, false
	}
	old := m[s.key]
	var v any
	switch {
	case len(path) == 1:
		v, ok = change(old)
	default:
		v, ok = changed(old, path[1:], change)
	}
	out := maps.Clone(m)
	if out == nil {
		out = map[string]any{}
	}
	out[s.key] = v
	return out, ok
}

// removed is data without what stands at the path.
func removed(data any, path []step) (any, bool) {
	if len(path) == 0 {
		return nil, false
	}
	s := path[len(path)-1]
	return changed(data, path[:len(path)-1], func(holder any) (any, bool) {
		if s.list {
			list, ok := holder.([]any)
			if !ok || s.item >= len(list) {
				return nil, false
			}
			return slices.Delete(slices.Clone(list), s.item, s.item+1), true
		}
		m, ok := holder.(map[string]any)
		out := maps.Clone(m)
		delete(out, s.key)
		return out, ok
	})
}

// value is what a change writes, and the data it has to read back as.
func value(kind uint8, s string, n int64) (in, data any) {
	switch kind % 8 {
	case 0:
		return s, s
	case 1:
		return int(n), int(n)
	case 2:
		x := float64(n%1000) + 0.5
		return x, x
	case 3:
		x := float64(n % int64(math.MaxInt32))
		return x, int(x)
	case 4:
		return n%2 == 0, n%2 == 0
	case 5:
		return nil, nil
	case 6:
		return []string{s, s}, []any{s, s}
	default:
		return map[string]any{"k": s, "l": []any{}}, map[string]any{"k": s, "l": []any{}}
	}
}

// FuzzChange holds that Set, Append or Remove is refused, or changes what was asked and nothing else.
func FuzzChange(f *testing.F) {
	for i, seed := range seeds {
		for op := range uint8(3) {
			f.Add([]byte(seed), []byte{byte(i), 0, 1}, op, uint8(i), uint8(0), "new", "- [x]: #1\n", int64(1))
			f.Add([]byte(seed), []byte{1}, op, uint8(i+1), uint8(1), "<<", "null", int64(-7))
			f.Add([]byte(seed), []byte{0, 0}, op, uint8(i+2), uint8(2), "k", "*a", int64(2))
		}
	}
	f.Fuzz(func(t *testing.T, text, picks []byte, op, kind, extra uint8, key, s string, n int64) {
		file, err := Parse(text)
		if err != nil {
			return
		}
		before, err := documents(text)
		if err != nil {
			t.Fatalf("Parse accepted what the library does not load: %v", err)
		}
		docs := file.Docs()
		if len(docs) != len(before) {
			t.Fatalf("%d documents, the library loads %d", len(docs), len(before))
		}
		which := 0
		if len(picks) > 0 {
			which, picks = int(picks[0])%len(docs), picks[1:]
		}
		path := walk(before[which], picks)

		// Set and Append take the last keys of the path themselves, after up to two that are not there yet.
		split, full := len(path), slices.Clone(path)
		var keys []string
		if op%3 != 2 {
			for split > 0 && !path[split-1].list && len(path)-split < int(extra/3)%4 {
				split--
			}
			for _, s := range path[split:] {
				keys = append(keys, s.key)
			}
			for i := range int(extra) % 3 {
				k := key + strings.Repeat("'", i)
				keys, full = append(keys, k), append(full, step{key: k})
			}
		}

		node := docs[which]
		for _, s := range path[:split] {
			if !s.list {
				node = node.Get(s.key)
				continue
			}
			items := node.Items()
			if s.item >= len(items) {
				if _, err := file.Bytes(); err == nil {
					t.Fatalf("%q: no item %d at %v", text, s.item, path)
				}
				return
			}
			node = items[s.item]
		}

		in, data := value(kind, s, n)
		var want any
		var possible bool
		var what string
		switch op % 3 {
		case 0:
			what = "Set"
			node.Set(in, keys...)
			want, possible = changed(before[which], full, func(any) (any, bool) { return data, true })
		case 1:
			what = "Append"
			node.Append(in, keys...)
			want, possible = changed(before[which], full, func(old any) (any, bool) {
				list, ok := old.([]any)
				return append(slices.Clone(list), data), ok || old == nil
			})
		default:
			what = "Remove"
			node.Remove()
			want, possible = removed(before[which], path)
		}

		out, err := file.Bytes()
		if err != nil {
			quotesNothing(t, err, text, append(keys, s, key)...)
			return
		}
		if !possible {
			t.Fatalf("%s %#v at %v %q on %q has to be refused, wrote %q", what, in, path, keys, text, out)
		}
		after := slices.Clone(before)
		after[which] = want
		if got, err := documents(out); err != nil || !reflect.DeepEqual(got, after) {
			t.Fatalf("%s %#v at %v %q on %q wrote %q, which holds %#v (%v), not %#v", what, in, path, keys, text, out, got, err, after)
		}
		if _, err := Parse(out); err != nil {
			t.Fatalf("wrote %q, which Parse refuses: %v", out, err)
		}
	})
}
