// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// variations.go writes some of an adopter's files another way.

package main

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	// doubleQuoted is a YAML or TOML line whose value is in double quotes, with nothing in it to escape.
	doubleQuoted = regexp.MustCompile(`^( *(?:- )?[\w./-]+(?:: | = ))"([^"'\\]*)"\n$`)
	// plainWord is a YAML line whose value is a word without quotes.
	plainWord = regexp.MustCompile(`^( *(?:- )?[\w./-]+: )([a-zA-Z][\w./-]*)\n$`)
	// notString is a plain YAML word that quotes would turn into another value.
	notString = regexp.MustCompile(`(?i)^(true|false|null|yes|no|on|off|y|n)$`)
)

// restored is the one file an update writes again when it is gone, and says it did with its name and wroteAnew.
// A file with CRLF line ends that it rewrites gets LF, and it says so with the file's name and wroteLF.
const (
	restored  = "ansible/requirements.yml"
	wroteAnew = " was missing: wrote it anew from the starter"
	wroteLF   = " with LF line ends: it had CRLF"
)

// requoted is the line with its value quoted another way, what is before the value, the value, and whether it has such a value.
func requoted(path, line string) (text, prefix, value string, ok bool) {
	yaml := filepath.Ext(path) != ".toml"
	if m := doubleQuoted.FindStringSubmatch(line); m != nil {
		return m[1] + "'" + m[2] + "'\n", m[1], m[2], true
	}
	if m := plainWord.FindStringSubmatch(line); yaml && m != nil && !notString.MatchString(m[2]) {
		return m[1] + `"` + m[2] + "\"\n", m[1], m[2], true
	}
	return "", "", "", false
}

// variations picks one change of each way, each in a file of its own that the releases do not all ship alike.
func variations(r *rand.Rand, word func() string, files []shared, edits []edit) ([]edit, error) {
	var rewritten []shared
	for _, f := range files {
		// A certificate differs between any two projects, and no one writes it.
		if filepath.Ext(f.path) != ".crt" && slices.ContainsFunc(f.versions[1:], func(lines []string) bool { return !slices.Equal(lines, f.versions[0]) }) {
			rewritten = append(rewritten, f)
		}
	}
	edited := map[string]bool{}
	for _, e := range edits {
		edited[e.File] = true
	}
	suffix := func(f shared, of ...string) bool { return slices.Contains(of, filepath.Ext(f.path)) }
	whole := func(p place) func(shared) (edit, bool) {
		return func(shared) (edit, bool) { return edit{Place: p}, true }
	}
	ways := []struct {
		kind string
		in   func(shared) (edit, bool)
	}{
		// A manual step's script matches lines of tofu/ as they are, which an adopter who follows the runbook does not.
		{"CRLF line ends", func(f shared) (edit, bool) { return edit{Place: crlf}, !strings.HasPrefix(f.path, "tofu/") }},
		{"no last newline", whole(noLastNewline)},
		// Only a manifest takes another document: a kustomization or a settings file with two is not one.
		{"a second document", func(f shared) (edit, bool) {
			text := "---\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: own-" + word() + "\n"
			return edit{Place: atEnd, Text: text}, suffix(f, ".yaml", ".yml") && strings.HasPrefix(f.path, "kubernetes/") && filepath.Base(f.path) != "kustomization.yaml"
		}},
		{"other quotes", func(f shared) (edit, bool) {
			if !suffix(f, ".yaml", ".yml", ".toml") {
				return edit{}, false
			}
			for _, i := range r.Perm(len(f.versions[0])) {
				line := f.versions[0][i]
				text, prefix, value, ok := requoted(f.path, line)
				if !ok || !f.common[line] || inBlock(f.versions[0], i) || changed(edits, f.path, line) {
					continue
				}
				if data, found := valueLine(f.path, f.versions[0], i, prefix, value); found {
					return edit{Anchor: line, Place: instead, Text: text, Value: data}, true
				}
			}
			return edit{}, false
		}},
	}
	var out []edit
	used := map[string]bool{}
	// An adopter who wrote in the file keeps it.
	if !edited[restored] && slices.ContainsFunc(rewritten, func(f shared) bool { return f.path == restored }) {
		out, used[restored] = append(out, edit{Kind: "a missing file", File: restored, Place: removed, Variation: true}), true
	}
	for _, way := range ways {
		found := false
		for _, i := range r.Perm(len(rewritten)) {
			f := rewritten[i]
			if used[f.path] {
				continue
			}
			e, ok := way.in(f)
			if !ok {
				continue
			}
			e.Kind, e.File, e.Variation = way.kind, f.path, true
			out, used[f.path], found = append(out, e), true, true
			break
		}
		if !found {
			return out, fmt.Errorf("no file takes the variation %q", way.kind)
		}
	}
	return out, nil
}

// changed says whether one of the edits puts another line where line is.
func changed(edits []edit, path, line string) bool {
	return slices.ContainsFunc(edits, func(e edit) bool { return e.File == path && e.Anchor == line && e.Place == instead })
}
