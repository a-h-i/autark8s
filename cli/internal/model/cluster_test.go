// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

const (
	ciFile        = "topology/clusters/ci.yaml"
	ciControllers = "kubernetes/ci/controllers/kustomization.yaml"
	ciConfigs     = "kubernetes/ci/configs/kustomization.yaml"
	ciEntry       = "kubernetes/ci/ci.autark8s.yaml"
)

// clusterProject is a project with the cluster ci, whose topology file ends in topology.
func clusterProject(t *testing.T, topology string) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, root, ciFile, cluster("ci")+topology)
	writeFile(t, root, ciControllers, "kind: Kustomization\nresources: [ours]\n")
	writeFile(t, root, ciConfigs, "kind: Kustomization\nresources: []\n")
	writeFile(t, root, ciEntry, "kind: OCIRepository\n---\nkind: Kustomization\nspec: { path: ./x }\n")
	return root
}

func openCluster(t *testing.T, root string) *Cluster {
	t.Helper()
	c, err := Open(root).Cluster("ci")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// files is the text of every file of the project, by its path in it.
func files(t *testing.T, root string) map[string]string {
	t.Helper()
	texts := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		rel, _ := filepath.Rel(root, path)
		texts[rel] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return texts
}

// fileData is the content of a file of the project with one YAML document.
func fileData(t *testing.T, root, path string) map[string]any {
	t.Helper()
	var content map[string]any
	if err := yaml.Unmarshal([]byte(files(t, root)[path]), &content); err != nil {
		t.Fatal(err)
	}
	return content
}

func TestSignalsAreChangedInMemoryAndSavedOnce(t *testing.T) {
	root := clusterProject(t, "telemetry: { signals: [traces, logs] }\n")
	want := fileData(t, root, ciFile)
	want["telemetry"] = map[string]any{"signals": []any{"logs", "metrics"}}
	before := files(t, root)
	c := openCluster(t, root)
	added, err := c.AddSignals("metrics", "logs", "metrics")
	if err != nil {
		t.Fatal(err)
	}
	if want := (SignalChange{Was: []string{"logs", "traces"}, Is: []string{"metrics", "logs", "traces"}, Changed: []string{"metrics"}, NoChange: []string{"logs"}}); !reflect.DeepEqual(added, want) {
		t.Errorf("added %+v, want %+v", added, want)
	}
	removed, err := c.RemoveSignals("traces", "audit")
	if err != nil {
		t.Fatal(err)
	}
	if want := (SignalChange{Was: added.Is, Is: []string{"metrics", "logs"}, Changed: []string{"traces"}, NoChange: []string{"audit"}}); !reflect.DeepEqual(removed, want) {
		t.Errorf("removed %+v, want %+v", removed, want)
	}
	if !maps.Equal(before, files(t, root)) {
		t.Fatal("a change was written before it was saved")
	}
	saved, err := c.Save()
	if err != nil || !reflect.DeepEqual(saved, Saved{Changed: []string{filepath.Join(root, ciFile)}}) {
		t.Errorf("saved %+v, %v", saved, err)
	}
	if got := fileData(t, root, ciFile); !reflect.DeepEqual(got, want) {
		t.Errorf("the file holds %v, want %v", got, want)
	}
}

func TestTheLastSignalLeavesAnEmptyListAndTheFirstMakesOne(t *testing.T) {
	root := clusterProject(t, "")
	for _, step := range []struct {
		change func(*Cluster) (SignalChange, error)
		want   []any
	}{
		{func(c *Cluster) (SignalChange, error) { return c.AddSignals("logs") }, []any{"logs"}},
		{func(c *Cluster) (SignalChange, error) { return c.RemoveSignals("logs") }, []any{}},
	} {
		c := openCluster(t, root)
		if _, err := step.change(c); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Save(); err != nil {
			t.Fatal(err)
		}
		if got := fileData(t, root, ciFile)["telemetry"]; !reflect.DeepEqual(got, map[string]any{"signals": step.want}) {
			t.Errorf("telemetry is %v, want the signals %v", got, step.want)
		}
	}
}

func TestSignalsAnAliasReadsAreNotChanged(t *testing.T) {
	root := clusterProject(t, "telemetry: { signals: &sent [logs, metrics] }\ncertificates: { issuers: *sent }\n")
	c := openCluster(t, root)
	want := ciFile + ": cannot change a value that an alias or a merge also reads"
	if _, err := c.RemoveSignals("logs"); err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

func TestASignalThatIsNoPlainTextRefusesTheCluster(t *testing.T) {
	root := clusterProject(t, "telemetry: { signals: [metrics, !!binary bG9ncw==, audit] }\n")
	_, err := Open(root).Cluster("ci")
	if err == nil || !strings.Contains(err.Error(), ciFile+": line ") {
		t.Errorf("got %v, want a refusal with the line", err)
	}
}

func TestASaveWithNothingToWriteRefusesAChangedTopologyFile(t *testing.T) {
	root := clusterProject(t, "telemetry: { signals: [logs] }\n")
	c := openCluster(t, root)
	if _, err := c.AddSignals("logs"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, ciFile, cluster("ci"))
	if _, err := c.Save(); err == nil || !strings.HasPrefix(err.Error(), filepath.Join(root, ciFile)+" changed during operation") {
		t.Errorf("got %v", err)
	}
}

func TestAnUnknownFieldRefusesTheSaveOfTheTopologyFile(t *testing.T) {
	root := clusterProject(t, "telemetri: {}\n")
	before := files(t, root)
	c := openCluster(t, root)
	if _, err := c.AddSignals("logs"); err != nil {
		t.Fatal(err)
	}
	want := ciFile + ":\n  - at '': additional properties 'telemetri' not allowed"
	if _, err := c.Save(); err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
	if !maps.Equal(before, files(t, root)) {
		t.Error("a refused save wrote a file")
	}
}

func TestASecondComponentBuildsOnTheFirstBeforeTheSave(t *testing.T) {
	root := clusterProject(t, "")
	writeFile(t, root, ciFile, strings.Replace(cluster("ci"), "host: a}", "host: a, data_disks: {data: {gib: 10}}}", 1))
	before := files(t, root)
	c := openCluster(t, root)
	if _, err := c.AddComponent("infra:openbao"); err == nil || err.Error() != "infra:openbao needs infra:external-secrets: add it to ci first" {
		t.Errorf("without external-secrets: %v", err)
	}
	for _, name := range []string{"infra:external-secrets", "infra:openbao", "infra:openbao"} {
		if _, err := c.AddComponent(name); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if !maps.Equal(before, files(t, root)) {
		t.Fatal("a component was written before the save")
	}
	saved, err := c.Save()
	if err != nil {
		t.Fatal(err)
	}
	if want := []any{"ours", "../../autark8s/controllers/external-secrets", "openbao"}; !reflect.DeepEqual(fileData(t, root, ciControllers)["resources"], want) {
		t.Errorf("the controllers are %v, want %v", fileData(t, root, ciControllers)["resources"], want)
	}
	starter := filepath.Join(root, "kubernetes/ci/controllers/openbao/kustomization.yaml")
	if !slices.Contains(saved.Created, starter) || len(slices.Compact(slices.Clone(saved.Created))) != len(saved.Created) {
		t.Errorf("created %v, want each file once, with %s", saved.Created, starter)
	}
}

func TestAFluxEntryThatCannotTakeItsComponentLeavesNothingWritten(t *testing.T) {
	root := clusterProject(t, "")
	writeFile(t, root, ciEntry, "kind: OCIRepository\n")
	before := files(t, root)
	_, err := openCluster(t, root).AddComponent("infra:image-automation")
	if want := filepath.Join(root, ciEntry) + " has no Kustomization with a spec"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
	if !maps.Equal(before, files(t, root)) {
		t.Error("a refused component wrote a file")
	}
}

func TestASaveRefusesWhatChangedSinceItWasRead(t *testing.T) {
	for path, text := range map[string]string{
		ciFile:                              cluster("ci") + "max_pods: 100\n",
		ciConfigs:                           "kind: Kustomization\nresources: [mine]\n",
		"talos/ci/patches/all/sysctls.yaml": "mine\n",
	} {
		root := clusterProject(t, "")
		c := openCluster(t, root)
		if _, err := c.AddComponent("infra:cloudnative-pg"); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"first", "sysctls"} {
			if err := c.AddPatch(project.Patch{Name: name}); err != nil {
				t.Fatal(err)
			}
		}
		writeFile(t, root, path, text)
		before := files(t, root)
		if _, err := c.Save(); err == nil || !strings.HasPrefix(err.Error(), filepath.Join(root, path)) {
			t.Errorf("%s: got %v", path, err)
		}
		if !maps.Equal(before, files(t, root)) {
			t.Errorf("%s: a refused save wrote a file", path)
		}
	}
}

func TestASaveKeepsTheModeOfTheFilesItChanges(t *testing.T) {
	root := clusterProject(t, "")
	for _, path := range []string{ciConfigs, ciEntry} {
		if err := os.Chmod(filepath.Join(root, path), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c := openCluster(t, root)
	if _, err := c.AddComponent("infra:image-automation"); err != nil {
		t.Fatal(err)
	}
	saved, err := c.Save()
	if want := []string{filepath.Join(root, ciConfigs), filepath.Join(root, ciEntry)}; err != nil || !slices.Equal(saved.Changed, want) {
		t.Fatalf("changed %v, %v; want %v", saved.Changed, err, want)
	}
	for _, path := range saved.Changed {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v, %v", path, info.Mode(), err)
		}
	}
}

func TestPeriodsAreAddedBesideWhatTelemetryStates(t *testing.T) {
	for name, c := range map[string]struct {
		states string
		add    topology.Retention
		want   map[string]any
	}{
		"no telemetry":        {"", topology.Retention{"logs": "14d", "metrics": "14d"}, map[string]any{"retention": map[string]any{"logs": "14d", "metrics": "14d"}}},
		"beside the signals":  {"telemetry: { signals: [logs] }\n", topology.Retention{"logs": "14d"}, map[string]any{"signals": []any{"logs"}, "retention": map[string]any{"logs": "14d"}}},
		"to another period":   {"telemetry:\n  retention:\n    logs: 7d # l\n", topology.Retention{"metrics": "14d"}, map[string]any{"retention": map[string]any{"logs": "7d", "metrics": "14d"}}},
		"nothing to be added": {"telemetry: { signals: [logs] }\n", nil, map[string]any{"signals": []any{"logs"}}},
	} {
		t.Run(name, func(t *testing.T) {
			root := clusterProject(t, c.states)
			want := fileData(t, root, ciFile)
			want["telemetry"] = c.want
			before := files(t, root)
			ci := openCluster(t, root)
			if err := ci.AddRetention(c.add); err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(before, files(t, root)) {
				t.Fatal("a period was written before it was saved")
			}
			if _, err := ci.Save(); err != nil {
				t.Fatal(err)
			}
			if got := fileData(t, root, ciFile); !reflect.DeepEqual(got, want) {
				t.Errorf("the file holds %v, want %v", got, want)
			}
		})
	}
}

func TestPeriodsThatCannotBeAddedAreRefused(t *testing.T) {
	for name, c := range map[string]struct {
		states string
		add    topology.Retention
		want   string
	}{
		"a period there already":   {"telemetry: { retention: { logs: 7d } }\n", topology.Retention{"logs": "14d"}, "telemetry.retention.logs is 7d already"},
		"a period too short":       {"", topology.Retention{"logs": "23h"}, "telemetry.retention.logs: "},
		"a period there too short": {"telemetry: { retention: { logs: 23h } }\n", topology.Retention{"metrics": "14d"}, "telemetry.retention.logs: "},
		"telemetry from an alias":  {"certificates: &t { retention: { logs: 7d } }\ntelemetry: *t\n", topology.Retention{"metrics": "14d"}, "cannot change a value that an alias or a merge also reads"},
	} {
		root := clusterProject(t, c.states)
		if err := openCluster(t, root).AddRetention(c.add); err == nil || !strings.HasPrefix(err.Error(), ciFile+": ") || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %s", name, err, c.want)
		}
	}
}

func TestSignalsChangeBesideThePeriods(t *testing.T) {
	kept := map[string]any{"logs": "7d"}
	for states, c := range map[string]struct {
		change func(*Cluster) (SignalChange, error)
		want   []any
	}{
		"telemetry: { retention: { logs: 7d } }\n":                  {func(c *Cluster) (SignalChange, error) { return c.AddSignals("metrics", "logs") }, []any{"metrics", "logs"}},
		"telemetry: { signals: [logs], retention: { logs: 7d } }\n": {func(c *Cluster) (SignalChange, error) { return c.RemoveSignals("logs") }, []any{}},
	} {
		root := clusterProject(t, states)
		ci := openCluster(t, root)
		if _, err := c.change(ci); err != nil {
			t.Fatal(err)
		}
		if _, err := ci.Save(); err != nil {
			t.Fatal(err)
		}
		if got, want := fileData(t, root, ciFile)["telemetry"], map[string]any{"signals": c.want, "retention": kept}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s gives %v, want %v", states, got, want)
		}
	}
}

func TestTwoFilesThatAreOneFileRefuseTheSave(t *testing.T) {
	root := clusterProject(t, "")
	if err := os.Remove(filepath.Join(root, ciConfigs)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../controllers/kustomization.yaml", filepath.Join(root, ciConfigs)); err != nil {
		t.Fatal(err)
	}
	before := files(t, root)
	c := openCluster(t, root)
	if _, err := c.AddComponent("infra:cloudnative-pg"); err != nil {
		t.Fatal(err)
	}
	_, err := c.Save()
	if err == nil || !strings.Contains(err.Error(), filepath.Join(root, ciControllers)) || !strings.Contains(err.Error(), filepath.Join(root, ciConfigs)) {
		t.Errorf("got %v, want a refusal that names both files", err)
	}
	if !maps.Equal(before, files(t, root)) {
		t.Error("a refused save wrote a file")
	}
}
