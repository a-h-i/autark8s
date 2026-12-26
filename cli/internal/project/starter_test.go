// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestInitRendersATemplateForItsPlatform(t *testing.T) {
	release, folder := Platform{Release: "v0.1.2"}, Platform{Folder: ".."}
	for _, c := range []struct {
		path     string
		platform Platform
		want     string
	}{
		{"mise.toml", release, "[tools.autark8s]\nversion = \"v0.1.2\""},
		{"mise.toml", folder, `AUTARK8S_PLATFORM = "{{config_root}}/../kubernetes"`},
		{"ansible/requirements.yml", release, "releases/download/v0.1.2/autark8s-host-0.1.2.tar.gz"},
		{"ansible/requirements.yml", folder, "../dist/autark8s-host-0.0.0.tar.gz"},
		{"AGENTS.md", release, "https://autark8s.org/docs/v0.1/"},
		{"AGENTS.md", folder, "https://autark8s.org/docs/latest/"},
	} {
		dir := t.TempDir()
		if _, err := Init(dir, c.platform); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(filepath.Join(dir, c.path)); !strings.Contains(string(got), c.want) {
			t.Errorf("%s for %+v lacks %q:\n%s", c.path, c.platform, c.want, got)
		}
	}
}

func TestMiseTomlExemptsTheReleasesOwnToolsFromMisesMinimumReleaseAge(t *testing.T) {
	for _, c := range []struct {
		platform Platform
		want     []string
	}{
		{Platform{Release: "v0.1.2"}, []string{"autark8s"}},
		{Platform{Folder: ".."}, nil},
	} {
		dir := t.TempDir()
		if _, err := Init(dir, c.platform); err != nil {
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
			t.Errorf("%+v: minimum_release_age_excludes %v, want %v", c.platform, doc.Settings.Excludes, c.want)
		}
		for _, name := range doc.Settings.Excludes {
			if doc.Alias[name] != "github:a-h-i/autark8s" {
				t.Errorf("%+v: %s is not an alias of the platform's releases", c.platform, name)
			}
		}
	}
}

func TestInitKeepsAStarterFileThatIsThere(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".gitleaks.toml")
	if err := os.WriteFile(path, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	created, err := Init(dir, Platform{})
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(created, ".gitleaks.toml") {
		t.Errorf("init says it created .gitleaks.toml: %v", created)
	}
	if got, _ := os.ReadFile(path); string(got) != "mine\n" {
		t.Errorf("the file is %q", got)
	}
}

func TestInitWritesEveryDashboardAndKeepsAdopterFiles(t *testing.T) {
	dir := t.TempDir()
	capacity := filepath.Join(dir, "dashboards/hosts/capacity.json")
	if err := os.MkdirAll(filepath.Dir(capacity), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(capacity, []byte("edited platform dashboard\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	projectDashboard := filepath.Join(dir, "dashboards/project/custom.json")
	if err := os.MkdirAll(filepath.Dir(projectDashboard), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(projectDashboard, []byte("custom\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	created, err := Init(dir, Platform{})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"dashboards/hosts/_folder.json", "dashboards/hosts/capacity.json", "dashboards/hosts/disk-io.json", "dashboards/project/custom.json"} {
		if _, err := os.Stat(filepath.Join(dir, path)); err != nil {
			t.Errorf("Init did not preserve/write %s: %v", path, err)
		}
	}
	if got, err := os.ReadFile(capacity); err != nil || string(got) != "edited platform dashboard\n" {
		t.Errorf("Init overwrote the edited platform dashboard: %q, %v", got, err)
	}
	if slices.Contains(created, "dashboards/project/custom.json") || slices.Contains(created, "dashboards/hosts/capacity.json") {
		t.Errorf("created files %v do not report only created dashboards", created)
	}
}

func TestInitGivesAProjectNoDNSSettingsFile(t *testing.T) {
	dir := t.TempDir()
	if _, err := Init(dir, Platform{}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"azure-dns-vars.yaml", "dns-vars.yaml"} {
		if _, err := os.Stat(filepath.Join(dir, "kubernetes/settings", name)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("init wrote %s: %v", name, err)
		}
	}
	settings, err := os.ReadFile(filepath.Join(dir, "kubernetes/settings/kustomization.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(settings), "dns-vars") {
		t.Errorf("the settings list a dns-vars file:\n%s", settings)
	}
}

func TestInitStatesTheDomainAndTheACMEIssuerInTheProjectFile(t *testing.T) {
	dir := t.TempDir()
	if _, err := Init(dir, Platform{}); err != nil {
		t.Fatal(err)
	}
	d, err := ReadDNS(dir)
	if err != nil {
		t.Fatal(err)
	}
	certs, err := ReadCertificates(dir)
	if err != nil {
		t.Fatal(err)
	}
	le := certs.Issuers[LetsEncryptDNS01].ACME
	if d.Infra.Zone == "" || le == nil || le.Server != LetsEncryptProductionServer || le.Email == "" || le.Challenge != "dns01" {
		t.Errorf("starter has zone %q and letsencrypt-dns01 %+v", d.Infra.Zone, le)
	}
}
