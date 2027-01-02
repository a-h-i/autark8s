// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// collections.go finds what to change in a project's ansible/requirements.yml, and in the task that installs it, so
// that it takes the starter's collections from GitHub.

package update

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

const (
	// inventoryFiltering is what community.general depends on. Its repository is named without the _v1.
	inventoryFiltering = "community.library_inventory_filtering_v1"

	// galaxyInstall is the ansible-deps command of a project that takes its collections from Galaxy, and listInstall that of one
	// that takes them from their repositories.
	galaxyInstall = "ansible-galaxy collection install -r ansible/requirements.yml -p ansible/collections"
	listInstall   = "ansible-galaxy collection install --no-deps -r ansible/requirements.yml -p ansible/collections"
	// starterInstall is listInstall, with the folder it installs into as the collections path, which ansible-galaxy warns about otherwise.
	starterInstall = "ANSIBLE_COLLECTIONS_PATH=${ANSIBLE_COLLECTIONS_PATH:-ansible/collections} " + listInstall
)

var (
	commitID = regexp.MustCompile(`^[0-9a-f]{40}$`)
	// versionComment matches what follows a commit on its line when that is a comment that starts with a version.
	versionComment = regexp.MustCompile(`^["']?[ \t]+#[ \t]*v?(\d+\.\d+\.\d+)(?:[\s,;]|$)`)
	// galaxyName matches a collection's name on Galaxy, which unlike a URL can hold no credentials.
	galaxyName = regexp.MustCompile(`^\w+\.\w+$`)
	// installArguments matches a command that installs collections, up to the end of its arguments.
	installArguments = regexp.MustCompile(`ansible-galaxy\s+collection\s+install\b([^;&|#\n]*)`)
	noDeps           = regexp.MustCompile(`\s(-n|--no-deps)(\s|$)`)
	// listDash matches the start of an entry's line, up to its dash.
	listDash = regexp.MustCompile(`^( *)-[ \t]`)
)

// collection is one the starter takes from its repository: its name on Galaxy, the commit of a release, that
// release's version, and the comment above the entry.
type collection struct{ name, url, commit, version, comment string }

// starterCollections returns the collections the starter takes from their repositories, in its order.
func starterCollections() ([]collection, error) {
	doc, err := project.Requirements(project.Platform{})
	if err != nil {
		return nil, err
	}
	docs, err := yamlDocuments(doc)
	if err != nil {
		return nil, fmt.Errorf("the starter's %s: %w", ansibleFile, err)
	}
	var out []collection
	for _, item := range collectionItems(docs) {
		if yamledit.Scalar(item, "type") != "git" {
			continue
		}
		c := collection{url: yamledit.Scalar(item, "name"), commit: yamledit.Scalar(item, "version"), comment: item.HeadComment}
		c.name = strings.TrimSuffix(path.Base(c.url), ".git")
		if c.name+"_v1" == inventoryFiltering {
			c.name = inventoryFiltering
		}
		start, end, ok, err := commentedVersion(doc, yamledit.Get(item, "version"))
		if err != nil || !ok {
			return nil, fmt.Errorf("the starter's %s names no version beside the commit of %s", ansibleFile, c.name)
		}
		c.version = string(doc[start:end])
		out = append(out, c)
	}
	return out, nil
}

// commentedVersion returns the byte range of the version in the comment beside a value, and whether there is one.
func commentedVersion(doc []byte, value *yaml.Node) (start, end int, ok bool, err error) {
	_, after, err := scalarSpan(doc, value)
	if err != nil {
		return 0, 0, false, err
	}
	m := versionComment.FindSubmatchIndex(doc[after:lineEnd(doc, after)])
	if m == nil {
		return 0, 0, false, nil
	}
	return after + m[2], after + m[3], true, nil
}

// isAt says whether the entry takes the collection from its repository.
func (c collection) isAt(item *yaml.Node) bool {
	return yamledit.Scalar(item, "type") == "git" && c.hasURL(yamledit.Scalar(item, "name"))
}

func (c collection) hasURL(url string) bool {
	return strings.TrimSuffix(url, ".git") == strings.TrimSuffix(c.url, ".git")
}

// collectionOf returns which of the collections an entry names, by its name on Galaxy or its repository.
func collectionOf(item *yaml.Node, of []collection) (collection, bool) {
	name := yamledit.Scalar(item, "name")
	if item.Kind == yaml.ScalarNode {
		name, _, _ = strings.Cut(item.Value, ":")
	}
	i := slices.IndexFunc(of, func(c collection) bool { return c.name == name || c.hasURL(name) })
	if i < 0 {
		return collection{}, false
	}
	return of[i], true
}

// collectionLists returns the lists under collections of a requirements file.
func collectionLists(docs []*yaml.Node) []*yaml.Node {
	var out []*yaml.Node
	for _, d := range docs {
		if list := yamledit.Get(d, "collections"); list != nil {
			out = append(out, list)
		}
	}
	return out
}

func collectionItems(docs []*yaml.Node) []*yaml.Node {
	var out []*yaml.Node
	for _, list := range collectionLists(docs) {
		out = append(out, list.Content...)
	}
	return out
}

// findCollections finds the entries to move from Galaxy to GitHub and the commits that are behind. When it moves one
// and the file has no entry for inventoryFiltering, it adds that after the last one moved.
func findCollections(doc []byte, docs []*yaml.Node, want []collection) []finding {
	var out []finding
	filtering := false
	var lastMoved *yaml.Node
	for _, list := range collectionLists(docs) {
		for _, item := range list.Content {
			c, ok := collectionOf(item, want)
			if !ok {
				continue
			}
			filtering = filtering || c.name == inventoryFiltering
			found := c.find(doc, item)
			if found.why == "" && len(found.edits) == 0 {
				continue
			}
			out = append(out, found)
			if found.why == "" && !c.isAt(item) {
				lastMoved = item
			}
		}
	}
	if lastMoved == nil || filtering {
		return out
	}
	for _, c := range want {
		if c.name == inventoryFiltering {
			out = append(out, c.addAfter(doc, lastMoved))
		}
	}
	return out
}

// find returns what to change in the collection's entry, or why it stays; neither when it is up to date.
func (c collection) find(doc []byte, item *yaml.Node) finding {
	version, kind := yamledit.Get(item, "version"), yamledit.Scalar(item, "type")
	fromGalaxy := yamledit.Scalar(item, "name") == c.name && (kind == "" || kind == "galaxy") && yamledit.Get(item, "source") == nil
	switch {
	case item.Kind != yaml.ScalarNode && !fromGalaxy && !c.isAt(item):
		return c.left("it comes from another source")
	case version == nil:
		return c.left("it has no version of its own to compare")
	case version.Kind != yaml.ScalarNode:
		return c.left(notPlain)
	case fromGalaxy:
		return c.move(doc, item, version)
	}
	return c.raise(doc, version)
}

func (c collection) left(why string) finding { return finding{what: c.name, why: why} }

// raise moves an entry's commit and the version beside it together.
func (c collection) raise(doc []byte, version *yaml.Node) finding {
	if !commitID.MatchString(version.Value) {
		return c.left("its version is not a commit")
	}
	start, end, ok, err := commentedVersion(doc, version)
	if err != nil {
		return c.left(notPlain)
	}
	if !ok {
		return c.left("no comment beside its commit starts with a version to compare")
	}
	current := string(doc[start:end])
	order, ok := compareExact(current, c.version)
	if !ok {
		return c.left("its version " + noExactReason)
	}
	if order >= 0 {
		return finding{}
	}
	commit, err := replacing(doc, version, c.commit)
	if err != nil {
		return c.left(notPlain)
	}
	return finding{what: c.name, raised: c.version, edits: []textEdit{commit, {start, end, c.version}}}
}

// move turns an entry from Galaxy that is not newer than the starter's into the starter's, and keeps its comments.
func (c collection) move(doc []byte, item, version *yaml.Node) finding {
	order, ok := compareExact(version.Value, c.version)
	if !ok {
		return c.left("its version " + noExactReason)
	}
	if order > 0 {
		return c.left(fmt.Sprintf("%s is newer than %s, which a new project takes from GitHub", version.Value, c.version))
	}
	for i := 0; i < len(item.Content); i += 2 {
		if key := item.Content[i].Value; !slices.Contains([]string{"name", "type", "version"}, key) {
			return c.left(fmt.Sprintf("its %q can't go with an entry from GitHub", key))
		}
	}
	name, nameErr := replacing(doc, yamledit.Get(item, "name"), c.url)
	commit, versionErr := replacing(doc, version, c.commit)
	kind, kindErr := gitType(doc, item)
	if item.Style&yaml.FlowStyle != 0 || errors.Join(nameErr, versionErr, kindErr) != nil {
		return c.left(notPlain)
	}
	after := commit.end
	if version.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) != 0 {
		after++
	}
	return finding{what: c.name, raised: c.version, edits: []textEdit{name, kind, commit, {after, after, " # " + c.version}}}
}

// gitType gives an entry the type git: in place of the type it has, or on a line of its own above its version.
func gitType(doc []byte, item *yaml.Node) (textEdit, error) {
	if kind := yamledit.Get(item, "type"); kind != nil {
		return replacing(doc, kind, "git")
	}
	key := yamledit.Key(item, "version")
	start, _, err := scalarSpan(doc, key)
	if err != nil || key.Style != 0 {
		return textEdit{}, fmt.Errorf("line %d: expected a plain key", key.Line)
	}
	return textEdit{start, start, "type: git\n" + strings.Repeat(" ", key.Column-1)}, nil
}

// addAfter adds the starter's entry, with the comment above it, on the lines after item's, its dash under item's.
func (c collection) addAfter(doc []byte, item *yaml.Node) finding {
	at, _, err := yamledit.EndOfMapping(doc, item)
	dash := listDash.FindSubmatch(doc[yamledit.LineStart(doc, item.Line):])
	if err != nil || dash == nil {
		return c.left("the entry to add it after is not written as a plain one")
	}
	var lines []string
	if c.comment != "" {
		lines = strings.Split(c.comment, "\n")
	}
	lines = append(lines, "- name: "+c.url, "  type: git", "  version: "+c.commit+" # "+c.version)
	text := ""
	for _, l := range lines {
		text += "\n" + string(dash[1]) + l
	}
	return finding{what: c.name, raised: c.version, edits: []textEdit{{at, at, text}}}
}

// findInstall finds the ansible-deps command an earlier starter wrote, and makes it the starter's. One for Galaxy changes once
// requirements holds all the starter's collections from GitHub and none it does not know the dependencies of.
func findInstall(mise, requirements []byte, want []collection) ([]finding, error) {
	values, err := tomlStrings(mise)
	if err != nil {
		return nil, err
	}
	var commands []tomlString
	for _, v := range values {
		if len(v.path) >= 2 && v.path[0] == "tasks" && v.path[1] == "ansible-deps" && (len(v.path) == 2 || v.path[2] == "run") {
			commands = append(commands, v)
		}
	}
	if len(commands) == 0 {
		return nil, nil
	}
	first := commands[0]
	isOnly := func(command string) bool {
		return len(commands) == 1 && bytes.Equal(mise[first.start:first.end], []byte(command))
	}
	raised := []finding{{what: "the ansible-deps task", raised: starterInstall, edits: []textEdit{{first.start, first.end, starterInstall}}}}
	if isOnly(listInstall) {
		return raised, nil
	}
	if installsListAlone(commands) {
		return nil, nil
	}
	docs, err := yamlDocuments(requirements)
	if err != nil {
		return nil, fmt.Errorf("%s is not YAML update can read", ansibleFile)
	}
	steps := beforeNoDeps(docs, want)
	if len(steps) == 0 && isOnly(galaxyInstall) {
		return raised, nil
	}
	steps = append(steps, "add --no-deps to its ansible-galaxy command")
	return []finding{{what: "the ansible-deps task", why: "it can ask Ansible Galaxy; to install without it, " + strings.Join(steps, ", then ")}}, nil
}

// installsListAlone says whether the commands install collections, each time without their dependencies.
func installsListAlone(commands []tomlString) bool {
	found := false
	for _, c := range commands {
		oneLine := strings.ReplaceAll(c.value, "\\\n", " ")
		for _, m := range installArguments.FindAllStringSubmatch(oneLine, -1) {
			if !noDeps.MatchString(m[1]) {
				return false
			}
			found = true
		}
	}
	return found
}

// beforeNoDeps returns what a person changes in the requirements before the install can leave out dependencies.
func beforeNoDeps(docs []*yaml.Node, want []collection) []string {
	fromGitHub := map[string]bool{}
	var others []string
	for _, item := range collectionItems(docs) {
		name := yamledit.Scalar(item, "name")
		if item.Kind == yaml.ScalarNode {
			name, _, _ = strings.Cut(item.Value, ":")
		}
		c, ok := collectionOf(item, want)
		if ok {
			fromGitHub[c.name] = fromGitHub[c.name] || c.isAt(item)
		} else if !release.NamesCollection(name) {
			if !galaxyName.MatchString(name) {
				name = fmt.Sprintf("the entry on line %d", item.Line)
			}
			others = append(others, name)
		}
	}
	var missing, steps []string
	for _, c := range want {
		if !fromGitHub[c.name] {
			missing = append(missing, c.name)
		}
	}
	if len(missing) > 0 {
		steps = append(steps, fmt.Sprintf("take %s from GitHub in %s as a new project does", strings.Join(missing, ", "), ansibleFile))
	}
	if len(others) > 0 {
		steps = append(steps, fmt.Sprintf("list what %s depends on in %s", strings.Join(others, ", "), ansibleFile))
	}
	return steps
}

// installPin is the project's ansible-deps task, judged by the requirements file as it is when the task's turn comes.
func installPin(root string, want []collection) starterPin {
	return starterPin{miseFile, func(doc []byte) ([]finding, error) {
		requirements, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(ansibleFile)))
		if err != nil {
			return nil, err
		}
		return findInstall(doc, requirements, want)
	}}
}
