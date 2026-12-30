// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package yamledit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func write(t *testing.T, content string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "f.yaml")
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func appendItem(docs []*yaml.Node) (bool, error) {
	list, err := EnsureSeq(docs[0].Content[0], "items")
	if err != nil {
		return false, err
	}
	list.Content = append(list.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "new"})
	return true, nil
}

func TestEditKeepsCommentsAndWritesIndentTwo(t *testing.T) {
	path := write(t, "# top\nitems:\n    - a # first\n    - b\n", 0o644)
	if err := Edit(path, appendItem); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	want := "# top\nitems:\n  - a # first\n  - b\n  - new\n"
	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEditKeepsTheFilesMode(t *testing.T) {
	for _, mode := range []os.FileMode{0o600, 0o640, 0o664} {
		path := write(t, "items: []\n", mode)
		if err := Edit(path, appendItem); err != nil {
			t.Fatal(err)
		}
		info, _ := os.Stat(path)
		if info.Mode().Perm() != mode {
			t.Errorf("mode %v became %v", mode, info.Mode().Perm())
		}
	}
}

func TestEditWritesNothingWhenNothingChanged(t *testing.T) {
	path := write(t, "items:   [a]\n", 0o400)
	err := Edit(path, func([]*yaml.Node) (bool, error) { return false, nil })
	if err != nil {
		t.Fatalf("a read-only file that is not changed is an error: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "items:   [a]\n" {
		t.Errorf("file changed: %s", got)
	}
}

func TestEditWritesNothingWhenTheCallbackFails(t *testing.T) {
	path := write(t, "items: [a]\n", 0o644)
	err := Edit(path, func(docs []*yaml.Node) (bool, error) {
		docs[0].Content[0].Content = nil
		return true, os.ErrInvalid
	})
	if err != os.ErrInvalid {
		t.Fatalf("got %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "items: [a]\n" {
		t.Errorf("file changed: %s", got)
	}
}

func TestEditKeepsEveryDocumentOfAFile(t *testing.T) {
	path := write(t, "kind: A\n---\nkind: B\nitems:\n  - x\n", 0o644)
	err := Edit(path, func(docs []*yaml.Node) (bool, error) {
		if len(docs) != 2 {
			t.Fatalf("%d documents", len(docs))
		}
		return appendItem(docs[1:])
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if want := "kind: A\n---\nkind: B\nitems:\n  - x\n  - new\n"; string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEditPassesAnEmptyFileAsOneDocumentWithoutContent(t *testing.T) {
	path := write(t, "", 0o644)
	err := Edit(path, func(docs []*yaml.Node) (bool, error) {
		if len(docs) != 1 || len(docs[0].Content) != 0 {
			t.Errorf("got %d documents, the first with %d nodes", len(docs), len(docs[0].Content))
		}
		return false, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestEditNamesTheFileItCannotRead(t *testing.T) {
	path := write(t, "items: [a\n", 0o644)
	err := Edit(path, appendItem)
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("got %v", err)
	}
	if err := Edit(path+".missing", appendItem); !os.IsNotExist(err) {
		t.Errorf("a missing file: %v", err)
	}
}

func TestEnsureAddsWhatIsMissingAndRefusesAWrongKind(t *testing.T) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte("a: x\nm:\n  k: v\nl: [1]\n"), &doc); err != nil {
		t.Fatal(err)
	}
	root := doc.Content[0]
	if m, err := EnsureMap(root, "m"); err != nil || Scalar(m, "k") != "v" {
		t.Errorf("existing mapping: %v, %v", m, err)
	}
	if l, err := EnsureSeq(root, "l"); err != nil || len(l.Content) != 1 {
		t.Errorf("existing list: %v, %v", l, err)
	}
	if _, err := EnsureMap(root, "new"); err != nil || Get(root, "new") == nil {
		t.Errorf("new mapping: %v", err)
	}
	if _, err := EnsureSeq(root, "newer"); err != nil || Get(root, "newer").Kind != yaml.SequenceNode {
		t.Errorf("new list: %v", err)
	}
	if _, err := EnsureMap(root, "l"); err == nil || !strings.Contains(err.Error(), "l is not a mapping") {
		t.Errorf("list as mapping: %v", err)
	}
	if _, err := EnsureSeq(root, "a"); err == nil || !strings.Contains(err.Error(), "a is not a list") {
		t.Errorf("scalar as list: %v", err)
	}
}

func TestGetKeyAndScalarAnswerNilAndEmptyForWhatIsNotThere(t *testing.T) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte("a: x\nl: [1]\n"), &doc); err != nil {
		t.Fatal(err)
	}
	root := doc.Content[0]
	if Get(root, "a").Value != "x" || Key(root, "a").Value != "a" || Scalar(root, "a") != "x" {
		t.Error("a present key")
	}
	if Get(root, "b") != nil || Key(root, "b") != nil || Scalar(root, "b") != "" {
		t.Error("an absent key")
	}
	if Get(root.Content[3], "a") != nil || Get(nil, "a") != nil || Scalar(root, "l") != "" {
		t.Error("a node that is not a mapping")
	}
}

func TestEnsureRefusesANodeThatIsNotAMappingAndLeavesItAlone(t *testing.T) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte("s: text\nl: [1]\n"), &doc); err != nil {
		t.Fatal(err)
	}
	root := doc.Content[0]
	for _, n := range []*yaml.Node{Get(root, "s"), Get(root, "l"), nil} {
		if _, err := EnsureMap(n, "k"); err == nil {
			t.Errorf("EnsureMap on %v: no error", n)
		}
		if _, err := EnsureSeq(n, "k"); err == nil {
			t.Errorf("EnsureSeq on %v: no error", n)
		}
	}
	if got := Get(root, "l"); len(got.Content) != 1 || Get(root, "s").Value != "text" {
		t.Error("a refused call changed the node")
	}
}

func TestEndOfMappingTakesAnEmptyFlowValueOnlyWhenItClosesOnItsLine(t *testing.T) {
	end := func(src string) error {
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
			t.Fatal(err)
		}
		_, _, err := EndOfMapping([]byte(src), doc.Content[0])
		return err
	}
	for _, src := range []string{"a: 1\nb: {}\n", "a: 1\nb: []\n", "a: 1\nb: [ ]\n"} {
		if err := end(src); err != nil {
			t.Errorf("%q: %v", src, err)
		}
	}
	for _, src := range []string{"a: 1\nb: {\n}\n", "a: 1\nb: [\n]\n", "a: 1\nb: [\n\n  ]\n"} {
		if err := end(src); err == nil {
			t.Errorf("%q: accepted", src)
		}
	}
}

func TestEndOfMappingRefusesAValueThatGoesOnToTheNextLineAndEndsAtOneThatDoesNot(t *testing.T) {
	end := func(src string) (int, error) {
		var doc yaml.Node
		if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
			t.Fatal(err)
		}
		at, _, err := EndOfMapping([]byte(src), Get(doc.Content[0], "hardware"))
		return at, err
	}
	for _, value := range []string{"a\n    b", "\"a\n    b\"", "'a\n    b'", "|\n    a", "{tag:\n    v1}"} {
		src := "hardware:\n  model: " + value + "\nnext: 1\n"
		if at, err := end(src); err == nil {
			t.Errorf("%q: accepted, ending at %d", src, at)
		}
	}
	for _, value := range []string{"a # b", "\"a b\"", "'a: b'", "\"a\\nb\"", "&m a", "!!str 5", "~", "", "{tag: v1}", "[a, b] # c", "|"} {
		src := "hardware:\n  model: " + value + "\nnext: 1\n"
		at, err := end(src)
		if err != nil {
			t.Errorf("%q: %v", src, err)
		} else if want := strings.Index(src, "\nnext"); at != want {
			t.Errorf("%q: ends at %d, want %d", src, at, want)
		}
	}
}

func TestACRLFFileKeepsItsCommentsWithNoLineAdded(t *testing.T) {
	const text = "# one\n#\n# two\n\n# three\na: 1 # beside\n# four\n# five\nb: |\n  x\n  y\n"
	crlf := strings.ReplaceAll(text, "\n", "\r\n")

	path := filepath.Join(t.TempDir(), "a.yaml")
	if err := os.WriteFile(path, []byte(crlf), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Edit(path, func([]*yaml.Node) (bool, error) { return true, nil }); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != text {
		t.Errorf("Edit: %q, %v", got, err)
	}

	file, err := Parse([]byte(crlf))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := file.Bytes(); err != nil || string(got) != text {
		t.Errorf("Bytes: %q, %v", got, err)
	}
}

func TestEveryLineBreakOfYAMLStaysOne(t *testing.T) {
	for text, want := range map[string]string{
		"q: \"a\r\r\n  b\"":        "a\nb",
		"q: |\n  a\r\r\n  b\n":     "a\n\nb\n",
		"q: \"a\\r\\r\\n  b\"\r\n": "a\r\r\n  b",
	} {
		docs, err := Decode([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		if got := Scalar(docs[0].Content[0], "q"); got != want {
			t.Errorf("Decode of %q: %q, want %q", text, got, want)
		}
		file, err := Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := file.Docs()[0].Get("q").Text(); got != want {
			t.Errorf("Parse of %q: %q, want %q", text, got, want)
		}
	}
}
