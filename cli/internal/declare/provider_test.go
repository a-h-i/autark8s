// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

func TestProviderPlansOnlyWhatWillBeSaved(t *testing.T) {
	settings, path := settingsOf(t)
	account := project.DNSProvider{Driver: "fake", Credentials: "dns/main.sops.yaml", Settings: map[string]any{"port": 5353}}
	change, err := settings.SetProvider("main", account)
	if err != nil {
		t.Fatal(err)
	}
	files := model.NewFiles()
	files.Put(filepath.Join(filepath.Dir(path), account.Credentials), []byte("sealed"))
	part, err := (Provider{Root: filepath.Dir(path), Name: "main", Change: change}).Part(settings, files, func(model.Saved) {})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := syncplan.New(part)
	if err != nil {
		t.Fatal(err)
	}
	want := []output.Step{{Name: "DNS provider main", Number: 1, Changes: []output.Change{
		{Action: output.Add, Kind: output.File, Name: account.Credentials},
		{Action: output.Update, Kind: output.File, Name: project.File},
		{Action: output.Update, Kind: output.Setting, Name: "dns.providers.main", Fields: []output.Field{{Name: "settings.port", Is: output.Known("5353")}}},
	}}}
	if got := plan.Steps(); !reflect.DeepEqual(got, want) {
		t.Fatalf("steps %+v, want %+v", got, want)
	}
}

func TestProviderRechecksSettingsAfterWritingTheOtherFiles(t *testing.T) {
	settings, path := settingsOf(t)
	if _, err := settings.AddZone("apps.example.com", project.DNSZone{Provider: "main"}); err != nil {
		t.Fatal(err)
	}
	staged := model.NewFiles()
	if _, err := staged.Text(path); err != nil {
		t.Fatal(err)
	}
	const edited = "dns: {}\n"
	staged.Put(path, []byte(edited))
	files := providerFiles{staged, settings}
	if err := files.Check(); err != nil {
		t.Fatal(err)
	}
	saved, err := files.Save()
	if err == nil || !strings.Contains(err.Error(), "changed while this ran") || !strings.Contains(err.Error(), "not every file was written: run the same command again") {
		t.Fatalf("error %v", err)
	}
	if !reflect.DeepEqual(saved, model.Saved{Changed: []string{path}}) {
		t.Fatalf("partial save %+v", saved)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != edited {
		t.Fatalf("project file %q, %v", got, err)
	}
}

func TestProviderRepairsWritersBeforeSyncingEachClusterOnce(t *testing.T) {
	p := Provider{Name: "main", Change: model.ProviderChange{
		Replaced: true, Was: project.DNSProvider{Driver: "old"}, Is: project.DNSProvider{Driver: "new"},
		Users: []model.ProviderUser{{Cluster: "c", Writer: model.StatedWriter{HasFile: true}}, {Cluster: "b"}},
	}, Infra: model.InfraChange{Clusters: []string{"c", "a"}}}
	want := output.Next{
		{Command: "autark8s cluster dns writer add c main", Condition: "the writer still has the old driver's credentials"},
		{Command: "autark8s cluster sync a"}, {Command: "autark8s cluster sync b"}, {Command: "autark8s cluster sync c"},
	}
	if got := p.Next(); !slices.Equal(got, want) {
		t.Fatalf("next %+v, want %+v", got, want)
	}
}
