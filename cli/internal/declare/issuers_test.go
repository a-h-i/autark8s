// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package declare

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/effects"
	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/output"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

// running is a project that declares letsencrypt-dns01 and company-ca, whose cluster ci states the certificates.
func running(t *testing.T, certificates string) string {
	t.Helper()
	root := sending(t, "[logs]", nil)
	all := contents(t, root)
	all["autark8s.yaml"] += "certificates:\n  issuers:\n" +
		"    letsencrypt-dns01: { acme: { server: https://acme-v02.api.letsencrypt.org/directory, challenge: dns01 } }\n" +
		"    company-ca: { acme: { server: https://acme.example.com/directory, challenge: dns01 } }\n"
	if certificates != "" {
		all[ciFile] += "certificates: " + certificates + "\n"
	}
	return sending(t, "[logs]", all)
}

func addIssuers(names ...string) func(*model.Cluster) (model.IssuerChange, error) {
	return func(c *model.Cluster) (model.IssuerChange, error) { return c.AddIssuers(names...) }
}

func removeIssuers(names ...string) func(*model.Cluster) (model.IssuerChange, error) {
	return func(c *model.Cluster) (model.IssuerChange, error) { return c.RemoveIssuers(names...) }
}

func defaultIssuer(name string) func(*model.Cluster) (model.IssuerChange, error) {
	return func(c *model.Cluster) (model.IssuerChange, error) { return c.SetDefaultIssuer(name) }
}

func TestAChangeOfIssuersIsOneStepThatWritesTheTopologyFileAlone(t *testing.T) {
	for name, c := range map[string]struct {
		was           string
		change        func(*model.Cluster) (model.IssuerChange, error)
		member        output.Field
		defaultChange []output.Change
	}{
		"one more":             {"{ issuers: [letsencrypt-dns01] }", addIssuers("selfsigned"), output.Field{Is: output.Known("selfsigned")}, []output.Change{issuerSetting(output.Value{}, "letsencrypt-dns01")}},
		"the first of a list":  {"{ issuers: [] }", addIssuers("selfsigned"), output.Field{Is: output.Known("selfsigned")}, nil},
		"the first of no list": {"", addIssuers("company-ca"), output.Field{Is: output.Known("company-ca")}, nil},
		"the last":             {"{ issuers: [selfsigned] }", removeIssuers("selfsigned"), output.Field{Was: output.Known("selfsigned")}, nil},
		"one not declared":     {"{ issuers: [gone, selfsigned] }", removeIssuers("gone"), output.Field{Was: output.Known("gone")}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			root := running(t, c.was)
			before := contents(t, root)
			p, _ := planOf(t, root, Issuers, c.change)
			want := []output.Change{topologyUpdate, {Action: output.Update, Kind: output.List, Name: "certificates.issuers", Fields: []output.Field{c.member}}}
			wantChanges(t, p, append(want, c.defaultChange...)...)
			if err := p.Preview(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := p.Execute(t.Context(), nil).Err(); err != nil {
				t.Fatal(err)
			}
			after := contents(t, root)
			if after[ciFile] == before[ciFile] {
				t.Error("the topology file is as it was")
			}
			delete(before, ciFile)
			delete(after, ciFile)
			if !maps.Equal(before, after) {
				t.Error("a file beside the topology file changed")
			}
		})
	}
}

func TestTheDefaultThatAChangeOfIssuersLeaves(t *testing.T) {
	const several = "ci lists several issuers and states no default, which apps that use `${CLUSTER_ISSUER}` need: choose one with `autark8s cluster issuer default ci <issuer>`"
	for name, c := range map[string]struct {
		was    string
		change func(*model.Cluster) (model.IssuerChange, error)
		stated string
		says   []string
	}{
		"the first":                        {"", addIssuers("selfsigned"), "", nil},
		"two at once":                      {"", addIssuers("selfsigned", "company-ca"), "", []string{several}},
		"a second":                         {"{ issuers: [company-ca] }", addIssuers("selfsigned"), "company-ca", []string{"company-ca stays the default issuer of ci: certificates.default_issuer states it now"}},
		"a second, beside a default":       {"{ issuers: [company-ca], default_issuer: ours }", addIssuers("selfsigned"), "ours", nil},
		"back to one, none stated":         {"{ issuers: [company-ca, selfsigned] }", removeIssuers("company-ca"), "", nil},
		"the default goes, one is left":    {"{ issuers: [company-ca, selfsigned], default_issuer: company-ca }", removeIssuers("company-ca"), "", []string{"certificates.default_issuer named company-ca and goes: selfsigned is the only issuer of ci, and so the default"}},
		"the default goes, none is left":   {"{ issuers: [company-ca], default_issuer: company-ca }", removeIssuers("company-ca"), "", []string{"certificates.default_issuer named company-ca and goes: ci has no default issuer"}},
		"another than the default goes":    {"{ issuers: [company-ca, selfsigned], default_issuer: company-ca }", removeIssuers("selfsigned"), "company-ca", nil},
		"a default of the adopter's own":   {"{ issuers: [company-ca], default_issuer: ours }", removeIssuers("company-ca"), "ours", nil},
		"nothing, with several already":    {"{ issuers: [company-ca, selfsigned] }", addIssuers("selfsigned"), "", []string{"ci lists selfsigned already"}},
		"one that is declared, not listed": {"{ issuers: [selfsigned] }", removeIssuers("company-ca"), "", []string{"ci does not list company-ca"}},
	} {
		t.Run(name, func(t *testing.T) {
			root := running(t, c.was)
			p, _ := planOf(t, root, Issuers, c.change)
			wantInformation(t, p, c.says)
			wantDefault(t, root, p, c.stated)
		})
	}
}

func TestTheDefaultIssuerIsStatedByItself(t *testing.T) {
	for name, c := range map[string]struct {
		was, issuer string
		previous    output.Value
		says        []string
	}{
		"among several":        {"{ issuers: [company-ca, selfsigned], default_issuer: company-ca }", "selfsigned", output.Known("company-ca"), nil},
		"stated already":       {"{ issuers: [selfsigned], default_issuer: selfsigned }", "selfsigned", output.Known("selfsigned"), []string{"selfsigned is the default issuer of ci already"}},
		"of the adopter's own": {"", "ours", output.Value{}, []string{"ci does not list ours: it has to be a ClusterIssuer of your own. `autark8s check` looks for it"}},
		"declared, not listed": {"{ issuers: [selfsigned] }", "company-ca", output.Value{}, []string{"ci does not list company-ca: add it with `autark8s cluster issuer add ci company-ca`, or run a ClusterIssuer of your own with that name. `autark8s check` looks for it"}},
	} {
		t.Run(name, func(t *testing.T) {
			root := running(t, c.was)
			p, _ := planOf(t, root, DefaultIssuer, defaultIssuer(c.issuer))
			if c.previous != output.Known(c.issuer) {
				wantChanges(t, p, topologyUpdate, issuerSetting(c.previous, c.issuer))
			} else if p.Len() != 0 {
				t.Errorf("got %d steps, want none", p.Len())
			}
			wantInformation(t, p, c.says)
			wantDefault(t, root, p, c.issuer)
		})
	}
}

// wantInformation fails unless the plan says these lines, none of them a warning.
func wantInformation(t *testing.T, p syncplan.Plan, want []string) {
	t.Helper()
	var says []string
	for _, m := range p.Messages() {
		if m.Warning {
			t.Errorf("%q is no information", m.Text)
		}
		says = append(says, m.Shown()...)
	}
	if !slices.Equal(says, want) {
		t.Errorf("says %q, want %q", says, want)
	}
}

// wantDefault carries the plan out and fails unless ci's file then states the default.
func wantDefault(t *testing.T, root string, p syncplan.Plan, want string) {
	t.Helper()
	if err := p.Preview(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := p.Execute(t.Context(), nil).Err(); err != nil {
		t.Fatal(err)
	}
	ci, err := model.Open(root).WholeCluster("ci")
	if err != nil {
		t.Fatal(err)
	}
	file, err := ci.Read("certificates")
	if err != nil {
		t.Fatal(err)
	}
	if got := file.StatedIssuer(); got != want {
		t.Errorf("states %q as the default, want %q", got, want)
	}
}

func TestTheDefaultOfSeveralIssuersDoesNotGo(t *testing.T) {
	ci, err := model.Open(running(t, "{ issuers: [letsencrypt-dns01, company-ca, selfsigned], default_issuer: company-ca }")).WholeCluster("ci")
	if err != nil {
		t.Fatal(err)
	}
	_, err = ci.RemoveIssuers("company-ca")
	want := "company-ca is the default issuer of ci, which would still list letsencrypt-dns01, selfsigned: choose another default first, with `autark8s cluster issuer default ci <issuer>`"
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

func TestSelfSignedAsTheDefaultOfTheIngestsClusterIsWarnedOf(t *testing.T) {
	for name, c := range map[string]struct {
		ingest, was string
		state       func(*model.Cluster, model.IssuerChange, *model.Resolved, func(model.Saved)) syncplan.Part
		change      func(*model.Cluster) (model.IssuerChange, error)
		warns       bool
	}{
		"stated":                  {"ci", "{ issuers: [company-ca, selfsigned], default_issuer: company-ca }", DefaultIssuer, defaultIssuer("selfsigned"), true},
		"the first":               {"ci", "", Issuers, addIssuers("selfsigned"), true},
		"left alone":              {"ci", "{ issuers: [company-ca, selfsigned], default_issuer: company-ca }", Issuers, removeIssuers("company-ca"), true},
		"beside a stated default": {"ci", "{ issuers: [company-ca], default_issuer: company-ca }", Issuers, addIssuers("selfsigned"), false},
		"stated, as it was":       {"ci", "{ issuers: [selfsigned] }", DefaultIssuer, defaultIssuer("selfsigned"), false},
		"of another cluster":      {"prod", "", Issuers, addIssuers("selfsigned"), false},
	} {
		t.Run(name, func(t *testing.T) {
			root := running(t, c.was)
			settings := contents(t, root)["autark8s.yaml"]
			settings = strings.Replace(settings, "ingest: {", "ingest: { cluster: "+c.ingest+",", 1)
			if err := os.WriteFile(filepath.Join(root, "autark8s.yaml"), []byte(settings), 0o644); err != nil {
				t.Fatal(err)
			}
			p, _ := planOf(t, root, c.state, c.change)
			warned := slices.ContainsFunc(p.Messages(), func(m syncplan.Message) bool {
				return m.Warning && m.Text == effects.SelfSignedIngest("ci", false)
			})
			if warned != c.warns {
				t.Errorf("warns: %v, want %v: %+v", warned, c.warns, p.Messages())
			}
		})
	}
}

func TestAnIssuerTheProjectDoesNotHaveIsRefused(t *testing.T) {
	const there = " is neither selfsigned nor declared under certificates.issuers in autark8s.yaml, which declares company-ca, letsencrypt-dns01"
	for name, c := range map[string]struct {
		was    string
		change func(*model.Cluster) (model.IssuerChange, error)
		want   string
	}{
		"added":                {"{ issuers: [] }", addIssuers("letsencrypt"), "letsencrypt" + there},
		"no name of an issuer": {"{ issuers: [] }", addIssuers("SelfSigned"), "SelfSigned" + there},
		"removed, not listed":  {"{ issuers: [selfsigned] }", removeIssuers("letsencrypt"), "letsencrypt" + there},
	} {
		ci, err := model.Open(running(t, c.was)).WholeCluster("ci")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.change(ci); err == nil || err.Error() != c.want {
			t.Errorf("%s: got %v, want %s", name, err, c.want)
		}
	}
	p, _ := planOf(t, running(t, "{ issuers: [gone] }"), Issuers, addIssuers("selfsigned"))
	if err, want := p.Preview(t.Context()), ciFile+": certificates.issuers: gone"+there; err == nil || err.Error() != want {
		t.Errorf("one listed already: got %v, want %s", err, want)
	}
}

func issuerSetting(was output.Value, name string) output.Change {
	return output.Change{Action: output.Update, Kind: output.Setting, Name: "certificates", Fields: []output.Field{{Name: "default_issuer", Was: was, Is: output.Known(name)}}}
}
