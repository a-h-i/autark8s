// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

func TestOnlyNewCredentialsThatFluxAppliesAlreadyNeedNoSync(t *testing.T) {
	const identity, other = "ci@example.com", "new@example.com"
	applied := model.StatedWriter{HasFile: true, Listed: true, Identity: identity}
	for name, c := range map[string]struct {
		change model.WriterChange
		// push says that the push alone is next, and first that the sync has to run before the push.
		push, first bool
	}{
		"new credentials": {model.WriterChange{Was: applied, Is: applied, Credentials: true}, true, false},
		"new credentials and identity": {model.WriterChange{Was: applied, Credentials: true,
			Is: model.StatedWriter{HasFile: true, Listed: true, Identity: other}}, false, true},
		"another identity":                      {model.WriterChange{Was: applied, Is: model.StatedWriter{HasFile: true, Listed: true, Identity: other}}, false, false},
		"new credentials before the first sync": {model.WriterChange{Was: model.StatedWriter{HasFile: true}, Is: model.StatedWriter{HasFile: true}, Credentials: true}, false, false},
		"the first writer":                      {model.WriterChange{Is: model.StatedWriter{HasFile: true, Identity: identity}, Credentials: true}, false, false},
		"the first writer after one that was removed": {model.WriterChange{Was: model.StatedWriter{Listed: true}, Credentials: true,
			Is: model.StatedWriter{HasFile: true, Listed: true}}, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			want := output.Next{{Command: "autark8s cluster sync ci"}, {Action: "commit and push"}}
			if c.push {
				want = output.Next{
					{Command: "autark8s cluster sync ci", Condition: "if the identity or the provider's driver changed since the last sync"},
					{Action: "commit and push, and Flux gives ci the new credentials"},
				}
			}
			if got := WriterNext("ci", c.change); !slices.Equal(got, want) {
				t.Errorf("next is %+v, want %+v", got, want)
			}
			if first := len(grantFirst("ci", c.change)) > 0; first != c.first {
				t.Errorf("it says to sync first: %t, want %t", first, c.first)
			}
		})
	}
}

// settingsOf is the project file of sending, with its settings.
func settingsOf(t *testing.T) (*model.Settings, string) {
	t.Helper()
	root := sending(t, "[]", map[string]string{project.File: "dns:\n  infra: { zone: infra.example.com }\n  providers: { main: { driver: fake, credentials: dns/main.sops.yaml } }\n"})
	settings, err := model.Open(root).Settings()
	if err != nil {
		t.Fatal(err)
	}
	return settings, filepath.Join(root, project.File)
}

func projectPlan(t *testing.T, settings *model.Settings, s stated) syncplan.Plan {
	t.Helper()
	plan, err := syncplan.New(projectFile(settings, s, func(model.Saved) {}))
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestTheProjectFileIsRefusedBeforeTheQuestion(t *testing.T) {
	settings, file := settingsOf(t)
	said := stated{title: "a change", messages: []syncplan.Message{{Text: "there already"}}}
	if plan := projectPlan(t, settings, said); plan.Len() != 0 || len(plan.Messages()) != 1 {
		t.Errorf("without a change there are %d steps and the messages %v", plan.Len(), plan.Messages())
	}
	if _, err := settings.AddZone("apps.example.com", project.DNSZone{Provider: "main"}); err != nil {
		t.Fatal(err)
	}
	said.refuse = func() error {
		dns, err := settings.DNS()
		if err != nil || dns.Zones["apps.example.com"].Provider != "main" {
			t.Errorf("refuse sees %v: %v", dns.Zones, err)
		}
		return errors.New("refused by the strategy")
	}
	if err := projectPlan(t, settings, said).Preview(t.Context()); err == nil || err.Error() != "refused by the strategy" {
		t.Errorf("got %v", err)
	}
	said.refuse = nil
	if err := projectPlan(t, settings, said).Preview(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("dns: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := projectPlan(t, settings, said).Preview(t.Context()); err == nil || !strings.Contains(err.Error(), "changed while this ran") {
		t.Errorf("got %v", err)
	}
}

func TestNewZoneStatesItsMissingParentFirst(t *testing.T) {
	settings, _ := settingsOf(t)
	zone, err := settings.AddZone("apps.example.com", project.DNSZone{Provider: "main", Parent: "example.com"})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := syncplan.New(newZone(settings, "ci", zone, nil))
	if err != nil {
		t.Fatal(err)
	}
	provider := output.Field{Name: "provider", Is: output.Known("main")}
	wantChanges(t, plan,
		output.Change{Action: output.Update, Kind: output.File, Name: project.File},
		output.Change{Action: output.Add, Kind: output.Setting, Name: "dns.zones.example.com", Fields: []output.Field{provider}},
		output.Change{Action: output.Add, Kind: output.Setting, Name: "dns.zones.apps.example.com", Fields: []output.Field{provider, {Name: "parent", Is: output.Known("example.com")}}})
}

func TestRemovingAWriterShowsItsCredentialsFileBeforeTheTopologyEdit(t *testing.T) {
	files := contents(t, sending(t, "[]", nil))
	const credentials = "kubernetes/ci/controllers/dns-main.sops.yaml"
	files[credentials] = "sealed"
	files[ciFile] += "dns: { writers: { main: ci-writer } }\n"
	root := sending(t, "[]", files)
	c, err := model.Open(root).WholeCluster("ci")
	if err != nil {
		t.Fatal(err)
	}
	was, err := c.RemoveWriter("main")
	if err != nil {
		t.Fatal(err)
	}
	part, err := NoWriter(c, root, "main", was, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := syncplan.New(part)
	if err != nil {
		t.Fatal(err)
	}
	wantChanges(t, plan, output.Change{Action: output.Remove, Kind: output.File, Name: credentials}, topologyUpdate,
		output.Change{Action: output.Update, Kind: output.Setting, Name: "dns.writers", Fields: []output.Field{{Name: "main", Was: output.Known("ci-writer")}}})
}
