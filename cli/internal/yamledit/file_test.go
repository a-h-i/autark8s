// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package yamledit

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"go.yaml.in/yaml/v4"
)

func parse(t *testing.T, text string) *File {
	t.Helper()
	f, err := Parse([]byte(text))
	if err != nil {
		t.Fatalf("parse %q: %v", text, err)
	}
	return f
}

// read is the data of every document of the text.
func read(t *testing.T, text string) []any {
	t.Helper()
	var all []any
	for _, doc := range parse(t, text).Docs() {
		var v any
		if err := doc.Decode(&v); err != nil {
			t.Fatal(err)
		}
		all = append(all, v)
	}
	return all
}

func written(t *testing.T, f *File) string {
	t.Helper()
	out, err := f.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestBytesWritesEveryDocumentAndLeavesTheFileAsItWas(t *testing.T) {
	text := "1: a\ntrue: b\n~: c\nm: {80: web}\n---\nb: 2\n"
	f := parse(t, text)
	var before, after any
	if err := f.Docs()[0].Decode(&before); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, written(t, f)), read(t, text); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if err := f.Docs()[0].Decode(&after); err != nil || !reflect.DeepEqual(after, before) {
		t.Errorf("after Bytes: %v, %v, was %v", after, err, before)
	}
}

func TestAChangeChangesWhatWasAskedAndNothingElse(t *testing.T) {
	const text = "a: {x: 1, y: 2}\nl:\n  - p\n  - q\nn:\nkeep: true\n"
	for _, c := range []struct {
		name, want string
		change     func(doc *Node)
	}{
		{"set over a value", "a: {x: \"1\", y: 2}\nl: [p, q]\nn:\nkeep: true\n", func(d *Node) { d.Set("1", "a", "x") }},
		{"set in missing and null maps", "a: {x: 1, y: 2}\nl: [p, q]\nn: {m: {k: v}}\nnew: {m: [1]}\nkeep: true\n", func(d *Node) {
			d.Set("v", "n", "m", "k")
			d.Set([]int{1}, "new", "m")
		}},
		{"set a node", "a: 3\nl: [p, q]\nn:\nkeep: true\n", func(d *Node) { d.Get("a").Set(3) }},
		{"append", "a: {x: 1, y: 2}\nl: [p, q, r]\nn: [s]\nmore: {l: [t]}\nkeep: true\n", func(d *Node) {
			d.Append("r", "l")
			d.Append("s", "n")
			d.Append("t", "more", "l")
		}},
		{"remove a key and an item", "a: {y: 2}\nl: [q]\nn:\nkeep: true\n", func(d *Node) {
			d.Get("a", "x").Remove()
			d.Get("l").Items()[0].Remove()
		}},
	} {
		f := parse(t, text)
		c.change(f.Docs()[0])
		if got, want := read(t, written(t, f)), read(t, c.want); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", c.name, got, want)
		}
	}
}

func TestAnEmptiedMapOrListUnderACommentedKeyReadsBack(t *testing.T) {
	for _, text := range []string{
		"m: # who\n  k: v\n",
		"l: # which\n  # first\n  - a # one\n",
		"# head\nm:\n  # who\n  k: v\n  # foot\nz: 1\n",
		"l:\n  - m: # who\n      k: v\n",
		"m: # who\n  {}\n",
	} {
		f := parse(t, text)
		doc := f.Docs()[0]
		doc.Get("m", "k").Remove()
		for _, item := range doc.Get("l").Items() {
			if item.Get("m").Exists() {
				item.Get("m", "k").Remove()
			} else {
				item.Remove()
			}
		}
		out := written(t, f)
		var want any
		if err := doc.Decode(&want); err != nil {
			t.Fatal(err)
		}
		if got := read(t, out); !reflect.DeepEqual(got, []any{want}) {
			t.Errorf("%q: wrote %q, which reads %v, not %v", text, out, got, want)
		}
	}
}

const shared = "base: &base\n" +
	"  k: v\n" +
	"  deep: {d: 1}\n" +
	"second: &second {k: other, s: 2}\n" +
	"alias: *base\n" +
	"merged:\n" +
	"  <<: *base\n" +
	"  own: 1\n" +
	"both:\n" +
	"  <<: [*base, *second]\n" +
	"nested:\n" +
	"  <<: {<<: *second}\n" +
	"list: &list [*base]\n" +
	"again: *list\n"

func TestGetSeesThroughAliasesAndMergesWhatDecodeSees(t *testing.T) {
	doc := parse(t, shared).Docs()[0]
	var want map[string]any
	if err := doc.Decode(&want); err != nil {
		t.Fatal(err)
	}
	for _, path := range [][]string{
		{"alias", "k"}, {"merged", "k"}, {"merged", "own"}, {"merged", "deep", "d"}, {"both", "k"}, {"both", "s"}, {"nested", "k"},
	} {
		var expect any = want
		for _, key := range path {
			expect = expect.(map[string]any)[key]
		}
		var got any
		if err := doc.Get(path...).Decode(&got); err != nil || !reflect.DeepEqual(got, expect) {
			t.Errorf("%v: got %v (%v), want %v", path, got, err, expect)
		}
	}
	if doc.Get("merged", "<<").Exists() {
		t.Error("a merge key is not a key")
	}
	if items := doc.Get("again").Items(); len(items) != 1 || !items[0].Get("k").Exists() {
		t.Error("an aliased list")
	}
}

func TestAChangeThatWouldAlterAnotherValueIsRefused(t *testing.T) {
	for name, change := range map[string]func(doc *Node){
		"set through an alias":         func(d *Node) { d.Set("x", "alias", "k") },
		"set through a merge":          func(d *Node) { d.Set("x", "merged", "deep", "d") },
		"set a merged node":            func(d *Node) { d.Get("merged", "k").Set("x") },
		"set in an anchored map":       func(d *Node) { d.Set("x", "base", "k") },
		"set an anchored map":          func(d *Node) { d.Set("x", "base") },
		"append through an alias":      func(d *Node) { d.Append("x", "again") },
		"append over a merged list":    func(d *Node) { d.Append("x", "merged", "k") },
		"remove through an alias":      func(d *Node) { d.Get("alias", "k").Remove() },
		"remove a merged key":          func(d *Node) { d.Get("merged", "k").Remove() },
		"remove an anchored value":     func(d *Node) { d.Get("base").Remove() },
		"remove what a merge restores": func(d *Node) { d.Get("over", "k").Remove() },
		"remove a document":            func(d *Node) { d.Remove() },
		"set under a scalar":           func(d *Node) { d.Set("x", "merged", "own", "k") },
		"set a node as a value":        func(d *Node) { d.Set(d.Get("base"), "new") },
		"append to a map":              func(d *Node) { d.Append("x", "nested") },
	} {
		f := parse(t, shared+"over: {<<: *second, k: mine}\n")
		change(f.Docs()[0])
		if out, err := f.Bytes(); err == nil {
			t.Errorf("%s: wrote\n%s", name, out)
		}
	}
}

func TestAChangeBesideWhatIsSharedIsMade(t *testing.T) {
	f := parse(t, "base: &base {k: v}\nalias: *base\nmerged: {<<: *base}\n")
	doc := f.Docs()[0]
	doc.Set("mine", "merged", "k")
	doc.Get("alias").Remove()
	want := read(t, "base: {k: v}\nmerged: {k: mine}\n")
	if got := read(t, written(t, f)); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
}

func TestBytesRefusesAResultThatDoesNotReadBackAsTheSameData(t *testing.T) {
	for _, text := range []string{"m: {v: &x 1}\nc: *x\n", "z: &x 0\nm: {v: &x 1}\nc: *x\n"} {
		f := parse(t, text)
		f.Docs()[0].Get("m").Remove()
		if out, err := f.Bytes(); err == nil {
			t.Errorf("%q: wrote\n%s", text, out)
		}
	}
}

func TestBytesReturnsTheFirstError(t *testing.T) {
	f := parse(t, "a: 1\n")
	doc := f.Docs()[0]
	doc.Set("x", "a", "b")
	doc.Remove()
	if _, err := f.Bytes(); err == nil || !strings.Contains(err.Error(), "what is not a map") {
		t.Errorf("got %v", err)
	}
}

func TestAnAbsentNodeReadsAsNothingAndRefusesASetOrAppend(t *testing.T) {
	const text = "a: {x: 1}\nl: [p]\n"
	f := parse(t, text)
	doc := f.Docs()[0]
	v := "untouched"
	for _, n := range []*Node{doc.Get("b"), doc.Get("b", "c"), doc.Get("a", "x", "y"), doc.Get("l", "k")} {
		if n.Exists() || len(n.Items()) != 0 || n.Get("k").Exists() || n.Decode(&v) != nil || v != "untouched" {
			t.Error("an absent node answered")
		}
		n.Remove()
	}
	if got := written(t, f); !reflect.DeepEqual(read(t, got), read(t, text)) {
		t.Errorf("reads and removes changed it: %q", got)
	}
	for name, change := range map[string]func(*Node){
		"set":          func(n *Node) { n.Set(1) },
		"set a path":   func(n *Node) { n.Set(1, "k") },
		"append":       func(n *Node) { n.Append(1) },
		"append under": func(n *Node) { n.Append(1, "k") },
	} {
		f := parse(t, text)
		change(f.Docs()[0].Get("b"))
		if out, err := f.Bytes(); err == nil {
			t.Errorf("%s: wrote\n%s", name, out)
		}
	}
}

func TestAnEmptyTextIsOneEmptyDocument(t *testing.T) {
	for _, text := range []string{"", "# only a comment\n"} {
		f := parse(t, text)
		if len(f.Docs()) != 1 {
			t.Fatalf("%d documents", len(f.Docs()))
		}
		f.Docs()[0].Set("v", "k")
		if got := written(t, f); got != "k: v\n" {
			t.Errorf("%q: got %q", text, got)
		}
	}
}

func TestParseAndDecodeReturnTheLibrarysErrors(t *testing.T) {
	for _, text := range []string{"a: [b\n", "a: 1\na: 2\n", "a: &x [*x]\n", "a: {<<: 1}\n"} {
		if _, err := Parse([]byte(text)); err == nil {
			t.Errorf("%q: accepted", text)
		}
	}
	var into struct{ A int }
	err := parse(t, "a: text\n").Docs()[0].Decode(&into)
	var load *yaml.LoadErrors
	if !errors.As(err, &load) || len(load.Errors) != 1 {
		t.Errorf("got %v", err)
	}
}

func TestAnErrorNamesTheLineAndNoValueOfTheFile(t *testing.T) {
	const value = "hunter2"
	var into struct{ A int }
	errs := map[string]error{"decode": parse(t, "a: "+value+"\n").Docs()[0].Decode(&into)}
	for _, text := range []string{"a: !!int " + value + "\n", "a: *" + value + "\n", "a: !!binary " + value + "!\n"} {
		_, errs[text] = Parse([]byte(text))
	}
	for name, err := range errs {
		var load *yaml.LoadError
		if err == nil || strings.Contains(err.Error(), value) || name != "a: !!int hunter2\n" && !strings.Contains(err.Error(), "line 1") || !errors.As(err, &load) {
			t.Errorf("%q: %v", name, err)
		}
	}
}

func TestAnErrorSaysWhatIsWrongOnlyInFixedWords(t *testing.T) {
	for text, want := range map[string]string{
		"a: 1\nb: [x}\n":            "yaml: cannot read line 2: did not find expected ',' or ']'",
		"a: {b: 1]\n":               "yaml: cannot read line 1: did not find expected ',' or '}'",
		"a: [\n":                    "yaml: cannot read line 2: did not find expected node content",
		"a: 1\n- b\n":               "yaml: cannot read line 2: did not find expected key",
		"- a\nb: 1\n":               "yaml: cannot read line 2: did not find expected '-' indicator",
		"a: 1\n b: 2\n":             "yaml: cannot read line 2: mapping values are not allowed in this context",
		"a:\n\tb: 1\n":              "yaml: cannot read line 2: found character that cannot start any token",
		"a: 'x\n":                   "yaml: cannot read line 2: found unexpected end of stream",
		"hunter2: 1\nhunter2: 2\n":  "yaml: cannot read line 2: a key is already defined in this map",
		"a: *hunter2\n":             "yaml: cannot read line 1",
		"a: !!binary hunter2!\n":    "yaml: cannot read line 1",
		"a: 1\n---\nb: 1\n---\n[\n": "yaml: cannot read line 6: did not find expected node content",
	} {
		if _, err := Parse([]byte(text)); err == nil || err.Error() != want {
			t.Errorf("%q: got %v, want %s", text, err, want)
		}
	}
}

func TestAMapWithKeysThatAreNotPlainStringsIsNeitherReadNorChanged(t *testing.T) {
	for _, text := range []string{
		"{!!binary YQ==: b}\n",
		"{&k a: b, *k : c}\n",
		"{&k a: b}\n",
		"{1: b, a: c}\n",
		"<<: {!!binary YQ==: b}\nz: 1\n",
		"<<: [{!!binary YQ==: x}, {a: y}]\n",
		"{!!merge foo: {a: b}, !!merge bar: {a: c}}\n",
		"{!!merge foo: {a: b}}\n",
	} {
		for name, change := range map[string]func(*Node){
			"set":    func(d *Node) { d.Set(2, "a") },
			"append": func(d *Node) { d.Append(2, "new") },
		} {
			f := parse(t, text)
			change(f.Docs()[0])
			if out, err := f.Bytes(); err == nil {
				t.Errorf("%s on %q: wrote\n%s", name, text, out)
			}
		}
		f := parse(t, text)
		if f.Docs()[0].Get("a").Exists() {
			t.Errorf("%q: Get found a value", text)
		}
		if _, err := f.Bytes(); err == nil || !strings.Contains(err.Error(), "line ") {
			t.Errorf("%q: after only a Get: %v", text, err)
		}
	}
}

func TestAChangeOnAValueNoLongerInTheFileIsRefused(t *testing.T) {
	for name, change := range map[string]func(d *Node){
		"remove after the path was set": func(d *Node) {
			n := d.Get("a")
			d.Set(2, "a")
			n.Remove()
		},
		"set after a remove": func(d *Node) {
			n := d.Get("a")
			n.Remove()
			n.Set(2)
		},
		"set under a replaced map": func(d *Node) {
			n := d.Get("m", "x")
			d.Set(map[string]int{"x": 1}, "m")
			n.Set(9)
		},
		"append to a removed list": func(d *Node) {
			n := d.Get("l")
			n.Remove()
			n.Append("q")
		},
		"remove twice": func(d *Node) {
			n := d.Get("l").Items()[0]
			n.Remove()
			n.Remove()
		},
	} {
		f := parse(t, "a: 1\nm: {x: 1}\nl: [p]\n")
		change(f.Docs()[0])
		if out, err := f.Bytes(); err == nil {
			t.Errorf("%s: wrote\n%s", name, out)
		}
	}
}

func TestAHandleStaysWhileItsValueIsInTheFile(t *testing.T) {
	f := parse(t, "a: 1\nm: {x: 1}\n")
	doc := f.Docs()[0]
	a, m := doc.Get("a"), doc.Get("m")
	a.Set(2)
	a.Set(3)
	m.Set(2, "y")
	m.Get("x").Remove()
	doc.Set(true, "z")
	m.Set(4, "w")
	a.Remove()
	want := read(t, "m: {y: 2, w: 4}\nz: true\n")
	if got := read(t, written(t, f)); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
}

func TestAnErrorOfAChangeNamesNoKey(t *testing.T) {
	for name, change := range map[string]func(d *Node){
		"under a scalar":   func(d *Node) { d.Set(1, "s", "hunter2") },
		"a merge gives it": func(d *Node) { d.Get("over", "hunter2").Remove() },
	} {
		f := parse(t, "s: 1\nover: {<<: {hunter2: 1}, hunter2: 2}\n")
		change(f.Docs()[0])
		_, err := f.Bytes()
		if err == nil || strings.Contains(err.Error(), "hunter2") || !strings.Contains(err.Error(), "line ") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAKeyThatIsNotUTF8IsRefused(t *testing.T) {
	const bad = "\xff"
	for name, call := range map[string]func(d *Node){
		"set":    func(d *Node) { d.Set(2, bad) },
		"append": func(d *Node) { d.Append(2, "new", bad) },
		"get":    func(d *Node) { d.Get("a", bad) },
	} {
		f := parse(t, "a: {x: 1}\n")
		call(f.Docs()[0])
		if out, err := f.Bytes(); err == nil {
			t.Errorf("%s: wrote\n%s", name, out)
		}
	}
}

func TestSetKeepsCommentsOnAReplacedScalar(t *testing.T) {
	for name, c := range map[string]struct {
		was, want string
		change    func(*Node)
	}{
		"int":          {"vlan: 4000 # from the console\n", "vlan: 4012 # from the console\n", func(d *Node) { d.Set(4012, "vlan") }},
		"string":       {"# head\ndefault_issuer: x # why\n", "# head\ndefault_issuer: company-ca # why\n", func(d *Node) { d.Set("company-ca", "default_issuer") }},
		"bool":         {"flag: true # enabled\n", "flag: false # enabled\n", func(d *Node) { d.Set(false, "flag") }},
		"null to text": {"note: # later\n", "note: now # later\n", func(d *Node) { d.Set("now", "note") }},
	} {
		f := parse(t, c.was)
		c.change(f.Docs()[0])
		if got := written(t, f); got != c.want {
			t.Errorf("%s: wrote\n%s\nwant\n%s", name, got, c.want)
		}
	}
	for name, c := range map[string]struct {
		value any
		want  string
	}{
		"list": {[]int{1}, "a: [1]\n"},
		"map":  {map[string]int{"x": 1}, "a: {x: 1}\n"},
	} {
		f := parse(t, "a: 1 # note\n")
		f.Docs()[0].Set(c.value, "a")
		if got, want := read(t, written(t, f)), read(t, c.want); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", name, got, want)
		}
	}
}

func TestPruneRemovesTheValueAndEmptyMapsAlongItsPath(t *testing.T) {
	for name, c := range map[string]struct {
		was, want string
		change    func(*Node)
	}{
		"empty ancestors": {
			"keep: 1\na:\n  b:\n    c: 1\n",
			"keep: 1\n",
			func(d *Node) { d.Prune("a", "b", "c") },
		},
		"stops at non-empty map": {
			"a:\n  keep: []\n  b:\n    c: 1\n",
			"a:\n  keep: []\n",
			func(d *Node) { d.Prune("a", "b", "c") },
		},
		"stops before receiver": {
			"dns:\n  writers:\n    main: id\n",
			"dns: {}\n",
			func(d *Node) { d.Get("dns").Prune("writers", "main") },
		},
		"missing key leaves empty map alone": {
			"a: {b: {}}\n",
			"a: {b: {}}\n",
			func(d *Node) { d.Prune("a", "b", "missing") },
		},
		"merge key keeps map": {
			"base: &b {x: 1}\na: {<<: *b, own: 2}\n",
			"base: &b {x: 1}\na: {<<: *b}\n",
			func(d *Node) { d.Prune("a", "own") },
		},
		"without keys removes node": {
			"keep: 1\ngone: 2\n",
			"keep: 1\n",
			func(d *Node) { d.Get("gone").Prune() },
		},
	} {
		f := parse(t, c.was)
		c.change(f.Docs()[0])
		if got := written(t, f); got != c.want {
			t.Errorf("%s: wrote\n%s\nwant\n%s", name, got, c.want)
		}
	}
	f := parse(t, "a: &p {logs: 40d}\nb: *p\n")
	f.Docs()[0].Prune("b", "logs")
	if _, err := f.Bytes(); err == nil || !strings.Contains(err.Error(), "alias") {
		t.Errorf("aliased prune: %v", err)
	}
}

func TestFilesAreReadAndWrittenFromManyGoroutinesAtOnce(t *testing.T) {
	t.Parallel()
	var wait sync.WaitGroup
	for range 4 {
		wait.Go(func() {
			f, err := Parse([]byte("a: 1\n"))
			if err != nil {
				t.Error(err)
				return
			}
			f.Docs()[0].Set(2, "a")
			if _, err := f.Bytes(); err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
}
