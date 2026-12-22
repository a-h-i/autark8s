// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// embedded_tools.go writes the CLI's file of tool pins into a project and makes the project's mise.toml include it.

package update

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"

	"github.com/a-h-i/autark8s/cli/internal/project"
)

var includePath = []string{"include"}

// useEmbeddedTools writes the pins file and includes it from mise.toml, in place of what older releases wrote there.
// It returns the files it changed, and tells the person which of the release's tools mise.toml pins itself.
func useEmbeddedTools(env Env, owned []string) ([]string, error) {
	pins, err := project.Pins()
	if err != nil {
		return nil, err
	}
	var changed []string
	if err := writePins(env.Root, pins, owned); err != nil {
		return nil, err
	} else if dirty, err := gitFiles(env.Root, "status", "--porcelain", "--untracked-files=all", "--", project.PinsPath); err != nil {
		return nil, err
	} else if len(dirty) > 0 {
		changed = append(changed, project.PinsPath)
	}
	path := filepath.Join(env.Root, miseFile)
	doc, err := os.ReadFile(path)
	if err != nil {
		return changed, err
	}
	out, err := includePins(doc)
	if err != nil {
		return changed, fmt.Errorf("%s: %w", miseFile, err)
	}
	if !bytes.Equal(out, doc) {
		changed = append(changed, miseFile)
		if err := os.WriteFile(path, out, 0o644); err != nil {
			return changed, err
		}
	}
	return changed, reportOwnPins(env, out, pins)
}

// writePins writes the pins file over a tracked one or one of this update, listed in owned. Git must not ignore it:
// a clone without it can't install the tools.
func writePins(root string, pins []byte, owned []string) error {
	old, err := readLockFile(root, project.PinsPath)
	if err != nil {
		return err
	}
	if err := checkOutput(root, project.PinsPath, old != nil, owned); err != nil {
		return err
	}
	path := filepath.Join(root, project.PinsPath)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, pins, 0o644)
}

// includePins returns mise.toml with the pins file included and without the platform's include and the tools archive.
func includePins(doc []byte) ([]byte, error) {
	legacy, err := replaceReleaseInclude(doc)
	if err != nil {
		return nil, err
	}
	out, err := removeRetired(legacy)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(legacy, doc) {
		// The starter of an older release pinned Prettier here, which the pins file now does.
		if out, err = removeEntries(out, starterPrettier); err != nil {
			return nil, err
		}
	}
	if out, err = addInclude(out); err != nil {
		return nil, err
	}
	var config struct{ Include []string }
	if err := toml.Unmarshal(out, &config); err != nil {
		return nil, err
	}
	if !slices.Contains(config.Include, project.PinsPath) {
		return nil, fmt.Errorf("could not include %s", project.PinsPath)
	}
	return out, nil
}

func starterPrettier(path []string, value *unstable.Node) bool {
	return slices.Equal(path, []string{"tools", "prettier"}) && value != nil && value.Kind == unstable.String
}

// replaceReleaseInclude puts the pins file where the first include of a release's tool list is, when the file isn't included yet.
func replaceReleaseInclude(doc []byte) ([]byte, error) {
	strs, err := tomlStrings(doc)
	if err != nil {
		return nil, err
	}
	at := -1
	for i, s := range strs {
		if !slices.Equal(s.path, includePath) {
			continue
		}
		if s.value == project.PinsPath {
			return doc, nil
		}
		if at < 0 && isReleaseInclude(s.value) {
			at = i
		}
	}
	if at < 0 {
		return doc, nil
	}
	return slices.Concat(doc[:strs[at].start], []byte(project.PinsPath), doc[strs[at].end:]), nil
}

// addInclude returns doc with the pins file in its include, first, when it isn't there.
func addInclude(doc []byte) ([]byte, error) {
	var parser unstable.Parser
	parser.Reset(doc)
	root, table := -1, false // the end of the last key above the first table
	for parser.NextExpression() {
		n := parser.Expression()
		if n.Kind != unstable.KeyValue {
			table = true
			continue
		}
		if table {
			continue
		}
		root = lineEnd(doc, int(n.Raw.Offset+n.Raw.Length))
		if !slices.Equal(keyPath(n), includePath) {
			continue
		}
		list := n.Value()
		if list.Kind != unstable.Array {
			return nil, errors.New("include is not a list: write it as include = [...]")
		}
		first := list.Children()
		if !first.Next() {
			return nil, errors.New("include is an empty list: remove it")
		}
		if included(list) {
			return doc, nil
		}
		open := int(n.Raw.Offset) + bytes.IndexByte(doc[n.Raw.Offset:], '[') + 1
		return slices.Concat(doc[:open], fmt.Appendf(nil, "%q, ", project.PinsPath), doc[open:]), nil
	}
	if err := parser.Error(); err != nil {
		return nil, err
	}
	line := fmt.Sprintf("include = [%q]", project.PinsPath)
	if root < 0 {
		return slices.Concat([]byte(line+"\n\n"), doc), nil
	}
	return slices.Concat(doc[:root], []byte("\n"+line), doc[root:]), nil
}

func included(list *unstable.Node) bool {
	for it := list.Children(); it.Next(); {
		if v := it.Node(); v.Kind == unstable.String && string(v.Data) == project.PinsPath {
			return true
		}
	}
	return false
}

// reportOwnPins names the release's tools that mise.toml pins itself: mise runs the project's pin, not the release's.
func reportOwnPins(env Env, doc, pins []byte) error {
	var mine, release struct{ Tools map[string]any }
	if err := toml.Unmarshal(doc, &mine); err != nil {
		return err
	}
	if err := toml.Unmarshal(pins, &release); err != nil {
		return err
	}
	var own []string
	for tool := range mine.Tools {
		if _, managed := release.Tools[tool]; managed {
			own = append(own, tool)
		}
	}
	if len(own) == 0 {
		return nil
	}
	sort.Strings(own)
	fmt.Fprintf(env.Out, "%s pins %s itself: the project runs that, not the pin of %s in %s\n", miseFile, strings.Join(own, ", "), env.Version, project.PinsPath)
	return nil
}
