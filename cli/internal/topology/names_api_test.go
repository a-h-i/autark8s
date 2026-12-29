// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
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
		"an escape":          {ClusterKind, "ci", "name: \"o\\x1b[2J\"\n", file + `name is "o\x1b[2J", but the file is ci.yaml: correct the one that is wrong`},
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

// Scenario 12: the Go rule and the three schemas each give the listed answer.
func TestTheNameRuleAndTheSchemasAgree(t *testing.T) {
	allowed := []string{"ci", "a", "a1-b", "a-", strings.Repeat("a", 70)}
	refused := []string{"", "Ci", "1ci", "-ci", "ci_1", "ci.1", "a/b", "é", "a b", " a", "a\n"}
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
		if err := CheckName(ClusterKind, name); (err == nil) != want {
			t.Errorf("the Go rule, %q: %v", name, err)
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
