// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitWritesTheProjectFileInANewFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	if _, err := Init(dir, Tools{Release: "v0.1.0"}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, File))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(settings) {
		t.Errorf("project file differs from the shipped one:\n%s", got)
	}
}

func TestInitKeepsAnExistingProjectFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, File)
	if err := os.WriteFile(path, []byte("mine: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Init(dir, Tools{Release: "v0.1.0"}); !errors.Is(err, ErrExists) {
		t.Fatalf("got %v, want ErrExists", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "mine: true\n" {
		t.Errorf("the existing file was changed: %s", got)
	}
}

func TestInitLeavesOtherFilesAlone(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "README.md")
	if err := os.WriteFile(other, []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Init(dir, Tools{Release: "v0.1.0"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(other); string(got) != "hello\n" {
		t.Errorf("README.md was changed: %s", got)
	}
}

func TestRootFindsTheNearestProjectAbove(t *testing.T) {
	outer := t.TempDir()
	inner := filepath.Join(outer, "examples", "reference")
	deep := filepath.Join(inner, "topology", "hosts")
	for _, d := range []string{outer, inner} {
		if _, err := Init(d, Tools{Release: "v0.1.0"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := Root(deep)
	if err != nil {
		t.Fatal(err)
	}
	if got != inner {
		t.Errorf("got %s, want %s", got, inner)
	}
}

func TestRootFailsOutsideAProject(t *testing.T) {
	if _, err := Root(t.TempDir()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
}

func TestInitWritesTheToolsOfARelease(t *testing.T) {
	dir := t.TempDir()
	created, err := Init(dir, Tools{Release: "v0.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{File, "mise.toml", "ansible/requirements.yml", "AGENTS.md", ".gitignore", ".editorconfig", ".prettierrc.yaml", ".prettierignore", ".gitleaks.toml", "talos/oidc.yaml", "kubernetes/settings/kustomization.yaml", "kubernetes/settings/dns-vars.yaml", "kubernetes/settings/azure-dns-vars.yaml", "kubernetes/settings/operator-oidc-vars.yaml", "kubernetes/settings/repo-vars.yaml", ".git/"}
	if strings.Join(created, " ") != strings.Join(want, " ") {
		t.Errorf("created %v, want %v", created, want)
	}
	mise, _ := os.ReadFile(filepath.Join(dir, "mise.toml"))
	for _, line := range []string{`//autark8s-tools/mise.toml?ref=v0.1.0"]`, "[tools.autark8s]\nversion = \"v0.1.0\"\nmatching_regex = \"^autark8s-[0-9]\"", "[tools.autark8s-tools]\nversion = \"v0.1.0\"\nmatching_regex = \"^autark8s-tools-\""} {
		if !strings.Contains(string(mise), line) {
			t.Errorf("mise.toml lacks %s:\n%s", line, mise)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		t.Error("the folder is not a git repository")
	}
}

func TestInitUsesAFolderOfToolsAndKeepsARepositoryAndItsFiles(t *testing.T) {
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "--quiet", dir).CombinedOutput(); err != nil {
		t.Skipf("git: %v: %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "project")
	tools, err := ParseTools("../autark8s-tools")
	if err != nil {
		t.Fatal(err)
	}
	created, err := Init(sub, tools)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(created, " "), ".git/") {
		t.Error("a repository was made inside a repository")
	}
	mise, _ := os.ReadFile(filepath.Join(sub, "mise.toml"))
	if !strings.Contains(string(mise), `include = ["../autark8s-tools/mise.toml"]`) || !strings.Contains(string(mise), `_.path = ["{{config_root}}/../autark8s-tools/bin"]`) || strings.Contains(string(mise), "github:") {
		t.Errorf("mise.toml:\n%s", mise)
	}
	if _, err := Init(dir, tools); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, ".gitignore")); string(got) != "mine\n" {
		t.Errorf(".gitignore was replaced: %s", got)
	}
}

func TestToolsAreAReleaseOrAFolder(t *testing.T) {
	for value, want := range map[string]Tools{"v0.1.0": {Release: "v0.1.0"}, "v0.1.0-rc.2": {Release: "v0.1.0-rc.2"}, "../../autark8s-tools": {Folder: "../../autark8s-tools"}, "tools/": {Folder: "tools"}} {
		if got, err := ParseTools(value); err != nil || got != want {
			t.Errorf("%s: got %+v, %v", value, got, err)
		}
	}
	if _, err := ParseTools(""); err == nil {
		t.Error("no tools were accepted")
	}
}

func TestInitListsTheHostCollectionOfItsTools(t *testing.T) {
	for _, c := range []struct {
		tools Tools
		want  string
	}{
		{Tools{Release: "v0.1.0"}, "  - name: https://github.com/a-h-i/autark8s/releases/download/v0.1.0/autark8s-host-0.1.0.tar.gz\n    type: url\n"},
		{Tools{Folder: "../../autark8s-tools"}, "  - name: ../../dist/autark8s-host-0.0.0.tar.gz\n    type: file\n"},
	} {
		dir := t.TempDir()
		if _, err := Init(dir, c.tools); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(dir, "ansible", "requirements.yml"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(got), c.want) {
			t.Errorf("requirements.yml of %+v lacks %q:\n%s", c.tools, c.want, got)
		}
	}
}

func TestInitListsTheObservabilitySettingsAndLeavesThemToTheFirstRender(t *testing.T) {
	dir := t.TempDir()
	if _, err := Init(dir, Tools{Release: "v0.1.0"}); err != nil {
		t.Fatal(err)
	}
	k, _ := os.ReadFile(filepath.Join(dir, "kubernetes/settings/kustomization.yaml"))
	if !strings.Contains(string(k), "\n  - observability-vars.yaml\n") {
		t.Errorf("the settings kustomization lacks observability-vars.yaml:\n%s", k)
	}
	if _, err := os.Stat(filepath.Join(dir, "kubernetes/settings/observability-vars.yaml")); err == nil {
		t.Error("init wrote observability-vars.yaml")
	}
}

func TestInitLinksTheAgentsToTheDocsOfItsToolsVersion(t *testing.T) {
	for _, c := range []struct {
		tools Tools
		want  string
	}{
		{Tools{Release: "v0.1.2"}, "https://autark8s.org/docs/v0.1/runbooks/"},
		{Tools{Release: "v0.0.1-rc.5"}, "https://autark8s.org/docs/v0.0/runbooks/"},
		{Tools{Folder: "../autark8s/autark8s-tools"}, "https://autark8s.org/docs/latest/runbooks/"},
	} {
		dir := t.TempDir()
		if _, err := Init(dir, c.tools); err != nil {
			t.Fatal(err)
		}
		agents, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
		if !strings.Contains(string(agents), "("+c.want+")") {
			t.Errorf("%+v: AGENTS.md lacks a link to %s:\n%s", c.tools, c.want, agents)
		}
		if strings.Contains(string(agents), "github.com/a-h-i/autark8s/blob") {
			t.Errorf("%+v: AGENTS.md still links to GitHub", c.tools)
		}
	}
}
