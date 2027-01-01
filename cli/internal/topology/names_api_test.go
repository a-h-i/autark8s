// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

func TestCheckFileRefusesAnotherNameAndAMissingOne(t *testing.T) {
	const file = "topology/clusters/ci.yaml: "
	for name, tc := range map[string]struct {
		kind      Kind
		name, raw string
		want      string
	}{
		"another name":       {ClusterKind, "ci", "name: other\n", file + "name is other, but the file is ci.yaml: correct the one that is wrong"},
		"no name":            {ClusterKind, "ci", "id: 1\n", file + "it has no name, and the file is ci.yaml: add name: ci"},
		"a null name":        {ClusterKind, "ci", "name:\n", file + "it has no name, and the file is ci.yaml: add name: ci"},
		"an empty file":      {HostKind, "atlas", "", "topology/hosts/atlas.yaml: it has no name, and the file is atlas.yaml: add name: atlas"},
		"a vSwitch's":        {VSwitchKind, "blue", "name: red\n", "topology/vswitches/blue.yaml: name is red, but the file is blue.yaml: correct the one that is wrong"},
		"an escape":          {ClusterKind, "ci", "name: \"o\\x1b[2J\"\n", file + `name is o?[2J, but the file is ci.yaml: correct the one that is wrong`},
		"an empty name":      {ClusterKind, "ci", "name: \"\"\n", file + `name is "", but the file is ci.yaml: correct the one that is wrong`},
		"a list":             {ClusterKind, "ci", "name: [ci]\n", file + "name is not a string, but the file is ci.yaml: correct the one that is wrong"},
		"the name":           {ClusterKind, "ci", "name: ci\n", ""},
		"not YAML":           {ClusterKind, "ci", "name: [", ""},
		"a bad name first":   {ClusterKind, "Ci", "name: other\n", `"Ci" is not a cluster's name: ` + grammar},
		"a bad name, unread": {HostKind, "Atlas", "name: [", `"Atlas" is not a host's name: ` + grammar},
	} {
		got := ""
		if err := CheckFile(tc.kind, tc.name, []byte(tc.raw)); err != nil {
			got = err.Error()
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

var reserved = []string{"all", "ungrouped", "localhost", "host", "hosts", "cluster", "clusters", "vswitch", "vswitches"}

// The Go rule and the three schemas each give the listed answer.
func TestTheNameRuleAndTheSchemasAgree(t *testing.T) {
	allowed := []string{"ci", "a", "a1-b", "hosts-east", "a-", strings.Repeat("a", 70)}
	refused := []string{"", "Ci", "1ci", "-ci", "ci_1", "ci.1", "a/b", "é", "a b", " a", "a\n"}
	refused = append(refused, reserved...)
	for _, kind := range []string{"host", "cluster", "vswitch"} {
		s, err := schema(kind, "name")()
		if err != nil {
			t.Fatal(err)
		}
		for name, want := range answers(allowed, refused) {
			value, err := yaml.Marshal(map[string]string{"name": name})
			if err != nil {
				t.Fatal(err)
			}
			var doc any
			if err := yaml.Unmarshal(value, &doc); err != nil {
				t.Fatal(err)
			}
			if err := s.Validate(doc); (err == nil) != want {
				t.Errorf("the %s schema, %q: %v", kind, name, err)
			}
		}
	}
	for name, want := range answers(allowed, refused) {
		for _, kind := range []Kind{HostKind, ClusterKind, VSwitchKind} {
			if err := CheckName(kind, name); (err == nil) != want {
				t.Errorf("the Go rule for a %s, %q: %v", kind, name, err)
			}
		}
	}
}

// The two places of the project schema that hold a cluster's name, each alone in an otherwise valid file.
func TestTheNameRuleAndTheProjectSchemaAgree(t *testing.T) {
	long := strings.Repeat("a", 70)
	allowed := []string{"ci", "a", "a1-b", "hosts-east", "a-", long}
	refused := []string{"", "Ci", "1ci", "-ci", "ci_1", "ci.1", "a/b", "é", "a b", " a", "a\n"}
	refused = append(refused, reserved...)
	s, err := schema("project")()
	if err != nil {
		t.Fatal(err)
	}
	passes := func(value any) error {
		raw, err := yaml.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var doc any
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		return s.Validate(doc)
	}
	ingest := func(name string) any {
		return map[string]any{"observability": map[string]any{"ingest": map[string]any{"cluster": name}}}
	}
	for name, want := range answers(allowed, refused) {
		if err := passes(map[string]any{"clusters": map[string]any{name: map[string]any{}}}); (err == nil) != want {
			t.Errorf("a key of clusters, %q: %v", name, err)
		}
	}
	allowed = []string{"ci", "a", "a1-b", strings.Repeat("a", 63)}
	refused = append(refused, "a-", long, strings.Repeat("a", 64))
	for name, want := range answers(allowed, refused) {
		if err := passes(ingest(name)); (err == nil) != want {
			t.Errorf("the ingest's cluster, %q: %v", name, err)
		}
		if err := CheckIngestName(name); (err == nil) != want {
			t.Errorf("the Go rule of the ingest, %q: %v", name, err)
		}
	}
}

func TestValidateSaysWhichNamesOfTheSettingsAreBad(t *testing.T) {
	const (
		rule  = " is not a cluster's name: lower-case letters, digits and dashes, starting with a letter"
		taken = " is a reserved name, which no cluster can have: give the cluster another name and update its references"
		key   = "; if this is a stray key and no cluster runs under it, correct or remove it by hand"
		other = "; name another with `autark8s observability set --cluster <name> [--url <url>]`, or, if no cluster needs Alloy or LGTM, drop the ingest with `autark8s observability unset`"
		head  = "autark8s.yaml:\n"
	)
	keyLine := "  - clusters.1ci: \"1ci\"" + rule + key
	ingestLine := "  - observability.ingest.cluster: \"1ci\"" + rule + other
	for name, c := range map[string]struct{ raw, want string }{
		"a key":     {"clusters: { 1ci: {} }\n", head + keyLine},
		"an ingest": {"observability: { ingest: { cluster: 1ci } }\n", head + ingestLine},
		"both, and another fault": {
			"clusters: { 1ci: {}, ok: {} }\nobservability: { ingest: { cluster: 1ci } }\ndns: { infra: { zone: a.example.com, colour: red } }\n",
			head + "  - at '/dns/infra': additional properties 'colour' not allowed\n" + keyLine + "\n" + ingestLine,
		},
		"a name that is not plain": {
			"clusters: { 1 ci: {} }\nobservability: { ingest: { cluster: 1 ci } }\n",
			head + "  - clusters.<key>: \"<key>\"" + rule + key + "\n  - observability.ingest.cluster: \"<key>\"" + rule + other,
		},
		"an empty name of the ingest": {
			"observability: { ingest: { cluster: '' } }\n",
			head + "  - observability.ingest.cluster: must be a string that is not empty; correct it by hand",
		},
		"a reserved name in both": {
			"clusters: { all: {} }\nobservability: { ingest: { cluster: all } }\n",
			head + "  - clusters.all: \"all\"" + taken + key + "\n  - observability.ingest.cluster: \"all\"" + taken + other,
		},
		"two names that are not plain": {
			"clusters: { a b: {}, c d: {} }\n",
			head + "  - clusters.<key>: \"<key>\"" + rule + key + "\n  - clusters.<key>: \"<key>\"" + rule + key,
		},
		"a name of the ingest that ends in a dash": {
			"observability: { ingest: { cluster: mon- } }\n",
			head + "  - observability.ingest.cluster: \"mon-\" can't be the ingest: its default address starts with the cluster's name, and a part of a host name has at most 63 characters and ends in a letter or a digit" + other,
		},
	} {
		got := ""
		if _, err := Validate("autark8s.yaml", []byte(c.raw)); err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
	}
}

func answers(allowed, refused []string) map[string]bool {
	all := map[string]bool{}
	for _, n := range allowed {
		all[n] = true
	}
	for _, n := range refused {
		all[n] = false
	}
	return all
}
