// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"text/template"

	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
)

const (
	yqPatch  = "kubernetes/a/apps/lgtm/alertmanager-patch.yaml"
	noCommit = "0000000000000000000000000000000000000000"
	noDigest = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	allSix   = "ansible.posix, community.general, community.crypto, community.libvirt, community.sops, " + inventoryFiltering
)

var (
	pinnedCommit = regexp.MustCompile(`version: [0-9a-f]{40} # \S+`)
	// YQImage matches a yq image pinned by tag and digest.
	YQImage = regexp.MustCompile(`mikefarah/yq:[^@\s]+@sha256:[0-9a-f]+`)
)

// NewStarters returns the two files the update raises as a new project of the release gets them.
func NewStarters(t *testing.T, tag string) map[string]string {
	t.Helper()
	requirements, err := project.Requirements(project.Platform{})
	if err != nil {
		t.Fatal(err)
	}
	yq, err := component.StarterFile("lgtm/alertmanager-patch.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		ansibleFile: edit(t, string(requirements), release.CollectionURL(""), release.CollectionURL(tag)),
		yqPatch:     string(yq),
	}
}

// Older returns the two files with every version behind.
func Older(t *testing.T, tag string) map[string]string {
	files := NewStarters(t, tag)
	files[ansibleFile] = pinnedCommit.ReplaceAllString(files[ansibleFile], "version: "+noCommit+" # 0.0.1")
	files[yqPatch] = YQImage.ReplaceAllString(files[yqPatch], "mikefarah/yq:0.0.1@"+noDigest)
	return files
}

// LeftLines returns the lines of out that say what was left.
func LeftLines(out string) []string {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "left ") {
			lines = append(lines, l)
		}
	}
	return lines
}

// ListAt is a requirements file with the platform's collection of the release and the entries.
func ListAt(tag, entries string) string {
	return "collections:\n  - name: " + release.CollectionURL(tag) + "\n    type: url\n" + entries
}

// FromGitHub returns the starter's entry for each collection, as a new project has it, with the comment above it.
func FromGitHub(t *testing.T, names ...string) string {
	t.Helper()
	starter := NewStarters(t, "v0.2.1")[ansibleFile]
	out := ""
	for _, name := range names {
		repository := regexp.QuoteMeta(strings.TrimSuffix(name, "_v1"))
		entry := regexp.MustCompile(`(?m)(^  #.*\n)?^  - name: \S+/` + repository + `\.git\n    type: git\n    version: \S+ # \S+\n`).FindString(starter)
		if entry == "" {
			t.Fatalf("the starter has no entry for %s", name)
		}
		out += entry
	}
	return out
}

// taskLeft is the line that says why the ansible-deps task stays: the collections still to take from GitHub, and those
// whose dependencies the list has to name.
func taskLeft(missing, others string) string {
	line := "left the ansible-deps task in mise.toml as it is: it can ask Ansible Galaxy; to install without it, "
	if missing != "" {
		line += "take " + missing + " from GitHub in ansible/requirements.yml as a new project does, then "
	}
	if others != "" {
		line += "list what " + others + " depends on in ansible/requirements.yml, then "
	}
	return line + "add --no-deps to its ansible-galaxy command"
}

// legacyText is the file a project of v0.2.0 has, from its template in testdata.
func legacyText(t *testing.T, file string) string {
	t.Helper()
	tmpl, err := template.New(file).Delims("[[", "]]").ParseFiles(filepath.Join("testdata", file))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	data := map[string]string{"Release": "v0.2.0", "Repository": release.Repository, "Folder": "", "Collection": release.CollectionURL("v0.2.0")}
	if err := tmpl.Execute(&out, data); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// raiseTexts gives raiseText the files, over the mise.toml and requirements of a v0.2.0 project, in the update's order, and returns them and what was left.
func raiseTexts(t *testing.T, files map[string]string) (map[string]string, []string) {
	t.Helper()
	texts := map[string]string{miseFile: legacyText(t, "legacy-mise.toml.tmpl"), ansibleFile: legacyText(t, "legacy-requirements.yml.tmpl")}
	maps.Copy(texts, files)
	root := t.TempDir()
	writeRequirements := func(text string) {
		file := filepath.Join(root, filepath.FromSlash(ansibleFile))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeRequirements(texts[ansibleFile])
	pins, err := starterPins(root)
	if err != nil {
		t.Fatal(err)
	}
	raised := maps.Clone(texts)
	var out bytes.Buffer
	for _, pin := range pins {
		for _, rel := range slices.Sorted(maps.Keys(texts)) {
			if path.Base(rel) != path.Base(pin.path) {
				continue
			}
			if edited, _ := raiseText(&out, rel, []byte(texts[rel]), pin.find); edited != nil {
				raised[rel] = string(edited)
			}
			if rel == ansibleFile {
				writeRequirements(raised[rel])
			}
		}
	}
	return raised, LeftLines(out.String())
}

func assertTexts(t *testing.T, got, want map[string]string) {
	t.Helper()
	for file, content := range want {
		if got[file] != content {
			t.Errorf("%s:\n%s\nwant:\n%s", file, got[file], content)
		}
	}
}

func TestTheSameOrANewerVersionIsNeverChanged(t *testing.T) {
	t.Parallel()
	files := NewStarters(t, "v0.2.0")
	newer := "version: " + noCommit + " # 999.0.0"
	files[ansibleFile] = strings.Replace(pinnedCommit.ReplaceAllString(files[ansibleFile], newer), newer, pinnedCommit.FindString(NewStarters(t, "v0.2.0")[ansibleFile]), 1)
	files[yqPatch] = YQImage.ReplaceAllString(files[yqPatch], "mikefarah/yq:999.0.0@"+noDigest)
	sameTag := strings.Split(YQImage.FindString(NewStarters(t, "v0.2.0")[yqPatch]), "@")[0] + "@" + noDigest
	files["kubernetes/b/apps/lgtm/alertmanager-patch.yaml"] = YQImage.ReplaceAllString(NewStarters(t, "v0.2.0")[yqPatch], sameTag)

	raised, left := raiseTexts(t, files)

	assertTexts(t, raised, files)
	if left != nil {
		t.Errorf("left: %v", left)
	}
}

func TestWhatIsTheAdoptersOwnIsKeptAndNamed(t *testing.T) {
	t.Parallel()
	platform := "  - name: " + release.CollectionURL("v0.2.0") + "\n    type: url\n"
	requirements := "collections:\n" + platform +
		"  - name: ansible.posix\n    version: \">=1.0.0\"\n" +
		"  - name: community.general\n    version: 0.0.1\n    source: https://hub.example.com\n" +
		"  - name: community.crypto\n" +
		"  - name: community.libvirt\n    type: git\n    version: main\n"
	files := map[string]string{
		ansibleFile: requirements,
		yqPatch:     YQImage.ReplaceAllString(NewStarters(t, "v0.2.0")[yqPatch], "registry.example.com/mikefarah/yq:0.0.1"),
	}

	raised, left := raiseTexts(t, files)

	assertTexts(t, raised, files)
	want := []string{
		"left ansible.posix in ansible/requirements.yml as it is: its version is not one exact version",
		"left community.general in ansible/requirements.yml as it is: it comes from another source",
		"left community.crypto in ansible/requirements.yml as it is: it has no version of its own to compare",
		"left community.libvirt in ansible/requirements.yml as it is: it comes from another source",
		taskLeft(allSix, ""),
		"left the image of render-configs in " + yqPatch + " as it is: \"registry.example.com/mikefarah/yq:0.0.1\" is not mikefarah/yq",
	}
	if got := strings.Join(left, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("left:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
}

func TestAContainerTheAdopterAddedKeepsItsVersion(t *testing.T) {
	t.Parallel()
	const container = "        - name: own\n          image: mikefarah/yq:0.0.1\n"
	yq := Older(t, "v0.2.0")[yqPatch]
	const workload = "\n    distributor:\n      initContainers:\n        - name: render-configs\n          image: mikefarah/yq:0.0.1"
	fresh := NewStarters(t, "v0.2.1")
	const other = "---\napiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata:\n  name: own\n  namespace: lgtm\nspec:\n  values:\n    alertmanager:\n      initContainers:\n        - name: render-configs\n          image: mikefarah/yq:0.0.1\n"
	added := func(patch string) string {
		patch = edit(t, patch, "      initContainers:\n", "      initContainers:\n"+container)
		return edit(t, patch, "\n    alertmanager:\n", workload+"\n    alertmanager:\n") + other
	}

	raised, left := raiseTexts(t, map[string]string{
		yqPatch: added(yq),
	})

	assertTexts(t, raised, map[string]string{
		yqPatch: added(fresh[yqPatch]),
	})
	if left != nil {
		t.Errorf("left: %v", left)
	}
}

func TestAVersionWrittenAsAnAliasIsKeptAndNamed(t *testing.T) {
	t.Parallel()
	platform := "  - name: " + release.CollectionURL("v0.2.0") + "\n    type: url\n"
	requirements := "x-old: &old 0.0.1\ncollections:\n" + platform + "  - name: community.crypto\n    version: *old\n"
	patch := YQImage.ReplaceAllString(NewStarters(t, "v0.2.0")[yqPatch], "*yq")
	patch = edit(t, patch, "\n    alertmanager:\n", "\n    alertmanager:\n      x-image: &yq mikefarah/yq:0.0.1\n")
	files := map[string]string{ansibleFile: requirements, yqPatch: patch}

	raised, left := raiseTexts(t, files)

	assertTexts(t, raised, files)
	want := []string{
		"left community.crypto in ansible/requirements.yml as it is: it is not written as a plain value",
		taskLeft(allSix, ""),
		"left the image of render-configs in " + yqPatch + " as it is: it is not written as a plain value",
	}
	if got := strings.Join(left, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("left:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
}

func TestATextThatCannotBeReadIsNamedAndNotWritten(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	edited, behind := raiseText(&out, "list.yml", []byte("a: 1\n"), func([]byte) ([]finding, error) {
		return nil, errors.New("it is not readable")
	})

	if edited != nil || behind != nil {
		t.Errorf("edited %q, behind %q, want neither", edited, behind)
	}
	if want := "left the versions in list.yml as it is: it is not readable\n"; out.String() != want {
		t.Errorf("printed %q, want %q", out.String(), want)
	}
}

func TestATextWithNoEditIsNoWork(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	edited, behind := raiseText(&out, "list.yml", []byte("a: 1\n"), func([]byte) ([]finding, error) {
		return []finding{{what: "a", why: notPlain}}, nil
	})

	if edited != nil || behind != nil {
		t.Errorf("edited %q, behind %q, want neither", edited, behind)
	}
	if want := "left a in list.yml as it is: " + notPlain + "\n"; out.String() != want {
		t.Errorf("printed %q, want %q", out.String(), want)
	}
}

func TestSeveralRaisedValuesAreNamedInOrder(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	edited, behind := raiseText(&out, "list.yml", []byte("a: 1\nb: 1\n"), func([]byte) ([]finding, error) {
		return []finding{
			{what: "a", raised: "2", edits: []textEdit{{3, 4, "2"}}},
			{what: "b", raised: "3", edits: []textEdit{{8, 9, "3"}}},
		}, nil
	})

	if want := "a: 2\nb: 3\n"; string(edited) != want {
		t.Errorf("edited %q, want %q", edited, want)
	}
	if want := []string{"a to 2", "b to 3"}; !slices.Equal(behind, want) {
		t.Errorf("behind %q, want %q", behind, want)
	}
	if out.Len() != 0 {
		t.Errorf("printed %q", out.String())
	}
}
