// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

const (
	projectRest  = "repo: { url: \"ssh://git@git.example.com/o/p\" }\ndns: { infra: { zone: infra.example.com } }\n"
	toOutside    = "observability: { ingest: { url: https://ingest.example.com } }\n" + projectRest
	toCI         = "observability: { ingest: { cluster: ci } }\n" + projectRest
	entryOfCI    = "kubernetes/ci/ci.autark8s.yaml"
	appsOfCI     = "kubernetes/ci/apps/kustomization.yaml"
	platformLGTM = "kind: Kustomization\nresources: [../../autark8s/apps/lgtm]\n"
)

// retaining is the plan of a change of periods in the project at root, with the sync it names and what its run has saved by then.
func retaining(t *testing.T, root, scope string, change func(*model.Project) (model.RetentionChange, error)) (syncplan.Plan, string, *model.Saved) {
	t.Helper()
	p := model.Open(root)
	settings, err := p.Settings()
	if err != nil {
		t.Fatal(err)
	}
	ingest, err := settings.Ingest()
	if err != nil {
		t.Fatal(err)
	}
	done, err := change(p)
	if err != nil {
		t.Fatal(err)
	}
	sync, err := RetentionSync(p, root, ingest)
	if err != nil {
		t.Fatal(err)
	}
	saved := &model.Saved{}
	plan, err := syncplan.New(Retention(root, scope, done, ingest, sync, func(s model.Saved) { *saved = s }))
	if err != nil {
		t.Fatal(err)
	}
	return plan, sync, saved
}

func keep(scope string, periods topology.Retention) func(*model.Project) (model.RetentionChange, error) {
	return func(p *model.Project) (model.RetentionChange, error) { return p.SetRetention(scope, periods) }
}

func drop(scope string, signals ...string) func(*model.Project) (model.RetentionChange, error) {
	return func(p *model.Project) (model.RetentionChange, error) { return p.UnsetRetention(scope, signals...) }
}

func TestAChangeOfPeriodsIsOneStepThatWritesTheFileThatStatesThem(t *testing.T) {
	for name, c := range map[string]struct {
		scope, stated, file, key string
		change                   func(*model.Project) (model.RetentionChange, error)
		fields                   []output.Field
	}{
		"every cluster": {"clusters", "", project.File, "observability.retention.clusters", keep("clusters", topology.Retention{"logs": "7d"}),
			[]output.Field{{Name: "logs", Is: output.Known("7d")}}},
		"the hosts, one of two": {"hosts", ", retention: { hosts: { logs: 2y, audit: 1y } }", project.File, "observability.retention.hosts", keep("hosts", topology.Retention{"logs": "1y", "audit": "1y"}),
			[]output.Field{{Name: "logs", Was: output.Known("2y"), Is: output.Known("1y")}}},
		"every period of the hosts": {"hosts", ", retention: { hosts: { logs: 2y, audit: 1y } }", project.File, "observability.retention.hosts", drop("hosts", "audit", "logs"),
			[]output.Field{{Name: "logs", Was: output.Known("2y")}, {Name: "audit", Was: output.Known("1y")}}},
		"one cluster": {"ci", "", ciFile, "telemetry.retention", keep("ci", topology.Retention{"logs": "7d", "metrics": "60d"}),
			[]output.Field{{Name: "metrics", Is: output.Known("60d")}, {Name: "logs", Is: output.Known("7d")}}},
	} {
		t.Run(name, func(t *testing.T) {
			root := sending(t, "[logs]", map[string]string{project.File: "observability: { ingest: { url: https://ingest.example.com }" + c.stated + " }\n" + projectRest})
			before := contents(t, root)
			plan, _, saved := retaining(t, root, c.scope, c.change)
			want := []output.Step{{Name: "Retention for " + c.scope, Number: 1, Changes: []output.Change{
				{Action: output.Update, Kind: output.File, Name: c.file},
				{Action: output.Update, Kind: output.Setting, Name: c.key, Fields: c.fields},
			}}}
			if got := plan.Steps(); !reflect.DeepEqual(got, want) {
				t.Errorf("shows %+v, want %+v", got, want)
			}
			if err := plan.Preview(t.Context()); err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(before, contents(t, root)) {
				t.Error("a file was written before the step ran")
			}
			if err := plan.Execute(t.Context(), nil).Err(); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(saved.Changed, []string{filepath.Join(root, c.file)}) || len(saved.Created)+len(saved.Removed) > 0 {
				t.Errorf("saved %+v", *saved)
			}
		})
	}
}

func TestTheSyncThatAChangeOfPeriodsNames(t *testing.T) {
	push := output.Instruction{Action: "commit and push"}
	inForce := output.Next{{Command: "autark8s cluster sync ci"}, push}
	lgtm := map[string]string{appsOfCI: platformLGTM}
	for name, c := range map[string]struct {
		settings string
		files    map[string]string
		next     output.Next
		says     string
	}{
		"the ingest's cluster":               {toCI, lgtm, inForce, ""},
		"an LGTM beside an ingest elsewhere": {toOutside, lgtm, inForce, ""},
		"no LGTM":                            {toCI, nil, output.Next{push}, NoLGTM},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{project.File: c.settings, entryOfCI: "kind: Kustomization\n"}
			maps.Copy(files, c.files)
			plan, sync, _ := retaining(t, sending(t, "[logs]", files), "ci", keep("ci", topology.Retention{"logs": "7d"}))
			if got := RetentionNext(sync); !slices.Equal(got, c.next) {
				t.Errorf("next is %+v, want %+v", got, c.next)
			}
			var says []string
			for _, m := range plan.Messages() {
				says = append(says, m.Text)
			}
			if strings.Join(says, "\n") != c.says {
				t.Errorf("says %q, want %q", says, c.says)
			}
		})
	}
}

func TestAPeriodThatChangesNothingIsNamedAndNoChange(t *testing.T) {
	root := sending(t, "[logs]", map[string]string{project.File: "observability: { retention: { hosts: { logs: 2y } } }\n" + projectRest})
	for says, change := range map[string]func(*model.Project) (model.RetentionChange, error){
		"hosts: states this period for logs already": keep("hosts", topology.Retention{"logs": "2y"}),
		"hosts: states no period for audit":          drop("hosts", "audit"),
	} {
		plan, _, _ := retaining(t, root, "hosts", change)
		if m := plan.Messages(); plan.Len() != 0 || len(m) != 1 || m[0].Text != says {
			t.Errorf("%d changes and the messages %v, want %q alone", plan.Len(), m, says)
		}
	}
}
