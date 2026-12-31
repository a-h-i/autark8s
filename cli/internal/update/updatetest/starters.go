// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package updatetest

import (
	"regexp"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/component"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
)

const (
	ansibleFile = "ansible/requirements.yml"
	yqPatch     = "kubernetes/a/apps/lgtm/alertmanager-patch.yaml"
	// NoCommit and NoDigest are pins behind every other.
	NoCommit = "0000000000000000000000000000000000000000"
	NoDigest = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
)

var (
	// PinnedCommit matches a collection pinned by commit, with its version beside it.
	PinnedCommit = regexp.MustCompile(`version: [0-9a-f]{40} # \S+`)
	// YQImage matches a yq image pinned by tag and digest.
	YQImage = regexp.MustCompile(`mikefarah/yq:[^@\s]+@sha256:[0-9a-f]+`)
)

// StarterArchiveComments are the comments about the archive that `autark8s init` of v0.1.1 wrote, by the entry below each.
var StarterArchiveComments = map[string]string{
	"include":            "# The tools the autark8s scripts run, as release v0.1.1 pins them. A pin in [tools] below wins.\n",
	"[tool_alias]\n":     "# The autark8s CLI and the autark8s scripts and checks: two archives of one release.\n",
	"[tools.autark8s]\n": "# Keep both on the release the include above names.\n",
}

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
		ansibleFile: strings.Replace(string(requirements), release.CollectionURL(""), release.CollectionURL(tag), 1),
		yqPatch:     string(yq),
	}
}

// Older returns the two files with every version behind.
func Older(t *testing.T, tag string) map[string]string {
	files := NewStarters(t, tag)
	files[ansibleFile] = PinnedCommit.ReplaceAllString(files[ansibleFile], "version: "+NoCommit+" # 0.0.1")
	files[yqPatch] = YQImage.ReplaceAllString(files[yqPatch], "mikefarah/yq:0.0.1@"+NoDigest)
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
