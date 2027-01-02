// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func setLogs(scope, period string) func(*Project) (RetentionChange, error) {
	return func(p *Project) (RetentionChange, error) {
		return p.SetRetention(scope, topology.Retention{"logs": period})
	}
}

func unsetLogs(scope string) func(*Project) (RetentionChange, error) {
	return func(p *Project) (RetentionChange, error) { return p.UnsetRetention(scope, "logs") }
}

func saveRetention(c RetentionChange) (Saved, error) {
	if c.Cluster != nil {
		return c.Cluster.Save()
	}
	return c.Settings.SaveFile()
}

func TestAChangedPeriodLeavesTheRestOfTheProjectFile(t *testing.T) {
	const ingest = "observability:\n  ingest: {cluster: ci}\n"
	for name, c := range map[string]struct {
		was    string
		change func(*Project) (RetentionChange, error)
		want   string
	}{
		"the first period":               {ingest, setLogs("hosts", "2y"), ingest + "  retention:\n    hosts:\n      logs: 2y\n"},
		"a project without the section":  {"# mine\nrepo: {}\n", setLogs("clusters", "60d"), "# mine\nrepo: {}\nobservability:\n  retention:\n    clusters:\n      logs: 60d\n"},
		"another period":                 {ingest + "  retention:\n    clusters:\n      logs: 7d # why\n      audit: 2y # law\n", setLogs("clusters", "60d"), ingest + "  retention:\n    clusters:\n      logs: 60d # why\n      audit: 2y # law\n"},
		"the last period of the hosts":   {ingest + "  retention:\n    hosts: {logs: 2y}\n    clusters: {logs: 7d}\n", unsetLogs("hosts"), ingest + "  retention:\n    clusters: {logs: 7d}\n"},
		"the last period of the project": {ingest + "  retention:\n    hosts: {logs: 2y}\n", unsetLogs("hosts"), ingest},
		"the last of the section":        {"# mine\nrepo: {}\nobservability:\n  retention:\n    clusters: {logs: 7d}\n", unsetLogs("clusters"), "# mine\nrepo: {}\n"},
		"a period that is not stated":    {"observability: {  retention: { } }\n", unsetLogs("clusters"), "observability: {  retention: { } }\n"},
		"a period that is stated":        {"observability: {  retention: { clusters: { logs: '60d' } } }\n", setLogs("clusters", "60d"), "observability: {  retention: { clusters: { logs: '60d' } } }\n"},
	} {
		t.Run(name, func(t *testing.T) {
			root := clusterProject(t, "")
			file := filepath.Join(root, "autark8s.yaml")
			if err := os.WriteFile(file, []byte(c.was), 0o644); err != nil {
				t.Fatal(err)
			}
			change, err := c.change(Open(root))
			if err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(file); string(got) != c.was {
				t.Fatal("the change was written before it was saved")
			}
			if _, err := saveRetention(change); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(file); string(got) != c.want {
				t.Errorf("the file is\n%s\nwant\n%s", got, c.want)
			}
		})
	}
}

func TestTheLastPeriodOfAClusterTakesItsEmptySectionsOut(t *testing.T) {
	for states, want := range map[string]any{
		"telemetry: { retention: { logs: 7d } }\n":                     nil,
		"telemetry: { signals: [], retention: { logs: 7d } }\n":        map[string]any{"signals": []any{}},
		"telemetry: { retention: { logs: 7d, metrics: 14d } }\n":       map[string]any{"retention": map[string]any{"metrics": "14d"}},
		"telemetry: { signals: [logs], retention: { logs: 7d } } #x\n": map[string]any{"signals": []any{"logs"}},
	} {
		root := clusterProject(t, states)
		change, err := Open(root).UnsetRetention("ci", "logs")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := saveRetention(change); err != nil {
			t.Fatal(err)
		}
		if got := fileData(t, root, ciFile)["telemetry"]; !reflect.DeepEqual(got, want) {
			t.Errorf("%s leaves %v, want %v", states, got, want)
		}
	}
}

func TestTheWordClustersNeverMeansAClusterOfThatName(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*Project) (RetentionChange, error)
		want   []string
	}{
		"set":   {setLogs("clusters", "60d"), []string{"autark8s.yaml"}},
		"unset": {unsetLogs("clusters"), nil},
	} {
		root := clusterProject(t, "")
		if err := os.WriteFile(filepath.Join(root, "autark8s.yaml"), []byte("repo: {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		named := "name: clusters\ntelemetry: { retention: { logs: 7d } }\n"
		if err := os.WriteFile(topology.ClusterFile(root, topology.AllClusters), []byte(named), 0o644); err != nil {
			t.Fatal(err)
		}
		change, err := c.change(Open(root))
		if err != nil {
			t.Fatal(err)
		}
		saved, err := saveRetention(change)
		var got []string
		for _, path := range saved.Changed {
			got = append(got, filepath.Base(path))
		}
		if err != nil || !slices.Equal(got, c.want) || len(saved.Created)+len(saved.Removed) > 0 {
			t.Errorf("%s saves %+v, want a change of %v: %v", name, saved, c.want, err)
		}
	}
}

func TestAPeriodThatAnotherScopeReadsTooIsRefused(t *testing.T) {
	root := clusterProject(t, "")
	shared := "observability: {retention: {clusters: &p {logs: 40d}, hosts: *p}}\n"
	if err := os.WriteFile(filepath.Join(root, "autark8s.yaml"), []byte(shared), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Project) (RetentionChange, error){
		"set the clusters'": setLogs("clusters", "60d"), "set the hosts'": setLogs("hosts", "60d"), "unset the hosts'": unsetLogs("hosts"),
	} {
		if _, err := change(Open(root)); err == nil || !strings.Contains(err.Error(), "autark8s.yaml: cannot change a value that an alias") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
