// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

func TestClusterResolversMovesTheResolversUnderDNS(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, in, want string }{
		{
			"block, with a comment",
			"name: a\n# the resolvers\ndns:\n  # ours\n  primary: 1.1.1.1\n  secondary: 1.0.0.1 # backup\nid: 1\n",
			"name: a\n# the resolvers\ndns:\n  # ours\n  resolvers:\n    primary: 1.1.1.1\n    secondary: 1.0.0.1 # backup\nid: 1\n",
		},
		{
			"block, four spaces, at the end",
			"name: a\ndns:\n    primary: 1.1.1.1\n    secondary: 1.0.0.1",
			"name: a\ndns:\n    resolvers:\n        primary: 1.1.1.1\n        secondary: 1.0.0.1",
		},
		{
			"flow",
			"name: a\ndns: { primary: 1.1.1.1, secondary: 1.0.0.1 } # ours\nid: 1\n",
			"name: a\ndns: { resolvers: { primary: 1.1.1.1, secondary: 1.0.0.1 } } # ours\nid: 1\n",
		},
		{"moved already", "name: a\ndns:\n  resolvers: { primary: 1.1.1.1, secondary: 1.0.0.1 }\n", ""},
		{"no dns", "name: a\nid: 1\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			file := filepath.Join(root, "topology", "clusters", "a.yaml")
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(tc.in), 0o644); err != nil {
				t.Fatal(err)
			}
			changed, err := update.ClusterResolvers{}.Apply(update.Env{Root: root})
			if err != nil {
				t.Fatal(err)
			}
			got, _ := os.ReadFile(file)
			want := tc.want
			if want == "" {
				want = tc.in
				if len(changed) != 0 {
					t.Errorf("changed %v, want nothing", changed)
				}
			} else if len(changed) != 1 || changed[0] != "topology/clusters/a.yaml" {
				t.Errorf("changed %v", changed)
			}
			if string(got) != want {
				t.Errorf("got\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func TestClusterResolversRefusesDNSWithMoreThanTheResolvers(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	file := filepath.Join(root, "topology", "clusters", "a.yaml")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("dns:\n  primary: 1.1.1.1\n  secondary: 1.0.0.1\n  app_zones: [a.example.com]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := update.ClusterResolvers{}.Apply(update.Env{Root: root})
	if err == nil || !strings.Contains(err.Error(), "topology/clusters/a.yaml: dns holds app_zones beside the resolvers") {
		t.Fatalf("got %v", err)
	}
}

func TestClusterResolversLeavesDNSWithNoResolversAlone(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	file := filepath.Join(root, "topology", "clusters", "a.yaml")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	doc := "name: a\ndns:\n  app_zones: [a.example.com]\n  writers:\n    main: someone\n"
	if err := os.WriteFile(file, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := update.ClusterResolvers{}.Apply(update.Env{Root: root})
	if err != nil || len(changed) != 0 {
		t.Fatalf("changed %v, err %v", changed, err)
	}
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != doc {
		t.Errorf("got\n%s\nwant\n%s", got, doc)
	}
}

func TestClusterResolversRefusesAFlowMappingOverSeveralLinesAndKeepsTheFile(t *testing.T) {
	t.Parallel()
	for name, doc := range map[string]string{
		"no brace on its first line":  "dns: { primary: 1.1.1.1,\n  secondary: 1.0.0.1 }\n",
		"a brace in a comment":        "dns: { primary: 1.1.1.1, # }\n  secondary: 1.0.0.1 }\n",
		"a brace in the last comment": "dns: { primary: 1.1.1.1, secondary: 1.0.0.1 # }\n  }\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			file := filepath.Join(root, "topology", "clusters", "a.yaml")
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(doc), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := update.ClusterResolvers{}.Apply(update.Env{Root: root})
			if err == nil || !strings.Contains(err.Error(), "topology/clusters/a.yaml: line 1: dns is a flow mapping over several lines") {
				t.Errorf("error %v, want a refusal", err)
			}
			if got, err := os.ReadFile(file); err != nil || string(got) != doc {
				t.Errorf("the file is now\n%s\nerror %v", got, err)
			}
		})
	}
}
