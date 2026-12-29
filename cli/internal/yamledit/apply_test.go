// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package yamledit

import (
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"
)

const (
	// head is the text above the clusters, with a layout an encoder would not keep.
	head = "name:   ingress\n\nvlan: 4000 # fixed\nsubnets:\n- { ip: \"192.0.2.0\",  mask: 29 }\n\n"
	ci   = "  ci: { addresses: [] } # runs our jobs\n"
	prod = "  production:\n    addresses:\n      - { ip: \"192.0.2.3\", prefix: 32 }\n"
	obs  = "  observability: {addresses: []}\n"
	tail = "\nowner: |\n  a text\n\n  of # several lines\n"
	all  = head + "clusters:\n" + ci + "\n" + prod + obs + tail
)

func remove(keys ...string) Change { return Remove([]string{"clusters"}, keys...) }

func put(keys ...string) Change {
	var entries []Entry
	for _, k := range keys {
		entries = append(entries, Entry{Key: k, Value: map[string]any{"addresses": []any{}}})
	}
	return Put([]string{"clusters"}, entries...)
}

func apply(t *testing.T, text string, change Change, want string) {
	t.Helper()
	got, err := Apply([]byte(text), change)
	if err != nil {
		t.Errorf("%q: %v", text, err)
	} else if string(got) != want {
		t.Errorf("%q gave\n%q\nwant\n%q", text, got, want)
	}
}

func TestApplyTakesEntriesOutOfABlockMap(t *testing.T) {
	apply(t, all, remove("ci"), head+"clusters:\n"+"\n"+prod+obs+tail)
	apply(t, all, remove("production"), head+"clusters:\n"+ci+"\n"+obs+tail)
	apply(t, all, remove("observability"), head+"clusters:\n"+ci+"\n"+prod+tail)
	apply(t, all, remove("observability", "ci"), head+"clusters:\n"+"\n"+prod+tail)
	apply(t, all, remove("ci", "production", "observability"), head+"clusters: {}\n"+"\n"+tail)
	apply(t, "clusters:\n"+ci, remove("ci"), "clusters: {}\n")
	apply(t, all, remove("staging"), all)
}

func TestApplyPutsEntriesAfterTheOthers(t *testing.T) {
	apply(t, all, put("staging"), head+"clusters:\n"+ci+"\n"+prod+obs+"  staging: { addresses: [] }\n"+tail)
	apply(t, "clusters:\n    a: {}\n", put("b", "true"),
		"clusters:\n    a: {}\n    b: { addresses: [] }\n    \"true\": { addresses: [] }\n")
	// A comment below the last entry stays below what the entry holds, not directly above a later one.
	apply(t, "clusters:\n  a: {}\n  # below a\n", put("b"), "clusters:\n  a: {}\n  b: { addresses: [] }\n  # below a\n")
	apply(t, "clusters:\n  a:\n    note: |\n      # text\n\nv: 1\n", put("b"),
		"clusters:\n  a:\n    note: |\n      # text\n  b: { addresses: [] }\n\nv: 1\n")
	apply(t, "clusters:\n  a: {}\n...\n", put("b"), "clusters:\n  a: {}\n  b: { addresses: [] }\n...\n")
	apply(t, all, put(), all)
}

func TestApplyStartsABlockForTheFirstEntry(t *testing.T) {
	for text, want := range map[string]string{
		"clusters: {}\nvlan: 1\n":           "clusters:\n  b: { addresses: [] }\nvlan: 1\n",
		"clusters: {} # who\n":              "clusters: # who\n  b: { addresses: [] }\n",
		"clusters: &group {}\n":             "clusters: &group\n  b: { addresses: [] }\n",
		"clusters:\n  {}\n":                 "clusters:\n  b: { addresses: [] }\n",
		"clusters: {}":                      "clusters:\n  b: { addresses: [] }",
		"{ name: ingress, clusters: {} }\n": "{ name: ingress, clusters: { b: { addresses: [] } } }\n",
		"clusters: { # none yet\n}\n":       "clusters: { # none yet\n  b: { addresses: [] }\n}\n",
	} {
		apply(t, text, put("b"), want)
	}
	apply(t, "clusters: {}\n", put("b", "c"), "clusters:\n  b: { addresses: [] }\n  c: { addresses: [] }\n")
}

func TestApplyEditsAMapInBraces(t *testing.T) {
	const line = "clusters: {ci: {addresses: []}, production: {addresses: []}} # group\n"
	apply(t, line, remove("ci"), "clusters: {production: {addresses: []}} # group\n")
	apply(t, line, remove("production"), "clusters: {ci: {addresses: []}} # group\n")
	apply(t, line, remove("production", "ci"), "clusters: {} # group\n")
	apply(t, line, put("b"), "clusters: {ci: {addresses: []}, production: {addresses: []}, b: { addresses: [] }} # group\n")
	apply(t, "clusters: {a: {},}\n", put("b"), "clusters: {a: {}, b: { addresses: [] }}\n")
	apply(t, "{ name: x, clusters: { a: {} } }\n", remove("a"), "{ name: x, clusters: {} }\n")

	const over = "clusters: {\n  # about a\n  a: {}, # beside a\n  # about b\n  b: {\n    addresses: []\n  },\n\n  # detached\n\n  c: {addresses: [\"}\"]} # beside c\n}\n"
	apply(t, over, remove("a"), "clusters: {\n  # about b\n  b: {\n    addresses: []\n  },\n\n  # detached\n\n  c: {addresses: [\"}\"]} # beside c\n}\n")
	apply(t, over, remove("b"), "clusters: {\n  # about a\n  a: {}, # beside a\n\n  # detached\n\n  c: {addresses: [\"}\"]} # beside c\n}\n")
	apply(t, over, remove("c"), "clusters: {\n  # about a\n  a: {}, # beside a\n  # about b\n  b: {\n    addresses: []\n  },\n\n  # detached\n\n}\n")
	apply(t, over, remove("a", "b", "c"), "clusters: {\n\n  # detached\n\n}\n")
	apply(t, over, put("d"), "clusters: {\n  # about a\n  a: {}, # beside a\n  # about b\n  b: {\n    addresses: []\n  },\n\n  # detached\n\n  c: {addresses: [\"}\"]}, # beside c\n  d: { addresses: [] }\n}\n")
	apply(t, "clusters: {\n  a: {},\n}\n", put("b"), "clusters: {\n  a: {},\n  b: { addresses: [] },\n}\n")
	apply(t, "clusters: {\n  a: {}, b: {} }\n", remove("b"), "clusters: {\n  a: {} }\n")
}

// The comments of each row of the plan's table, as a removed entry owns them or not.
func TestApplyTakesOnlyTheCommentsAnEntryOwns(t *testing.T) {
	const text = "# file\nclusters: # on the map\n  # whole list\n\n  # above a\n  a: # beside a\n    # inside a\n    addresses: []\n    # below a, indented like it\n\n  # parted from b\n\n  # above b\n  b: {}\n  # between, above c\n  c: {}\n  # below c\n"
	const top = "# file\nclusters: # on the map\n  # whole list\n\n"
	const a = "  # above a\n  a: # beside a\n    # inside a\n    addresses: []\n"
	const belowA = "    # below a, indented like it\n\n  # parted from b\n\n"
	const b = "  # above b\n  b: {}\n"
	const c = "  # between, above c\n  c: {}\n"
	apply(t, text, remove("a"), top+belowA+b+c+"  # below c\n")
	apply(t, text, remove("b"), top+a+belowA+c+"  # below c\n")
	apply(t, text, remove("c"), top+a+belowA+b+"  # below c\n")
	apply(t, "clusters:\n  b: {}\n  # above c\n  c: {}\n  d: {}\n", remove("b"), "clusters:\n  # above c\n  c: {}\n  d: {}\n")
	// Two removed with a comment between them, named in both orders.
	const two = "clusters:\n  ci: {}\n  # above production\n  production: {}\n"
	apply(t, two, remove("ci", "production"), "clusters: {}\n")
	apply(t, two, remove("production", "ci"), "clusters: {}\n")
	const parted = "clusters:\n  ci: {}\n  # below ci\n\n  production: {}\n"
	apply(t, parted, remove("production", "ci"), "clusters: {}\n  # below ci\n\n")
}

func TestApplyRemovesBesideAndDirectlyAboveAndNoOtherComment(t *testing.T) {
	const top = "name: spare\nclusters:\n  # about the whole list\n\n"
	const a = "  # about a\n  a: {addresses: []} # beside a\n"
	const b = "  b:\n    addresses:\n      - ip: 192.0.2.3 # inside b\n        prefix: 32\n"
	const raw = top + a + "  # below a\n\n" + b + "    # below b\n  c: {addresses: []}\n"
	apply(t, raw, remove("a"), top+"  # below a\n\n"+b+"    # below b\n  c: {addresses: []}\n")
	apply(t, raw, remove("b"), top+a+"  # below a\n\n    # below b\n  c: {addresses: []}\n")
	apply(t, "clusters:\n  a: {}\n  # below a\n", remove("a"), "clusters: {}\n  # below a\n")

	const empty = "name: spare\nclusters: {} # who\nvlan: 4000\n"
	const full = "name: spare\nclusters: # who\n  b: { addresses: [] }\nvlan: 4000\n"
	apply(t, empty, put("b"), full)
	apply(t, full, remove("b"), empty)
}

func TestApplyKeepsAnchorsBytesAndLineEnds(t *testing.T) {
	apply(t, "clusters: &group\n  ci: {}\n", remove("ci"), "clusters: &group {}\n")
	apply(t, "clusters: # who\n  &group\n  ci: {}\n", remove("ci"), "clusters: # who\n  &group {}\n")
	apply(t, "clusters:\n  ci: &mine {}\n  b: {}\n", remove("ci"), "clusters:\n  b: {}\n")
	apply(t, "clusters:\n  ci: {obsolete: {x: 1, x: 2}}\n  b: {}\n", remove("ci"), "clusters:\n  b: {}\n")
	apply(t, "é: {é: é}\nclusters: {é: {}, ci: {}}\n", remove("ci"), "é: {é: é}\nclusters: {é: {}}\n")
	apply(t, "é: é\nclusters:\n  ci: {a: é}\n  é: {}\n", remove("é"), "é: é\nclusters:\n  ci: {a: é}\n")
	apply(t, "\ufeffclusters:\n  ci: {}\n  b: {}\n", remove("ci"), "\ufeffclusters:\n  b: {}\n")
	apply(t, "\ufeffclusters: {ci: {}}\n", put("b"), "\ufeffclusters: {ci: {}, b: { addresses: [] }}\n")
	apply(t, "clusters:\r\n  ci: {}\r\n  b: {}\r\n", remove("b"), "clusters:\r\n  ci: {}\r\n")
	apply(t, "clusters:\r\n  ci: {}\r\n", put("b"), "clusters:\r\n  ci: {}\r\n  b: { addresses: [] }\r\n")
	apply(t, "clusters:\n  ci: {}\n  b: {}", remove("b"), "clusters:\n  ci: {}")
	apply(t, "clusters:\n  ci: {}", put("b"), "clusters:\n  ci: {}\n  b: { addresses: [] }")
	apply(t, "clusters:\n  ci:\n    addresses: []\n  b: {}\n", remove("ci"), "clusters:\n  b: {}\n")
	apply(t, "clusters:\n  ci: {\n    addresses: []\n  }\n  b: {}\n", remove("ci"), "clusters:\n  b: {}\n")
}

func TestApplyRefusesALayoutItCantKeep(t *testing.T) {
	const out = "; take ci out of clusters by hand"
	const in = "; add `b: { addresses: [] }` under clusters by hand"
	for _, c := range []struct {
		name, text string
		change     Change
		want       string
	}{
		{"mixed line ends", "a: 1\r\nclusters:\n  ci: {}\n", remove("ci"), "line 2: the line ends are mixed" + out},
		{"a lone CR", "clusters:\n  ci: {}\ra: 1\n", remove("ci"), "line 2: a carriage return stands alone" + out},
		{"a Unicode line break", "clusters:\n  ci: {}\u2028a: 1\n", put("b"), "line 2: a Unicode line break is used" + in},
		{"UTF-16", asUTF16("clusters:\n  ci: {}\n"), put("b"), "line 1: the text is not UTF-8" + in},
		{"an explicit key in a block", "clusters:\n  b: {}\n  ? ci\n  : {}\n", remove("ci"), "line 3: the entry has an explicit mapping key, `?`" + out},
		{"an explicit key on its own line", "clusters:\n  ?\n    ci\n  : {}\n", remove("ci"), "line 3: the entry has an explicit mapping key, `?`" + out},
		{"an explicit key in braces", "clusters: {? ci: {}}\n", remove("ci"), "line 1: the entry has an explicit mapping key, `?`" + out},
		{"a key twice that stays", "clusters:\n  ci: {}\n  b: {x: 1,\n    x: 2}\n", remove("ci"), "line 4: the key x is there twice" + out},
		{"a key twice to remove", "clusters:\n  ci: {}\n  ci: {}\n", remove("ci"), "line 3: the key ci is there twice" + out},
		{"a second document", "clusters:\n  ci: {}\n---\nb: 1\n", remove("ci"), "line 4: there is a second document" + out},
	} {
		got, err := Apply([]byte(c.text), c.change)
		if err == nil || err.Error() != c.want || got != nil {
			t.Errorf("%s: %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}

// asUTF16 is text in little-endian UTF-16 after its byte order mark.
func asUTF16(text string) string {
	raw := []byte{0xff, 0xfe}
	for _, unit := range utf16.Encode([]rune(text)) {
		raw = binary.LittleEndian.AppendUint16(raw, unit)
	}
	return string(raw)
}

func TestAnExplicitKeyRefusesOnlyItsOwnRemoval(t *testing.T) {
	const text = "clusters:\n  ci: {}\n  ? b\n  : {}\n"
	apply(t, text, put("c"), "clusters:\n  ci: {}\n  ? b\n  : {}\n  c: { addresses: [] }\n")
	apply(t, text, remove("ci"), "clusters:\n  ? b\n  : {}\n")
	apply(t, "clusters:\n  ci: {}\n  ?\n    b\n  : {}\n", remove("ci"), "clusters:\n  ?\n    b\n  : {}\n")
}

func TestApplyPutsNoKeyThatIsThere(t *testing.T) {
	got, err := Apply([]byte("clusters:\n  ci: {}\n"), put("ci"))
	if err == nil || err.Error() != "ci is there already" || got != nil {
		t.Errorf("%q, %v", got, err)
	}
}

func TestMeansRefusesAnotherResult(t *testing.T) {
	const old = "a: 1\nclusters:\n  ci: {n: \"1\"}\n  b: {}\n"
	for name, text := range map[string]string{
		"swapped keys":          "a: 1\nclusters:\n  b: {}\n  ci: {n: \"1\"}\n",
		"a text become number":  "a: 1\nclusters:\n  ci: {n: 1}\n  b: {}\n",
		"a value changed":       "a: 2\nclusters:\n  ci: {n: \"1\"}\n  b: {}\n",
		"a key lost":            "clusters:\n  ci: {n: \"1\"}\n  b: {}\n",
		"a second document":     old + "---\nc: 1\n",
		"a text no longer read": old + "  [\n",
	} {
		if means([]byte(old), []byte(text), remove("staging")) {
			t.Errorf("%s is taken", name)
		}
	}
	if !means([]byte(old), []byte("a: 1\nclusters:\n  ci: {n: '1'}\n"), remove("b")) {
		t.Error("the asked result is refused")
	}
}

func TestTouchedOnlyRefusesAnotherEdit(t *testing.T) {
	const old = "clusters:\n  # kept\n  ci: {}\n  b: {}\n"
	cut := func(from, to string) splice {
		start := strings.Index(old, from)
		return splice{start: start, end: start + len(to), text: ""}
	}
	keep := []int{strings.Index(old, "# kept"), strings.Index(old, "ci:")}
	good := []splice{cut("  b:", "  b: {}\n")}
	if !touchedOnly([]byte(old), []byte("clusters:\n  # kept\n  ci: {}\n"), good, keep) {
		t.Error("the named range is refused")
	}
	for name, c := range map[string]struct {
		text  string
		edits []splice
	}{
		"a byte outside the ranges": {"clusters:\n  # kept\n  ci: []\n", good},
		"a lost comment":            {"clusters:\n  ci: {}\n  b: {}\n", []splice{cut("  # kept", "  # kept\n")}},
		"a lost key":                {"clusters:\n  # kept\n  b: {}\n", []splice{cut("  ci:", "  ci: {}\n")}},
	} {
		if touchedOnly([]byte(old), []byte(c.text), c.edits, keep) {
			t.Errorf("%s is taken", name)
		}
	}
}
