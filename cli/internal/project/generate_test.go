// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestGenerateRendersATemplateForItsTools(t *testing.T) {
	release, folder := Tools{Release: "v0.1.2"}, Tools{Folder: "../autark8s-tools"}
	for _, c := range []struct {
		path  string
		tools Tools
		want  string
	}{
		{"mise.toml", release, "[tools.autark8s]\nversion = \"v0.1.2\""},
		{"mise.toml", folder, `include = ["../autark8s-tools/mise.toml"]`},
		{"ansible/requirements.yml", release, "releases/download/v0.1.2/autark8s-host-0.1.2.tar.gz"},
		{"ansible/requirements.yml", folder, "../dist/autark8s-host-0.0.0.tar.gz"},
		{"AGENTS.md", release, "https://autark8s.org/docs/v0.1/"},
		{"AGENTS.md", folder, "https://autark8s.org/docs/latest/"},
	} {
		dir := t.TempDir()
		if _, err := Generate(dir, c.path, c.tools, nil); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(filepath.Join(dir, c.path)); !strings.Contains(string(got), c.want) {
			t.Errorf("%s for %+v lacks %q:\n%s", c.path, c.tools, c.want, got)
		}
	}
}

func TestMiseTomlExemptsTheReleasesOwnToolsFromMisesMinimumReleaseAge(t *testing.T) {
	for _, c := range []struct {
		tools Tools
		want  []string
	}{
		{Tools{Release: "v0.1.2"}, []string{"autark8s", "autark8s-tools"}},
		{Tools{Folder: "../autark8s-tools"}, nil},
	} {
		dir := t.TempDir()
		if _, err := Generate(dir, "mise.toml", c.tools, nil); err != nil {
			t.Fatal(err)
		}
		raw, _ := os.ReadFile(filepath.Join(dir, "mise.toml"))
		var doc struct {
			Alias    map[string]string `toml:"tool_alias"`
			Settings struct {
				Excludes []string `toml:"minimum_release_age_excludes"`
			} `toml:"settings"`
		}
		if err := toml.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(doc.Settings.Excludes, c.want) {
			t.Errorf("%+v: minimum_release_age_excludes %v, want %v", c.tools, doc.Settings.Excludes, c.want)
		}
		for _, name := range doc.Settings.Excludes {
			if doc.Alias[name] != "github:a-h-i/autark8s" {
				t.Errorf("%+v: %s is not an alias of the platform's releases", c.tools, name)
			}
		}
	}
}

func TestGenerateReplacesAFileOnlyWhenTold(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".gitleaks.toml")
	for _, replace := range []bool{false, true} {
		if err := os.WriteFile(path, []byte("mine\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		wrote, err := Generate(dir, ".gitleaks.toml", Tools{}, func() (bool, error) { return replace, nil })
		if err != nil || wrote != replace {
			t.Fatalf("replace %v: wrote %v, err %v", replace, wrote, err)
		}
		if got, _ := os.ReadFile(path); (string(got) != "mine\n") != replace {
			t.Errorf("replace %v: file is %q", replace, got)
		}
	}
}

func TestGenerateRefusesAFileThatIsNotAStarter(t *testing.T) {
	for _, name := range []string{File, "../AGENTS.md"} {
		if _, err := Generate(t.TempDir(), name, Tools{}, nil); !errors.Is(err, ErrNotStarter) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
