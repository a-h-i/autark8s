// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// edits.go holds the catalogue of what an adopter changes, and picks from it by the seed.

package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// edit is one change of the adopter's, made the same way in a project of any version.
type edit struct {
	Kind string
	// File is the file the edit is in, relative to the project.
	File string
	// Anchor is a line the file has once, in every version; empty for a file of the adopter's own.
	Anchor string
	Place  place
	Text   string
	// Variation is a change in how a file is written, which an update may refuse.
	Variation bool
}

// place is where Text goes.
type place int

const (
	newFile place = iota
	beforeAnchor
	afterAnchor
	// afterItem is after the whole list item that starts with the anchor.
	afterItem
	instead
	atEnd
	// crlf, noLastNewline and removed change how the whole file is, and have no Text.
	crlf
	noLastNewline
	removed
)

func (e edit) String() string {
	if e.Anchor == "" {
		return fmt.Sprintf("%s: %s", e.Kind, e.File)
	}
	return fmt.Sprintf("%s: %s, at %q", e.Kind, e.File, strings.TrimSpace(e.Anchor))
}

// apply makes the edit in the project at root.
func (e edit) apply(root string) error {
	path := filepath.Join(root, e.File)
	if e.Place == newFile {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.WriteFile(path, []byte(e.Text), 0o644)
	}
	if e.Place == removed {
		return os.Remove(path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("%s: %w", e, err)
	}
	switch e.Place {
	case atEnd:
		return os.WriteFile(path, append(raw, e.Text...), 0o644)
	case crlf:
		return os.WriteFile(path, bytes.ReplaceAll(raw, []byte("\n"), []byte("\r\n")), 0o644)
	case noLastNewline:
		return os.WriteFile(path, bytes.TrimRight(raw, "\n"), 0o644)
	}
	lines := splitLines(string(raw))
	at := slices.Index(lines, e.Anchor)
	if at < 0 {
		return fmt.Errorf("%s: the line is not in the file", e)
	}
	from, to := at, at
	switch e.Place {
	case afterAnchor:
		from, to = at+1, at+1
	case afterItem:
		from = itemEnd(lines, at)
		to = from
	case instead:
		to = at + 1
	}
	return os.WriteFile(path, []byte(strings.Join(slices.Concat(lines[:from], splitLines(e.Text), lines[to:]), "")), 0o644)
}

// kept says whether the project at root still holds the edit, and the form a variation gave its file.
func (e edit) kept(root string) bool {
	raw, err := os.ReadFile(filepath.Join(root, e.File))
	if e.Place == removed {
		return os.IsNotExist(err)
	}
	if err != nil {
		return false
	}
	switch {
	case e.Place == crlf:
		return bytes.Count(raw, []byte("\n")) == bytes.Count(raw, []byte("\r\n"))
	case e.Variation && e.Place == atEnd:
		return bytes.Contains(raw, []byte(e.Text))
	}
	lines := map[string]bool{}
	for _, l := range splitLines(string(raw)) {
		lines[strings.TrimSpace(l)] = true
	}
	for _, l := range splitLines(e.Text) {
		if !lines[strings.TrimSpace(l)] {
			return false
		}
	}
	return true
}

// endedWrongly says whether an update that found a file without a last newline left more than one, or added one and changed nothing else.
func endedWrongly(before, after []byte) bool {
	if bytes.HasSuffix(before, []byte("\n")) {
		return false
	}
	return bytes.HasSuffix(after, []byte("\n\n")) || string(after) == string(before)+"\n"
}

// splitLines splits text after each newline.
func splitLines(text string) []string {
	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func indent(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }

// itemEnd is the index of the line after the list item that starts at line at.
func itemEnd(lines []string, at int) int {
	end := at + 1
	for end < len(lines) && (strings.TrimSpace(lines[end]) == "" || indent(lines[end]) > indent(lines[at])) {
		end++
	}
	for strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	return end
}

// shared is a file every version's untouched project has.
type shared struct {
	path string
	// versions are the file's lines in each version, the oldest first.
	versions [][]string
	// common are the lines that each version has exactly once.
	common map[string]bool
}

var (
	// derived is what the header of a file that a command writes says.
	derived = regexp.MustCompile(`(?i)do(n't| not) edit`)
	alert   = regexp.MustCompile(`^( *)- alert: (\w+)\n$`)
	// lasting is an alert's `for`.
	lasting = regexp.MustCompile(`^( +for: )\d+[mh]\n$`)
	// entries starts a kustomization's list of resources.
	entries   = regexp.MustCompile(`^resources:\n$`)
	commented = regexp.MustCompile(`^ *# \S`)
)

// sharedFiles reads the text files that every one of the untouched projects tracks and a person edits.
func sharedFiles(projects []string) ([]shared, error) {
	var out []shared
	err := filepath.WalkDir(projects[0], func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(projects[0], path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == ".mise" || d.Name() == ".terraform" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.Contains(name, ".sops.") || strings.Contains(name, "lock") {
			return nil
		}
		s := shared{path: name}
		for _, root := range projects {
			raw, err := os.ReadFile(filepath.Join(root, name))
			if err != nil || len(raw) == 0 {
				return nil
			}
			lines := splitLines(string(raw))
			if slices.ContainsFunc(lines[:min(3, len(lines))], derived.MatchString) {
				return nil
			}
			s.versions = append(s.versions, lines)
		}
		s.common = onceInEach(s.versions)
		out = append(out, s)
		return nil
	})
	return out, err
}

func onceInEach(versions [][]string) map[string]bool {
	seen := map[string]int{}
	for i, lines := range versions {
		count := map[string]int{}
		for _, l := range lines {
			count[l]++
		}
		for l, n := range count {
			if n == 1 && seen[l] == i && strings.TrimSpace(l) != "" {
				seen[l]++
			}
		}
	}
	common := map[string]bool{}
	for l, n := range seen {
		common[l] = n == len(versions)
	}
	return common
}

// settled says whether line i of the oldest version has the same line above it in every version.
func (s shared) settled(i int) bool {
	line := s.versions[0][i]
	if i == 0 || !s.common[line] || !s.common[s.versions[0][i-1]] {
		return false
	}
	for _, lines := range s.versions[1:] {
		if at := slices.Index(lines, line); at == 0 || lines[at-1] != s.versions[0][i-1] {
			return false
		}
	}
	return true
}

// spot is a line of a shared file.
type spot struct {
	file shared
	line string
}

// spots returns the lines of the files that want accepts.
func spots(files []shared, want func(s shared, i int) bool) []spot {
	var out []spot
	for _, f := range files {
		for i, line := range f.versions[0] {
			if f.common[line] && want(f, i) {
				out = append(out, spot{f, line})
			}
		}
	}
	return out
}

// besideAChange returns the alerts that a later version puts something right after.
func besideAChange(files []shared) []spot {
	return spots(files, func(s shared, i int) bool {
		if !alert.MatchString(s.versions[0][i]) {
			return false
		}
		after := map[string]bool{}
		for _, lines := range s.versions {
			next := ""
			if end := itemEnd(lines, slices.Index(lines, s.versions[0][i])); end < len(lines) {
				next = lines[end]
			}
			after[next] = true
		}
		return len(after) > 1
	})
}

// link is a web address in an alert.
var link = regexp.MustCompile(`https://[^\s"]+`)

// ownAlert is an alert of the adopter's: a copy of the one at the spot, renamed, with a link of their own.
func ownAlert(at spot, name string) edit {
	lines := at.file.versions[0]
	i := slices.Index(lines, at.line)
	item := slices.Clone(lines[i:itemEnd(lines, i)])
	item[0] = alert.ReplaceAllString(item[0], "${1}- alert: "+name+"\n")
	return edit{File: at.file.path, Anchor: at.line, Place: afterItem, Text: link.ReplaceAllString(strings.Join(item, ""), "https://example.com/"+name)}
}

// pick chooses the adopter's edits from the catalogue. The same seed and projects give the same edits.
func pick(seed uint64, projects []string) ([]edit, error) {
	files, err := sharedFiles(projects)
	if err != nil {
		return nil, err
	}
	r := rand.New(rand.NewPCG(seed, 0))
	word := func() string {
		b := make([]byte, 6)
		for i := range b {
			b[i] = byte('a' + r.IntN(26))
		}
		return string(b)
	}
	var out []edit
	used := map[string]bool{}
	// some makes n edits of the kind at spots no edit has yet.
	some := func(kind string, n int, from []spot, make func(spot) edit) error {
		if len(from) == 0 {
			return fmt.Errorf("no file has a place for the edit %q", kind)
		}
		for _, i := range r.Perm(len(from)) {
			key := from[i].file.path + "\n" + from[i].line
			if n == 0 {
				break
			}
			if used[key] {
				continue
			}
			used[key] = true
			e := make(from[i])
			e.Kind = kind
			out = append(out, e)
			n--
		}
		return nil
	}
	suffix := func(s shared, of ...string) bool { return slices.Contains(of, filepath.Ext(s.path)) }

	for _, at := range besideAChange(files) {
		used[at.file.path+"\n"+at.line] = true
		e := ownAlert(at, "Own"+word())
		e.Kind = "an alert beside one a release adds"
		out = append(out, e)
	}
	var failed error
	try := func(err error) {
		if failed == nil {
			failed = err
		}
	}
	try(some("an alert of their own", 1+r.IntN(2), spots(files, func(s shared, i int) bool { return alert.MatchString(s.versions[0][i]) }),
		func(at spot) edit { return ownAlert(at, "Own"+word()) }))
	try(some("another length of time for an alert", 1+r.IntN(2), spots(files, func(s shared, i int) bool { return s.settled(i) && lasting.MatchString(s.versions[0][i]) }),
		func(at spot) edit {
			return edit{File: at.file.path, Anchor: at.line, Place: instead, Text: lasting.ReplaceAllString(at.line, fmt.Sprintf("${1}%dm\n", 61+r.IntN(500)))}
		}))
	try(some("a comment of their own", 3+r.IntN(4), spots(files, func(s shared, i int) bool {
		return suffix(s, ".yaml", ".yml", ".toml", ".tf") && s.settled(i) && !inBlock(s.versions[0], i)
	}), func(at spot) edit {
		return edit{File: at.file.path, Anchor: at.line, Place: beforeAnchor, Text: strings.Repeat(" ", indent(at.line)) + "# Ours: " + word() + ".\n"}
	}))
	try(some("a starter's comment in their own words", 1+r.IntN(2), spots(files, func(s shared, i int) bool {
		return suffix(s, ".yaml", ".yml", ".toml", ".tf") && s.settled(i) && commented.MatchString(s.versions[0][i]) && !inBlock(s.versions[0], i)
	}), func(at spot) edit {
		return edit{File: at.file.path, Anchor: at.line, Place: instead, Text: strings.Repeat(" ", indent(at.line)) + "# Reworded: " + word() + ".\n"}
	}))
	try(some("a paragraph of their own", 1, spots(files, func(s shared, i int) bool {
		return suffix(s, ".md") && strings.HasPrefix(s.versions[0][i], "## ")
	}), func(at spot) edit {
		return edit{File: at.file.path, Anchor: at.line, Place: beforeAnchor, Text: "Ours: " + word() + ".\n\n"}
	}))
	try(some("a manifest of their own in a kustomization", 1+r.IntN(2), spots(files, func(s shared, i int) bool { return entries.MatchString(s.versions[0][i]) }),
		func(at spot) edit {
			name := "own-" + word() + ".yaml"
			out = append(out, edit{Kind: "a manifest of their own", File: filepath.Join(filepath.Dir(at.file.path), name),
				Text: "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: own-" + word() + "\n  namespace: default\ndata:\n  value: " + word() + "\n"})
			return edit{File: at.file.path, Anchor: at.line, Place: afterAnchor, Text: "  - " + name + "\n"}
		}))
	try(some("a task of their own", 1, spots(files, func(s shared, i int) bool { return strings.HasPrefix(s.versions[0][i], "[tasks.") }),
		func(at spot) edit {
			return edit{File: at.file.path, Place: atEnd, Text: "\n[tasks.own-" + word() + "]\nrun = \"echo " + word() + "\"\n"}
		}))
	for range 1 + r.IntN(3) {
		out = append(out, edit{Kind: "a file of their own", File: filepath.Join("own", word(), word()+".md"), Text: "# Notes\n\n" + word() + "\n"})
	}
	varied, err := variations(r, word, files, out)
	try(err)
	out = append(out, varied...)
	return out, failed
}

// inBlock says whether line i is inside a block of text, where a comment would be data.
func inBlock(lines []string, i int) bool {
	before := strings.Join(lines[:i], "")
	if (strings.Count(before, `"""`)+strings.Count(before, "'''"))%2 == 1 {
		return true
	}
	parent := indent(lines[i])
	for _, l := range slices.Backward(lines[:i]) {
		if strings.TrimSpace(l) == "" || indent(l) >= parent {
			continue
		}
		if opensBlock.MatchString(l) {
			return true
		}
		parent = indent(l)
	}
	return false
}

// opensBlock is a YAML line whose value is the block of text below it.
var opensBlock = regexp.MustCompile(`[:-] [|>][+-]?\n$`)
