// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// variations.go writes some of an adopter's files another way, and takes an update that will not have one.

package main

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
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
	// needed is a file a project cannot run without; without .gitignore the journey's own commits take in the tools' files.
	needed = regexp.MustCompile(`^(kubernetes|tofu|topology)/|^(mise\.toml|autark8s\.yaml|\.gitignore)$`)
	// notString is a plain YAML word that quotes would turn into another value.
	notString = regexp.MustCompile(`(?i)^(true|false|null|yes|no|on|off|y|n)$`)
)

// requoted is the line with its value quoted another way, and whether it has such a value.
func requoted(path, line string) (string, bool) {
	yaml := filepath.Ext(path) != ".toml"
	if m := doubleQuoted.FindStringSubmatch(line); m != nil {
		return m[1] + "'" + m[2] + "'\n", true
	}
	if m := plainWord.FindStringSubmatch(line); yaml && m != nil && !notString.MatchString(m[2]) {
		return m[1] + `"` + m[2] + "\"\n", true
	}
	return "", false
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
				if text, ok := requoted(f.path, line); ok && f.common[line] && !inBlock(f.versions[0], i) && !changed(edits, f.path, line) {
					return edit{Anchor: line, Place: instead, Text: text}, true
				}
			}
			return edit{}, false
		}},
		{"a missing file", func(f shared) (edit, bool) {
			return edit{Place: removed}, !edited[f.path] && !needed.MatchString(f.path)
		}},
	}
	var out []edit
	used := map[string]bool{}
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

// undo writes the file as it was before the variation, in the project at root.
func (e edit) undo(m *machine, root string) error {
	path := filepath.Join(root, e.File)
	if e.Place == removed {
		out, err := m.run(root, "", "git", "log", "-1", "--format=%H", "--diff-filter=D", "--", e.File)
		if err != nil {
			return failure(out, err)
		}
		if said, err := m.run(root, "", "git", "checkout", strings.TrimSpace(out)+"~1", "--", e.File); err != nil {
			return failure(said, err)
		}
		return nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(raw)
	switch e.Place {
	case crlf:
		text = strings.ReplaceAll(text, "\r\n", "\n")
	case noLastNewline:
		text = strings.TrimRight(text, "\n") + "\n"
	case atEnd:
		text = strings.Replace(text, e.Text, "", 1)
	case instead:
		text = strings.Replace(text, e.Text, e.Anchor, 1)
	}
	return os.WriteFile(path, []byte(text), 0o644)
}

// state is where the project's git is, which a refused or aborted update leaves as it was.
func state(m *machine, root string) (string, error) {
	var out strings.Builder
	for _, args := range [][]string{{"symbolic-ref", "HEAD"}, {"rev-parse", "HEAD"}, {"for-each-ref"}, {"status", "--porcelain", "--untracked-files=all"}} {
		said, err := m.run(root, "", "git", args...)
		if err != nil {
			return "", failure(said, err)
		}
		out.WriteString(said)
	}
	return out.String(), nil
}

// stopped says whether an update of the project at root waits to be continued or aborted.
func stopped(root string) bool {
	_, err := os.Stat(filepath.Join(root, ".git", "autark8s-update"))
	return !os.IsNotExist(err)
}

// attempt runs the leg's update, and runs it again without a variation that it refused or stopped for and named, leaving no trace.
func (w *way) attempt(m *machine, l leg) ([]string, string, error) {
	for {
		before, err := state(m, w.root)
		if err != nil {
			return nil, "", err
		}
		conflicts, out, failed := l.goThere()
		if failed == nil {
			return conflicts, out, nil
		}
		var named []edit
		w.edits = slices.DeleteFunc(w.edits, func(e edit) bool {
			is := e.Variation && strings.Contains(failed.Error(), e.File)
			if is {
				named = append(named, e)
			}
			return is
		})
		if len(named) == 0 {
			return conflicts, out, failed
		}
		how := "refused"
		if stopped(w.root) {
			how = "stopped, and was aborted"
			if said, err := l.abort(); err != nil {
				return nil, out, errors.Join(failed, fmt.Errorf("the abort failed: %w", failure(said, err)))
			}
		}
		after, err := state(m, w.root)
		if err != nil {
			return nil, out, err
		}
		if after != before || stopped(w.root) {
			return nil, out, errors.Join(failed, fmt.Errorf("the update %s, and the project is not as it was:\n%s\nit was:\n%s", how, after, before))
		}
		for _, e := range named {
			fmt.Printf("%s: the update to %s %s with the project as it was, for %s:\n%v\n", w.name, l.tag, how, e, failed)
			if err := e.undo(m, w.root); err != nil {
				return nil, out, err
			}
		}
		if err := m.commit(w.root, "The adopter's file written as before"); err != nil {
			return nil, out, err
		}
	}
}
