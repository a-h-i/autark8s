// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"maps"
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
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

var (
	outside = project.Ingest{URL: "https://ingest.example.com"}
	inCI    = project.Ingest{Cluster: "ci"}
)

// usedBy is what the ingest concerns in the project at root, whose cluster is ci.
func usedBy(t *testing.T, root string, ingest project.Ingest, hosts ...string) IngestUse {
	t.Helper()
	c, err := model.Open(root).Cluster("ci")
	if err != nil {
		t.Fatal(err)
	}
	ci, err := c.Read("telemetry")
	if err != nil {
		t.Fatal(err)
	}
	return IngestUse{Root: root, Ingest: ingest, Clusters: []topology.Cluster{ci}, Hosts: hosts}
}

// statesNoSignals takes what ci sends out of its topology file.
func statesNoSignals(t *testing.T, root string) {
	t.Helper()
	path := filepath.Join(root, ciFile)
	stated, _, _ := strings.Cut(contents(t, root)[ciFile], "telemetry:")
	if err := os.WriteFile(path, []byte(stated), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWhatIsLeftOnceTheIngestIsStated(t *testing.T) {
	push := output.Instruction{Action: "commit and push"}
	password := map[string]string{project.HostsSecrets: "alloy_ingest_password: ENC[x]\n"}
	for name, c := range map[string]struct {
		signals  string
		files    map[string]string
		from, to project.Ingest
		hosts    []string
		said     []string
		next     output.Next
	}{
		"the ingest sends too, and is named once": {"[logs]", nil, outside, inCI, []string{"host-1", "host-2"}, nil,
			output.Next{{Command: "autark8s cluster sync ci"}, push, {Command: "autark8s host configure host-1 host-2", Condition: "once Flux has applied it"}}},
		"a cluster that is not there yet": {"[logs]", nil, outside, project.Ingest{Cluster: "later"}, nil, nil,
			output.Next{{Command: "autark8s cluster add later"}, {Command: "autark8s cluster sync ci"}, push}},
		"an address, with a password for the hosts": {"[logs]", password, inCI, outside, []string{"host-1"}, nil,
			output.Next{{Command: "autark8s cluster sync ci"}, push, {Command: "autark8s host configure host-1"}}},
		"an address, and hosts without a password": {"[logs]", nil, inCI, outside, []string{"host-1"}, []string{"make the password the hosts send with"},
			output.Next{{Command: "autark8s cluster sync ci"}, push, {Command: "autark8s host configure host-1"}}},
		"away from a cluster with LGTM and no signals": {"[]", map[string]string{appsOfCI: platformLGTM}, inCI, outside, nil, []string{"ci still runs LGTM, under the new address, and is not the ingest: "},
			output.Next{{Command: "autark8s cluster sync ci"}, push}},
		"a cluster that states no signals": {"", nil, outside, inCI, nil, []string{"ci states no signals and sends nothing: autark8s cluster signal add ci <signal>"},
			output.Next{{Command: "autark8s cluster sync ci"}, push}},
		"none": {"[]", nil, outside, project.Ingest{}, nil, nil,
			output.Next{{Command: "autark8s cluster sync ci"}, push}},
	} {
		t.Run(name, func(t *testing.T) {
			root := sending(t, c.signals, c.files)
			if c.signals == "" {
				statesNoSignals(t, root)
			}
			next, err := IngestNext(c.from, usedBy(t, root, c.to, c.hosts...))
			if err != nil {
				t.Fatal(err)
			}
			last := len(next) - 1
			if !reflect.DeepEqual(next[last], c.next) {
				t.Errorf("next is %+v, want %+v", next[last], c.next)
			}
			if !slices.EqualFunc(next[:last], c.said, func(p output.Part, want string) bool {
				m, ok := p.(output.Message)
				return ok && strings.HasPrefix(m.Text, want)
			}) {
				t.Errorf("says %+v, want %q", next[:last], c.said)
			}
		})
	}
}

func TestAClusterMadeTheIngestIsWarnedOfWhenSelfSignedIsItsDefault(t *testing.T) {
	own := project.Ingest{Cluster: "ci", URL: "https://own.example.com"}
	for name, c := range map[string]struct {
		was, to project.Ingest
		issuer  string
		warns   bool
	}{
		"made the ingest":               {outside, inCI, "selfsigned", true},
		"made it, with another default": {outside, inCI, "company-ca", false},
		"the ingest already":            {inCI, inCI, "selfsigned", false},
		"a new address of the ingest":   {inCI, own, "selfsigned", false},
	} {
		t.Run(name, func(t *testing.T) {
			root := sending(t, "[logs]", nil)
			settings, err := model.Open(root).Settings()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := settings.SetIngest(c.was); err != nil {
				t.Fatal(err)
			}
			if _, err := settings.SaveFile(); err != nil {
				t.Fatal(err)
			}
			if settings, err = model.Open(root).Settings(); err != nil {
				t.Fatal(err)
			}
			change, err := settings.SetIngest(c.to)
			if err != nil {
				t.Fatal(err)
			}
			use := usedBy(t, root, c.to)
			use.Issuer = c.issuer
			plan, err := syncplan.New(Ingest(settings, change, use, model.Resent{}, func(model.Saved) {}))
			if err != nil {
				t.Fatal(err)
			}
			warned := slices.ContainsFunc(plan.Messages(), func(m syncplan.Message) bool {
				return m.Warning && strings.HasPrefix(m.Text, "selfsigned is the default issuer of ci, which receives the telemetry: ")
			})
			if warned != c.warns {
				t.Errorf("warns: %v, want %v: %+v", warned, c.warns, plan.Messages())
			}
		})
	}
}

func TestAnIngestThatTakesWhatAClusterNeedsIsRefusedAndWritesNothing(t *testing.T) {
	root := sending(t, "[logs]", map[string]string{appsOfCI: platformLGTM, entryOfCI: "kind: Kustomization\n"})
	settings, err := model.Open(root).Settings()
	if err != nil {
		t.Fatal(err)
	}
	change, err := settings.UnsetIngest()
	if err != nil {
		t.Fatal(err)
	}
	before := contents(t, root)
	plan, err := syncplan.New(Ingest(settings, change, usedBy(t, root, project.Ingest{}), model.Resent{}, func(model.Saved) { t.Error("saved") }))
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.Preview(t.Context()); err == nil || !strings.Contains(err.Error(), "the cluster ci runs LGTM,") {
		t.Errorf("got %v", err)
	}
	if !maps.Equal(before, contents(t, root)) {
		t.Error("a file changed")
	}
}
