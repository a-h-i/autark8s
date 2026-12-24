// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// compare.go finds every difference between an updated project and a new one.

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"gopkg.in/yaml.v3"
)

// side is one of the two projects a comparison reads.
type side struct {
	Root string
	// Release is the version the project pins, which stands for the same place in the other.
	Release string
	// Open decrypts a secret file and returns its content.
	Open func(root, file string) ([]byte, error)
}

// random is what differs between any two projects of one version.
var random = []struct {
	pattern *regexp.Regexp
	name    string
}{
	{regexp.MustCompile(`age1[0-9a-z]{58,}`), "<age recipient>"},
	{regexp.MustCompile(`(?s)-----BEGIN CERTIFICATE-----.*?-----END CERTIFICATE-----`), "<certificate>"},
	{regexp.MustCompile(`(?m)^exclude-newer = "[^"]*"$`), `exclude-newer = "<time>"`},
	{regexp.MustCompile(`(path = "\.mise/locks/[^"]*", digest = )"sha256:[0-9a-f]{64}"`), `$1"<digest>"`},
}

// compare returns a line for each difference, starting with the file's name.
func compare(updated, fresh side) ([]string, error) {
	a, err := tracked(updated.Root)
	if err != nil {
		return nil, err
	}
	b, err := tracked(fresh.Root)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range a {
		if !slices.Contains(b, f) {
			out = append(out, f+": only the updated project has it")
		}
	}
	for _, f := range b {
		if !slices.Contains(a, f) {
			out = append(out, f+": only the new project has it")
			continue
		}
		was, err := updated.read(f)
		if err != nil {
			return nil, err
		}
		is, err := fresh.read(f)
		if err != nil {
			return nil, err
		}
		for _, l := range without(was, is) {
			out = append(out, fmt.Sprintf("%s: only updated: %s", f, l))
		}
		for _, l := range without(is, was) {
			out = append(out, fmt.Sprintf("%s: only new: %s", f, l))
		}
		if slices.Equal(was, is) || len(without(was, is))+len(without(is, was)) > 0 {
			continue
		}
		out = append(out, f+": the same lines in another order")
	}
	return out, nil
}

// tracked lists the files git tracks at root.
func tracked(root string) ([]string, error) {
	raw, err := exec.Command("git", "-C", root, "ls-files", "-z").Output()
	if err != nil {
		return nil, fmt.Errorf("list the files of %s: %w", root, err)
	}
	return strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00"), nil
}

// read returns what the file says, a line for each thing: YAML and TOML as data with the comments after it, any other file as it is.
func (s side) read(file string) ([]string, error) {
	path := filepath.Join(s.Root, file)
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	secret := strings.Contains(filepath.Base(file), ".sops.") && filepath.Base(file) != ".sops.yaml"
	if secret {
		if raw, err = s.Open(s.Root, file); err != nil {
			return nil, fmt.Errorf("%s does not decrypt: %w", path, err)
		}
	}
	text := string(raw)
	for _, r := range random {
		text = r.pattern.ReplaceAllString(text, r.name)
	}
	if !strings.Contains(file, "lock") {
		text = s.withoutRelease(text)
	}
	var out []string
	switch filepath.Ext(file) {
	case ".yaml", ".yml":
		out, err = yamlLines(text)
	case ".toml":
		var doc map[string]any
		if err = toml.Unmarshal([]byte(text), &doc); err == nil {
			out = flatten("", doc)
		}
		out = append(out, comments(text)...)
	default:
		out = strings.Split(text, "\n")
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if secret {
		for i, l := range out {
			out[i], _, _ = strings.Cut(l, " = ")
		}
	}
	return append(out, fmt.Sprintf("executable: %t", info.Mode()&0o111 != 0)), nil
}

// withoutRelease puts a placeholder where the project names its own release.
func (s side) withoutRelease(text string) string {
	bare := regexp.QuoteMeta(strings.TrimPrefix(s.Release, "v"))
	text = regexp.MustCompile(`(^|[^\w.-])v`+bare+`($|[^\w.-])`).ReplaceAllString(text, "${1}<release>${2}")
	return regexp.MustCompile(`(autark8s-[a-z]+)-`+bare+`\.tar\.gz`).ReplaceAllString(text, "$1-<release>.tar.gz")
}

func yamlLines(text string) ([]string, error) {
	var out []string
	dec := yaml.NewDecoder(bytes.NewBufferString(text))
	for i := 0; ; i++ {
		var doc any
		err := dec.Decode(&doc)
		if err != nil && err.Error() == "EOF" {
			return append(out, comments(text)...), nil
		}
		if err != nil {
			return nil, err
		}
		out = append(out, flatten(fmt.Sprintf("document %d", i), doc)...)
	}
}

var commentLine = regexp.MustCompile(`^\s*#.*$|\s#\s.*$`)

// comments returns the text's comments, sorted.
func comments(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if c := strings.TrimSpace(commentLine.FindString(l)); c != "" {
			out = append(out, "comment "+c)
		}
	}
	slices.Sort(out)
	return out
}

// flatten returns a line for each value below path, sorted: a map's keys and the lists order means nothing in.
func flatten(path string, value any) []string {
	var out []string
	switch v := value.(type) {
	case map[string]any:
		if len(v) == 0 {
			return []string{path + " = {}"}
		}
		for key, item := range v {
			out = append(out, flatten(path+"."+key, item)...)
		}
		slices.Sort(out)
	case []any:
		if len(v) == 0 {
			return []string{path + " = []"}
		}
		for i, item := range v {
			name := fmt.Sprint(i)
			if m, ok := item.(map[string]any); ok && m["alert"] != nil {
				name = fmt.Sprint(m["alert"])
			} else if ok && m["record"] != nil {
				name = fmt.Sprint(m["record"])
			} else if text, ok := item.(string); ok && (strings.HasSuffix(path, ".resources") || strings.HasSuffix(path, ".components")) {
				name = text
			}
			out = append(out, flatten(path+"["+name+"]", item)...)
		}
	default:
		out = []string{fmt.Sprintf("%s = %v", path, v)}
	}
	return out
}

// without returns the lines of a that b does not have as often.
func without(a, b []string) []string {
	count := map[string]int{}
	for _, l := range b {
		count[l]++
	}
	var out []string
	for _, l := range a {
		if count[l]--; count[l] < 0 {
			out = append(out, l)
		}
	}
	return out
}
