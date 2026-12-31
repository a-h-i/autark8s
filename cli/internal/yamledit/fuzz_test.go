// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package yamledit

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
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
	"0\r\r\n0",
	"\xff\xfe0\r", // UTF-16, with 0D in a character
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

// ownError is every error of the layer in full; only a line number varies, so none can hold a value.
var ownError = regexp.MustCompile(`^(the changed YAML does not read back: )?(` +
	`yaml: cannot read (line \d+(: (` + alternatives(append(slices.Clone(reasons), keyTwice)) + `))?|a value)|` +
	`the changed YAML reads back as other data|` +
	`line \d+: cannot (append to what is not a list|set a key in what is not a map|remove a key that a merge also gives|` +
	`use a map unless its keys are plain strings, each once)|` +
	`cannot remove a document|cannot change a value that (an alias or a merge also reads|is not in the file)|` +
	`a Node is not a value: decode it first|a key is not UTF-8)$`)

func alternatives(texts []string) string {
	var quoted []string
	for _, text := range texts {
		quoted = append(quoted, regexp.QuoteMeta(text))
	}
	return strings.Join(quoted, "|")
}

// quotesNothing fails the test when err is not one of the layer's own errors.
func quotesNothing(t *testing.T, err error) {
	t.Helper()
	if err != nil && !ownError.MatchString(err.Error()) {
		t.Errorf("the error %q is not one of the layer's, so it may quote the file", err)
	}
}

// FuzzParse holds that Parse and Decode return, and that their errors quote nothing of the text.
func FuzzParse(f *testing.F) {
	for _, seed := range seeds {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, text []byte) {
		file, err := Parse(text)
		quotesNothing(t, err)
		if (file == nil) == (err == nil) {
			t.Fatalf("file %v, error %v", file, err)
		}
		if err != nil {
			return
		}
		for _, doc := range file.Docs() {
			var number int
			var record struct{ A, B int }
			quotesNothing(t, doc.Decode(&number))
			quotesNothing(t, doc.Decode(&record))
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
			quotesNothing(t, err)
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

// FuzzNodes holds that Decode takes every text Parse does, and that Encode writes such a text as Bytes does and refuses it when Bytes does.
func FuzzNodes(f *testing.F) {
	for _, seed := range seeds {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, text []byte) {
		docs, err := Decode(text)
		quotesNothing(t, err)
		file, refused := Parse(text)
		if refused != nil {
			return
		}
		if err != nil {
			t.Fatalf("Decode refuses what Parse takes: %v", err)
		}
		if len(docs) == 0 {
			return
		}
		out, err := Encode(docs)
		quotesNothing(t, err)
		want, wantErr := file.Bytes()
		if (err == nil) != (wantErr == nil) || err == nil && !bytes.Equal(out, want) {
			t.Fatalf("Encode wrote %q (%v), and Bytes %q (%v)", out, err, want, wantErr)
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
				_, err := file.Bytes()
				if err == nil {
					t.Fatalf("%q: no item %d at %v", text, s.item, path)
				}
				quotesNothing(t, err)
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
			quotesNothing(t, err)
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

// draw builds plain data from fuzz bytes; used up, they read as zeros.
type draw struct{ bytes []byte }

func (d *draw) next(n int) int {
	if len(d.bytes) == 0 {
		return 0
	}
	b := d.bytes[0]
	d.bytes = d.bytes[1:]
	return int(b) % n
}

// word starts and ends in a letter, so no ": " or " #" can form in or around it.
func (d *draw) word() string {
	inner := []rune("az09_./-:#@+=é")
	w := []rune{'s'}
	for range d.next(5) {
		w = append(w, inner[d.next(len(inner))])
	}
	return string(append(w, 'z'))
}

// data is a string, integer, boolean or null, or above the depth limit a map or list of these.
func (d *draw) data(depth int) any {
	kinds := 6
	if depth >= 3 {
		kinds = 4
	}
	switch d.next(kinds) {
	case 0:
		s := d.word()
		for range d.next(3) {
			s += " " + d.word()
		}
		return s
	case 1:
		return (d.next(256) - 128) * (1 + d.next(256)*d.next(256)*d.next(256))
	case 2:
		return d.next(2) == 1
	case 3:
		return nil
	case 4:
		return d.object(depth, d.next(4))
	default:
		return d.list(depth, d.next(4))
	}
}

// object is a map of size entries, its keys each once.
func (d *draw) object(depth, size int) map[string]any {
	m := map[string]any{}
	for i := range size {
		key := "k" + strconv.Itoa(i)
		if d.next(2) == 1 {
			key += d.word()
		}
		m[key] = d.data(depth + 1)
	}
	return m
}

func (d *draw) list(depth, size int) []any {
	l := []any{}
	for range size {
		l = append(l, d.data(depth+1))
	}
	return l
}

// document is a block map or list with something in it, as every collection inside it is.
func (d *draw) document() any {
	var fill func(any) any
	fill = func(v any) any {
		switch v := v.(type) {
		case map[string]any:
			if len(v) == 0 {
				return "sz"
			}
			for k := range v {
				v[k] = fill(v[k])
			}
		case []any:
			if len(v) == 0 {
				return "sz"
			}
			for i := range v {
				v[i] = fill(v[i])
			}
		}
		return v
	}
	if d.next(2) == 1 {
		return fill(d.list(0, 1+d.next(3)))
	}
	return fill(d.object(0, 1+d.next(3)))
}

// render writes v as block YAML; under a key, a list is indented by listIndent.
func render(v any, listIndent string) string {
	var lines []string
	switch v := v.(type) {
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			indent := "  "
			if _, ok := v[key].([]any); ok {
				indent = listIndent
			}
			switch v[key].(type) {
			case []any, map[string]any:
				lines = append(lines, key+":")
				for _, line := range strings.Split(strings.TrimSuffix(render(v[key], listIndent), "\n"), "\n") {
					lines = append(lines, indent+line)
				}
			default:
				lines = append(lines, key+": "+strings.TrimSuffix(render(v[key], listIndent), "\n"))
			}
		}
	case []any:
		for _, item := range v {
			for i, line := range strings.Split(strings.TrimSuffix(render(item, listIndent), "\n"), "\n") {
				lead := "  "
				if i == 0 {
					lead = "- "
				}
				lines = append(lines, lead+line)
			}
		}
	case nil:
		lines = []string{"null"}
	default:
		lines = []string{fmt.Sprint(v)}
	}
	return strings.Join(lines, "\n") + "\n"
}

// comment is "#" and some text on one line.
func (d *draw) comment() string {
	inner := []rune("az09 \t#:-?,[]{}&*!|>'\"%@`<=é")
	text := []rune{'#'}
	for range d.next(8) {
		text = append(text, inner[d.next(len(inner))])
	}
	return string(text)
}

// commented puts comments above and after the lines of text, and at its end.
func (d *draw) commented(text string) string {
	var out strings.Builder
	for line := range strings.Lines(text) {
		if d.next(4) == 1 {
			out.WriteString(strings.Repeat(" ", d.next(5)) + d.comment() + "\n")
		}
		out.WriteString(strings.TrimSuffix(line, "\n"))
		if d.next(4) == 1 {
			out.WriteString(" " + d.comment())
		}
		out.WriteString("\n")
	}
	if d.next(4) == 1 {
		out.WriteString(d.comment() + "\n")
	}
	return out.String()
}

// target is a place a change may be made: a path that exists, and a key to add under it or none.
type target struct {
	path []step
	add  string
}

// targets are the places in data where op has the right kind of value.
func targets(data any, op int, path []step) []target {
	var all []target
	here := slices.Clone(path)
	switch v := data.(type) {
	case map[string]any:
		if op != 2 {
			all = append(all, target{here, "new"})
		}
		for _, key := range slices.Sorted(maps.Keys(v)) {
			all = append(all, targets(v[key], op, append(here, step{key: key}))...)
		}
	case []any:
		for i := range v {
			all = append(all, targets(v[i], op, append(slices.Clone(here), step{item: i, list: true}))...)
		}
	case nil:
		if op != 2 {
			all = append(all, target{here, "new"})
		}
	}
	_, isList := data.([]any)
	if op == 0 || op == 1 && (isList || data == nil) || op == 2 && len(here) > 0 {
		all = append(all, target{path: here})
	}
	return all
}

// FuzzPlain holds that plain block YAML, comments and all, is parsed, decoded, written and changed as asked, and never refused.
func FuzzPlain(f *testing.F) {
	for i := range 200 {
		sum := sha256.Sum256([]byte{byte(i)})
		notes := sha256.Sum256(sum[:])
		f.Add(sum[:], notes[:], uint8(i), uint16(i*7))
	}
	f.Fuzz(func(t *testing.T, shape, comments []byte, op uint8, pick uint16) {
		d := &draw{shape}
		listIndent := []string{"", "  "}[d.next(2)]
		var docs []any
		var text []string
		for range 1 + d.next(2) {
			docs = append(docs, d.document())
			text = append(text, render(docs[len(docs)-1], listIndent))
		}
		source := []byte((&draw{comments}).commented(strings.Join(text, "---\n")))
		if got, err := documents(source); err != nil || !reflect.DeepEqual(got, docs) {
			t.Fatalf("the test rendered %q, which holds %#v (%v), not %#v", source, got, err, docs)
		}
		file, err := Parse(source)
		if err != nil {
			t.Fatalf("Parse refused %q: %v", source, err)
		}
		write := func(what string, want []any) {
			out, err := file.Bytes()
			if err != nil {
				t.Fatalf("%s on %q refused: %v", what, source, err)
			}
			if got, err := documents(out); err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("%s on %q wrote %q, which holds %#v (%v), not %#v", what, source, out, got, err, want)
			}
		}
		write("Bytes", docs)
		nodes, err := Decode(source)
		if err != nil {
			t.Fatalf("Decode refused %q: %v", source, err)
		}
		if out, err := Encode(nodes); err != nil {
			t.Fatalf("Encode refused %q: %v", source, err)
		} else if got, err := documents(out); err != nil || !reflect.DeepEqual(got, docs) {
			t.Fatalf("Encode of %q wrote %q, which holds %#v (%v), not %#v", source, out, got, err, docs)
		}

		kind := int(op % 3)
		which := d.next(len(docs))
		all := targets(docs[which], kind, nil)
		if len(all) == 0 {
			return
		}
		at := all[int(pick)%len(all)]
		full := at.path
		var keys []string
		if at.add != "" {
			full, keys = append(slices.Clone(at.path), step{key: at.add}), []string{at.add}
		}
		// Some of the path's last keys go to the change itself, the others to Get.
		split := len(at.path)
		if kind != 2 {
			for split > 0 && !at.path[split-1].list && d.next(2) == 1 {
				split--
				keys = slices.Insert(keys, 0, at.path[split].key)
			}
		}
		node := file.Docs()[which]
		for _, s := range at.path[:split] {
			if !s.list {
				node = node.Get(s.key)
			} else if items := node.Items(); s.item < len(items) {
				node = items[s.item]
			} else {
				t.Fatalf("%q: no item %d at %v", source, s.item, at.path)
			}
		}

		value := d.data(1)
		var want any
		var possible bool
		var what string
		switch kind {
		case 0:
			what = "Set"
			node.Set(value, keys...)
			want, possible = changed(docs[which], full, func(any) (any, bool) { return value, true })
		case 1:
			what = "Append"
			node.Append(value, keys...)
			want, possible = changed(docs[which], full, func(old any) (any, bool) {
				list, ok := old.([]any)
				return append(slices.Clone(list), value), ok || old == nil
			})
		default:
			what = "Remove"
			node.Remove()
			want, possible = removed(docs[which], full)
		}
		if !possible {
			t.Fatalf("the test picked a change with no meaning: %s at %v on %q", what, full, source)
		}
		after := slices.Clone(docs)
		after[which] = want
		write(fmt.Sprintf("%s %#v at %v %q", what, value, at.path, keys), after)
	})
}
