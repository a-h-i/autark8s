// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	repoVarsPath   = "kubernetes/settings/repo-vars.yaml"
	automationPath = "kubernetes/settings/image-automation-vars.yaml"
)

// v010Repo is a project as v0.1.0 leaves it, its repository in repo-vars.yaml with the data lines.
func v010Repo(t *testing.T, data ...string) string {
	t.Helper()
	root := v010Project(t, false)
	settings := read(t, root, "autark8s.yaml")
	for _, text := range []string{"\nrepo:\n  url: " + testRepo, "# repo.url: ", "# repo.known_hosts: "} {
		before, after, ok := strings.Cut(settings, text)
		if !ok {
			t.Fatalf("no %q in:\n%s", text, settings)
		}
		_, after, _ = strings.Cut(after, "\n")
		settings = before + after
		if strings.HasPrefix(text, "\n") {
			settings = before + "\n" + after
		}
	}
	write(t, root, "autark8s.yaml", settings)
	write(t, root, repoVarsPath, "# This project's repository.\napiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: repo-vars\n  namespace: flux-system\ndata:\n  "+strings.Join(data, "\n  ")+"\n")
	git(t, root, "commit", "-q", "-a", "-m", "the repository in repo-vars.yaml")
	return root
}

func TestTheUpdateMovesTheRepositoryIntoTheProjectFile(t *testing.T) {
	root := v010Repo(t, "REPO_URL: https://github.com/o/p", "REPO_SYNC_URL: ssh://git@github.com/o/p")
	toV020(t, root)
	settings := read(t, root, "autark8s.yaml")
	for _, want := range []string{"\nrepo:\n  url: ssh://git@github.com/o/p\n", "\n# repo.url: ", "\n# repo.known_hosts: "} {
		if strings.Count(settings, want) != 1 {
			t.Errorf("%q is not there once:\n%s", want, settings)
		}
	}
	if _, err := os.Stat(filepath.Join(root, automationPath)); err == nil {
		t.Error("wrote image automation settings the project does not have")
	}
	autark8s(t, "--project", root, "cluster", "sync", "a", "--check")
}

func TestTheUpdateMovesTheImageAutomationsSettings(t *testing.T) {
	root := v010Repo(t, "REPO_URL: https://push.example.com/o/p.git", "REPO_SYNC_URL: ssh://git@git.example.com:2222/o/p", "IMAGE_AUTOMATION_BRANCH: deploy")
	toV020(t, root)
	vars := read(t, root, automationPath)
	for _, want := range []string{"  name: image-automation-vars\n", "  IMAGE_AUTOMATION_BRANCH: deploy\n", "  IMAGE_AUTOMATION_REPO_URL: https://push.example.com/o/p.git\n"} {
		if !strings.Contains(vars, want) {
			t.Errorf("no %q in:\n%s", want, vars)
		}
	}
	if list := read(t, root, "kubernetes/settings/kustomization.yaml"); !strings.Contains(list, "  - image-automation-vars.yaml\n") {
		t.Errorf("not listed:\n%s", list)
	}
	if got := read(t, root, repoVarsPath); strings.Contains(got, "IMAGE_AUTOMATION") || !strings.Contains(got, "  REPO_URL: https://git.example.com/o/p.git\n") {
		t.Errorf("rendered\n%s", got)
	}
	autark8s(t, "--project", root, "cluster", "sync", "a", "--check")
}

func TestTheUpdateLeavesARepositoryItHasNoPlaceFor(t *testing.T) {
	for says, data := range map[string][]string{
		"move MY_VAR to another settings file": {"REPO_SYNC_URL: ssh://git@github.com/o/p", "MY_VAR: x"},
		"its REPO_SYNC_URL is not ssh://":      {"REPO_SYNC_URL: git@github.com:o/p"},
	} {
		root := v010Repo(t, data...)
		before := read(t, root, repoVarsPath)
		out := toV020(t, root)
		if !strings.Contains(out, "left "+repoVarsPath+" as it is: "+says) || read(t, root, repoVarsPath) != before || strings.Contains(read(t, root, "autark8s.yaml"), "\nrepo:") {
			t.Errorf("%s: said\n%s", says, out)
		}
	}
}
