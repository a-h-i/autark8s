// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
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
	t.Parallel()
	root := v010Repo(t, "REPO_URL: https://github.com/o/p", "REPO_SYNC_URL: ssh://git@github.com/o/p")
	out := toV020(t, root)
	if want := "wrote " + repoVarsPath + " anew from repo.url in autark8s.yaml: what was added by hand is not kept; the earlier text is in git only if it was committed\n"; !strings.Contains(out, want) {
		t.Errorf("no %q in:\n%s", want, out)
	}
	settings := read(t, root, "autark8s.yaml")
	for _, want := range []string{"\nrepo:\n  url: ssh://git@github.com/o/p\n", "\n# repo.url: ", "\n# repo.known_hosts: "} {
		if strings.Count(settings, want) != 1 {
			t.Errorf("%q is not there once:\n%s", want, settings)
		}
	}
	if _, err := os.Stat(filepath.Join(root, automationPath)); err == nil {
		t.Error("wrote image automation settings the project does not have")
	}
	toStatedIngest(t, root)
	autark8s(t, "--project", root, "cluster", "sync", "a", "--check")
}

func TestTheUpdateMovesTheImageAutomationsSettings(t *testing.T) {
	t.Parallel()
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
	toStatedIngest(t, root)
	autark8s(t, "--project", root, "cluster", "sync", "a", "--check")
}

func TestTheUpdateKeepsARepositoryItHasNoPlaceFor(t *testing.T) {
	t.Parallel()
	const sync, push = "REPO_SYNC_URL: ssh://git@github.com/o/p", "REPO_URL: https://push.example.com/o/p.git"
	for name, tc := range map[string]struct {
		data       []string
		says       string
		automation string
	}{
		"another key":                         {[]string{sync, "MY_VAR: x"}, "move MY_VAR to another settings file", ""},
		"another key beside the automation's": {[]string{sync, push, "IMAGE_AUTOMATION_BRANCH: deploy", "MY_VAR: x"}, "move MY_VAR to another settings file", "  IMAGE_AUTOMATION_BRANCH: deploy\n  IMAGE_AUTOMATION_REPO_URL: https://push.example.com/o/p.git\n"},
		"a URL Flux can't use":                {[]string{"REPO_SYNC_URL: git@github.com:o/p.git", "REPO_URL: https://github.com/o/p"}, "its REPO_SYNC_URL is not ssh://", ""},
		"such a URL, and another to push to":  {[]string{"REPO_SYNC_URL: git@github.com:o/p.git", push}, "its REPO_SYNC_URL is not ssh://", "  IMAGE_AUTOMATION_REPO_URL: https://push.example.com/o/p.git\n"},
	} {
		root := v010Repo(t, tc.data...)
		out := toV020(t, root)
		if !strings.Contains(out, "kept "+repoVarsPath+": "+tc.says) || strings.Contains(read(t, root, "autark8s.yaml"), "\nrepo:") {
			t.Errorf("%s: said\n%s", name, out)
		}
		for _, line := range tc.data {
			if kept := strings.Contains(read(t, root, repoVarsPath), line); kept == strings.HasPrefix(line, "IMAGE_AUTOMATION_") {
				t.Errorf("%s: %s kept %v", name, line, kept)
			}
		}
		if _, err := os.Stat(filepath.Join(root, automationPath)); tc.automation == "" && err == nil {
			t.Errorf("%s: wrote image automation settings", name)
		} else if tc.automation != "" && !strings.Contains(read(t, root, automationPath), tc.automation) {
			t.Errorf("%s: moved\n%s", name, read(t, root, automationPath))
		}
		if res, err := (update.RepoBlock{}).Apply(update.Env{Root: root, Out: io.Discard}); err != nil || len(res) > 0 {
			t.Errorf("%s: a second run changed %v, %v", name, res, err)
		}
	}
}

func TestTheUpdateRefusesARepositoryFileItCannotReadWhole(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ more, says string }{
		"a broken second document": {"---\nx: [\n", "yaml: cannot read line 12: did not find expected node content"},
		"a key twice":              {"  extra: 1\n  extra: 2\n", "yaml: cannot read line 11: a key is already defined in this map"},
	} {
		root := v010Repo(t, "REPO_URL: https://github.com/o/p", "REPO_SYNC_URL: ssh://git@github.com/o/p")
		text := read(t, root, repoVarsPath) + tc.more
		write(t, root, repoVarsPath, text)
		settings := read(t, root, "autark8s.yaml")
		changed, err := (update.RepoBlock{}).Apply(update.Env{Root: root, Out: io.Discard})
		if err == nil || !strings.HasSuffix(err.Error(), repoVarsPath+": "+tc.says) || len(changed) > 0 {
			t.Errorf("%s: changed %v, %v", name, changed, err)
		}
		if read(t, root, repoVarsPath) != text || read(t, root, "autark8s.yaml") != settings {
			t.Errorf("%s: wrote a file", name)
		}
	}
}

func TestTheUpdateTakesAnImageAutomationFileOnlyWhenItHoldsTheSettings(t *testing.T) {
	t.Parallel()
	const data = "IMAGE_AUTOMATION_BRANCH: deploy"
	for name, tc := range map[string]struct{ branch, refuses string }{
		"the same settings": {"deploy", ""},
		"another value":     {"main", automationPath + " exists already: move the IMAGE_AUTOMATION_ keys of " + repoVarsPath + " into it"},
	} {
		t.Run(name, func(t *testing.T) {
			root := v010Repo(t, "REPO_URL: https://github.com/o/p", "REPO_SYNC_URL: ssh://git@github.com/o/p", data)
			own := "# ours\ndata:\n  IMAGE_AUTOMATION_BRANCH: " + tc.branch + "\n"
			write(t, root, automationPath, own)
			_, err := (update.RepoBlock{}).Apply(update.Env{Root: root, Out: io.Discard})
			if tc.refuses == "" && err != nil || tc.refuses != "" && (err == nil || err.Error() != tc.refuses) {
				t.Errorf("error %v, want %q", err, tc.refuses)
			}
			if got := read(t, root, automationPath); got != own {
				t.Errorf("the project's own file changed:\n%s", got)
			}
			if kept := strings.Contains(read(t, root, repoVarsPath), data); kept != (tc.refuses != "") {
				t.Errorf("the setting is still in %s: %v", repoVarsPath, kept)
			}
		})
	}
}
