// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package yamledit

import (
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"

	"gopkg.in/yaml.v3"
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

func TestUntouchedRefusesAByteChangedOutsideTheRanges(t *testing.T) {
	const old = "a: 1\nb: 2\n"
	edits := []splice{{start: 5, end: 10}}
	if !untouched([]byte(old), []byte("a: 1\n"), edits) {
		t.Error("the named range is refused")
	}
	for name, edited := range map[string]string{"changed": "a: 9\n", "cut short": "a: 1", "added to": "a: 1\nc\n"} {
		if untouched([]byte(old), []byte(edited), edits) {
			t.Errorf("%s is taken", name)
		}
	}
}

func TestCutsOnlyWhatGoes(t *testing.T) {
	const block = "clusters:\n  a: {}\n  # detached\n\n  # above\n  b: {} # beside\n  c: {}\n"
	const braces = "clusters: {\n  a: {}, b: {} # shared\n  # detached\n\n  , c: {}\n} # map\n"
	for _, c := range []struct {
		name, text, remove, from, to string
		ok                           bool
	}{
		{"its comments and line", block, "b", "  # above", "  c:", true},
		{"a blank line", block, "b", "\n  # above", "  c:", false},
		{"a detached comment", block, "b", "  # detached", "  # above", false},
		{"a key that stays", block, "b", "  # above", "{}\n", false},
		{"its bytes", braces, "b", "b: {}", " # shared", true},
		{"a comment it shares", braces, "b", "b: {}", "\n  # detached", false},
		{"a comma apart", braces, "c", ", c", " c:", true},
		{"a comment before its comma", braces, "c", "  # detached", ", c", false},
		{"the comment after the closing brace", braces, "c", " # map", "\n", false},
	} {
		d, err := read([]byte(c.text))
		if err != nil {
			t.Fatal(err)
		}
		m := Get(d.root, "clusters")
		start := strings.Index(c.text, c.from)
		edits := []splice{{start: start, end: start + strings.Index(c.text[start:], c.to)}}
		if c.name == "a key that stays" || c.name == "the comment after the closing brace" {
			edits[0].end = len(c.text) - 1
		}
		if d.cutsOnlyWhatGoes(m, map[*yaml.Node]bool{Key(m, c.remove): true}, edits) != c.ok {
			t.Errorf("%s: cutting %q, want taken %v", c.name, c.text[edits[0].start:edits[0].end], c.ok)
		}
	}
}

func TestApplyCutsNothingBetweenAnEntryAndItsComma(t *testing.T) {
	const first = "clusters: {\n  ci: {addresses: []}\n    # detached\n\n    , prod: {addresses: []}\n} # map\n"
	apply(t, first, remove("ci"), "clusters: {\n    # detached\n\n    prod: {addresses: []}\n} # map\n")
	apply(t, first, remove("ci", "prod"), "clusters: {\n    # detached\n\n} # map\n")
	const shared = "clusters: &group {\n\n  prod: {addresses: []}, # beside\n  ci: {addresses: []}} # map\n"
	apply(t, shared, remove("ci"), "clusters: &group {\n\n  prod: {addresses: []}, # beside\n  } # map\n")
	apply(t, "clusters: {\n  a: {}\n  , b: {}, c: {}}\n", remove("b"), "clusters: {\n  a: {}\n  , c: {}}\n")
}

func TestApplyFindsABraceOutsideComments(t *testing.T) {
	apply(t, "clusters: &g # {\n  {}\n", put("b"), "clusters: &g # {\n  b: { addresses: [] }\n")
	apply(t, "clusters: &g # {\n  {ci: {}}\n", remove("ci"), "clusters: &g # {\n  {}\n")
}

func TestApplyKeepsBlankLinesInsideBraces(t *testing.T) {
	const both = "clusters: &group {\n\n  ci: {addresses: []},\tprod: {addresses: []}\n} # map\n"
	apply(t, both, remove("ci", "prod"), "clusters: &group {\n\n} # map\n")
	apply(t, "clusters: {\n\n}\n", put("b"), "clusters: {\n\n  b: { addresses: [] }\n}\n")
	apply(t, "clusters:\n  b: {}\n\n  ci: {}", remove("ci"), "clusters:\n  b: {}\n\n")
}

func TestApplyTakesTheCommentAboveAnEntryThatSharesItsLine(t *testing.T) {
	const text = "clusters: &group {\n  # above\n  ci: {addresses: []},\tprod: {addresses: []}\n} # map\n"
	apply(t, text, remove("ci"), "clusters: &group {\n  prod: {addresses: []}\n} # map\n")
}

// A comment beside an entry on the line of the map's own key goes with the entry.
func TestApplyTakesTheCommentBesideAnEntryOnTheMapsLine(t *testing.T) {
	const text = "clusters: &group {ci: {}, # beside\n  prod: {}\n} # map\n"
	apply(t, text, remove("ci"), "clusters: &group {\n  prod: {}\n} # map\n")
	apply(t, text, remove("ci", "prod"), "clusters: &group {} # map\n")
}

// A comment beside the last entry stays beside it, not beside the one put after it.
func TestApplyPutsBelowTheCommentBesideTheLastEntry(t *testing.T) {
	apply(t, "clusters: {a: {},\n  b: {} # beside b\n}\n", put("c"), "clusters: {a: {},\n  b: {}, # beside b\n  c: { addresses: [] }\n}\n")
	apply(t, "clusters: {a: {} # beside a\n}\n", put("c"), "clusters: {a: {}, # beside a\n  c: { addresses: [] }\n}\n")
	apply(t, "clusters: {\n  a: {}\n  , b: {} # beside b\n}\n", put("c"),
		"clusters: {\n  a: {}\n  , b: {}, # beside b\n  c: { addresses: [] }\n}\n")
}

// The end of a removed entry is where its value ends, at whatever indent that is written.
func TestApplyTakesAnEntryToTheEndOfItsValue(t *testing.T) {
	apply(t, "clusters:\n  a: 'q\n    # r'\n  b: {}\n", remove("a"), "clusters:\n  b: {}\n")
	apply(t, "clusters:\n  a: {n: b\n c}\n  b: {}\n", remove("a"), "clusters:\n  b: {}\n")
}

// The put entry would fall inside the text that the last one keeps to the end of the file.
func TestApplyRefusesAnEditThatChangesAValue(t *testing.T) {
	got, err := Apply([]byte("clusters:\n  a: |+\n    t\n\nv: 1\n"), put("b"))
	const want = "line 2: the edit would change more than was asked; add `b: { addresses: [] }` under clusters by hand"
	if err == nil || err.Error() != want || got != nil {
		t.Errorf("%q, %v", got, err)
	}
}

// Cuts that the editor should never make, given to the path that every edit of Apply takes.
func TestAWrongCutNeverReachesTheCaller(t *testing.T) {
	const text = "clusters:\n  a: {}\n  # detached\n\n  b: {}\n  c: {}\n"
	d, err := read([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	m := Get(d.root, "clusters")
	removed := map[*yaml.Node]bool{Key(m, "b"): true}
	cut := func(from, to, with string) []splice {
		start := strings.Index(text, from)
		return []splice{{start: start, end: strings.Index(text, to), text: with}}
	}
	check := func(edits []splice, out []byte) ([]byte, bool) {
		return d.checked([]byte(text), out, remove("b"), m, removed, edits)
	}
	good := cut("  b:", "  c:", "")
	got, ok := check(good, spliced(d.body, good))
	if !ok || string(got) != "clusters:\n  a: {}\n  # detached\n\n  c: {}\n" {
		t.Errorf("the entry's own lines: %q, %v", got, ok)
	}
	for name, edits := range map[string][]splice{
		"a detached comment too": cut("  # detached", "  c:", ""),
		"the blank line too":     cut("\n  b:", "  c:", ""),
		"another value left":     cut("  b:", "  c:", "  d: {}\n"),
		"nothing cut":            nil,
	} {
		if got, ok := check(edits, spliced(d.body, edits)); ok {
			t.Errorf("%s is taken: %q", name, got)
		}
	}
	corrupted := "clusters:\n  a: {}\n  # corrupted\n\n  c: {}\n"
	if got, ok := check(good, []byte(corrupted)); ok {
		t.Errorf("a byte changed outside the cut is taken: %q", got)
	}
}

func TestEditsOutOfTheTextOrAcrossEachOtherAreRefused(t *testing.T) {
	for name, edits := range map[string][]splice{
		"past the end":   {{start: 5, end: 11}},
		"ends before":    {{start: 5, end: 4}},
		"cross each":     {{start: 2, end: 6}, {start: 5, end: 8}},
		"starts below 0": {{start: -1, end: 2}},
	} {
		if ordered(edits, 10) {
			t.Errorf("%s is taken", name)
		}
	}
}

func TestApplyPutsBesideAnExplicitFirstKey(t *testing.T) {
	const text = "clusters: # map\n  ? ci\n  : {addresses: []}\n"
	apply(t, text, put("b"), text+"  b: { addresses: [] }\n")
}

func TestApplyKeepsATrailingComma(t *testing.T) {
	apply(t, "clusters: {a: {},}\n", put("b"), "clusters: {a: {}, b: { addresses: [] },}\n")
	apply(t, "clusters: {a: {}, b: {},}\n", remove("b"), "clusters: {a: {}, }\n")
}
