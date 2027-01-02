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
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
)

const (
	ciFile     = "topology/clusters/ci.yaml"
	ciOwn      = "kubernetes/ci/controllers/kustomization.yaml"
	ciDerived  = "kubernetes/ci/controllers/generated/kustomization.yaml"
	ciAddition = "kubernetes/ci/controllers/drop/kustomization.yaml"

	alloy = "../../../autark8s/controllers/alloy"
)

// sending is a project whose cluster ci sends the signals, with the files given by their path.
func sending(t *testing.T, signals string, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	// No tool can be found, so a test fails where one is run.
	t.Setenv("PATH", t.TempDir())
	all := map[string]string{
		"autark8s.yaml": "observability: { ingest: { url: https://ingest.example.com } }\nrepo: { url: \"ssh://git@git.example.com/o/p\" }\ndns: { infra: { zone: infra.example.com } }\n",
		"topology/hosts/host-1.yaml": "name: host-1\nregion: fsn1.hetzner\naddress: 192.0.2.1\nlibvirt_uri: qemu+ssh://root@192.0.2.1/system\nreserve_mib: 1024\n" +
			"cpus: { exclusive: [], shared: [0] }\nhardware: { memory_mib: 8192 }\n",
		ciFile: "name: ci\nid: 7\nrequirements: { data: internal }\ntalos_version: v1.15.0\nkubernetes_version: v1.37.4\nextensions: []\napi_hostname: k8s.example.com\nhosts: [host-1]\n" +
			"node_pools: { cp: { role: controlplane, nodes: { ci-cp-1: { host: host-1, ip_last_octet: 10, vcpu: 1, cpu_pool: shared, cpu_shares: 1024, memory_mib: 1024, storage_pool: vms, system_disk_gib: 10 } } } }\n" +
			"telemetry: { signals: " + signals + " }\n",
		ciOwn:     "kind: Kustomization\nresources: [generated]\n",
		ciDerived: "kind: Kustomization\nresources: [" + alloy + "]\n",
		"kubernetes/ci/controllers/alloy/alloy-ingest.sops.yaml": "kind: Secret\n",
	}
	maps.Copy(all, files)
	for file, text := range all {
		path := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// plan is the plan of a change of ci's signals, and what its run has saved by then.
func plan(t *testing.T, root string, change func(*model.Cluster) (model.ListChange, error)) (syncplan.Plan, *model.Saved) {
	t.Helper()
	return planOf(t, root, Signals, change)
}

// planOf is the plan that state makes of a change of ci, and what its run has saved by then.
func planOf[Change any](t *testing.T, root string, state func(*model.Cluster, Change, *model.Resolved, func(model.Saved)) syncplan.Part, change func(*model.Cluster) (Change, error)) (syncplan.Plan, *model.Saved) {
	t.Helper()
	c, err := model.Open(root).WholeCluster("ci")
	if err != nil {
		t.Fatal(err)
	}
	done, err := change(c)
	if err != nil {
		t.Fatal(err)
	}
	used, err := c.ResolveToEdit()
	if err != nil {
		t.Fatal(err)
	}
	saved := &model.Saved{}
	p, err := syncplan.New(state(c, done, used, func(s model.Saved) { *saved = s }))
	if err != nil {
		t.Fatal(err)
	}
	return p, saved
}

func add(names ...string) func(*model.Cluster) (model.ListChange, error) {
	return func(c *model.Cluster) (model.ListChange, error) { return c.AddSignals(names...) }
}

func remove(names ...string) func(*model.Cluster) (model.ListChange, error) {
	return func(c *model.Cluster) (model.ListChange, error) { return c.RemoveSignals(names...) }
}

// contents are the texts of the project's files, by their path in it.
func contents(t *testing.T, root string) map[string]string {
	t.Helper()
	texts := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		texts[strings.TrimPrefix(path, root+"/")] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return texts
}

func TestAChangeOfSignalsIsOneStepThatWritesTheTopologyFileAlone(t *testing.T) {
	for name, c := range map[string]struct {
		was     string
		change  func(*model.Cluster) (model.ListChange, error)
		members []output.Field
	}{
		"one more":  {"[metrics, logs, audit]", add("logs", "traces"), []output.Field{{Is: output.Known("traces")}}},
		"the first": {"[]", add("logs", "metrics"), []output.Field{{Is: output.Known("logs")}, {Is: output.Known("metrics")}}},
		"the last":  {"[logs]", remove("logs"), []output.Field{{Was: output.Known("logs")}}},
	} {
		t.Run(name, func(t *testing.T) {
			root := sending(t, c.was, nil)
			before := contents(t, root)
			p, saved := plan(t, root, c.change)
			wantChanges(t, p, topologyUpdate, output.Change{Action: output.Update, Kind: output.List, Name: "telemetry.signals", Fields: c.members})
			if err := p.Preview(t.Context()); err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(before, contents(t, root)) {
				t.Error("a file was written before the step ran")
			}
			if err := p.Execute(t.Context(), nil).Err(); err != nil {
				t.Fatal(err)
			}
			after := contents(t, root)
			if after[ciFile] == before[ciFile] || !slices.Equal(saved.Changed, []string{filepath.Join(root, ciFile)}) {
				t.Errorf("saved %+v, and the file holds:\n%s", *saved, after[ciFile])
			}
			delete(before, ciFile)
			delete(after, ciFile)
			if !maps.Equal(before, after) {
				t.Error("a file beside the topology file changed")
			}
		})
	}
}

func TestWhatIsSaidOfAChangeOfSignals(t *testing.T) {
	const without = "repo: { url: \"ssh://git@git.example.com/o/p\" }\ndns: { infra: { zone: infra.example.com } }\n"
	for name, c := range map[string]struct {
		settings string // empty states an ingest
		change   func(*model.Cluster) (model.ListChange, error)
		changes  int
		says     []string
	}{
		"a change":                              {"", add("traces"), 1, nil},
		"two that are there":                    {"", add("logs", "metrics"), 0, []string{"ci lists logs, metrics already"}},
		"one that is not there":                 {"", remove("audit"), 0, []string{"ci does not list audit"}},
		"one that is there and one that is not": {"", add("logs", "traces"), 1, []string{"ci lists logs already"}},
		"a change, without an ingest":           {without, remove("logs"), 1, []string{"ci runs no Alloy: the project states no ingest: state one with `autark8s observability set`"}},
		"no change, without an ingest":          {without, add("logs"), 0, []string{"ci lists logs already"}},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{}
			if c.settings != "" {
				files["autark8s.yaml"] = c.settings
				files[ciDerived] = "kind: Kustomization\nresources: []\n"
			}
			p, _ := plan(t, sending(t, "[metrics, logs]", files), c.change)
			var says []string
			for _, m := range p.Messages() {
				if m.Warning || m.Stderr {
					t.Errorf("%q is no information", m.Text)
				}
				says = append(says, m.Shown()...)
			}
			if p.Len() != c.changes || !slices.Equal(says, c.says) {
				t.Errorf("%d changes, says %q; want %d and %q", p.Len(), says, c.changes, c.says)
			}
		})
	}
}

func TestAChangeOfSignalsThatCannotWorkIsRefusedBeforeTheQuestion(t *testing.T) {
	const addition = "kind: Component\nconfigMapGenerator:\n  - { name: alloy-node, namespace: alloy, behavior: merge }\n"
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"an addition to the Alloy that goes": {
			map[string]string{ciOwn: "kind: Kustomization\nresources: [generated]\ncomponents: [drop]\n", ciAddition: addition},
			"the cluster ci adds to Alloy, and it would run none: take drop out of " + ciOwn + " first",
		},
		"Alloy listed by hand": {
			map[string]string{ciOwn: "kind: Kustomization\nresources: [../../autark8s/controllers/alloy]\ncomponents: [\"../../autark8s/controllers/alloy/signals/a\\eb\"]\n"},
			"telemetry.signals decides nothing here: ci lists Alloy itself in " + ciOwn + ": none is derived for it. To let it follow the ingest, take its Alloy entries out, list its signals, `telemetry: {signals: [a?b]}`, in topology/clusters/ci.yaml, and run `autark8s cluster sync ci`",
		},
		"a part of Alloy listed by hand, beside the derived one": {
			map[string]string{ciOwn: "kind: Kustomization\nresources: [generated]\ncomponents: [../../autark8s/controllers/alloy/signals/traces]\n"},
			"the cluster ci has its Alloy from kubernetes/ci/controllers/generated, and lists parts of the platform's Alloy itself: take ../../autark8s/controllers/alloy/signals/traces out of " + ciOwn + " first",
		},
		"tenants listed by hand, as v0.2 has them": {
			map[string]string{
				"autark8s.yaml":                               "observability: { ingest: { cluster: mon } }\nrepo: { url: \"ssh://git@git.example.com/o/p\" }\ndns: { infra: { zone: infra.example.com } }\n",
				"kubernetes/mon/apps/kustomization.yaml":      "kind: Kustomization\nresources: [lgtm]\n",
				"kubernetes/mon/apps/lgtm/kustomization.yaml": "kind: Kustomization\nresources: [../../../autark8s/apps/lgtm]\nconfigMapGenerator: [{ name: alertmanager-configs }]\n",
			},
			"this project lists its ingest's tenants by hand: ",
		},
	} {
		t.Run(name, func(t *testing.T) {
			p, _ := plan(t, sending(t, "[logs]", c.files), remove("logs"))
			if err := p.Preview(t.Context()); err == nil || !strings.HasPrefix(err.Error(), c.want) {
				t.Errorf("got  %v\nwant %s", err, c.want)
			}
		})
	}
}

func TestATopologyFileThatChangedSinceItWasReadIsNotOverwritten(t *testing.T) {
	root := sending(t, "[logs]", nil)
	p, _ := plan(t, root, add("traces"))
	if err := p.Preview(t.Context()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ciFile)
	edited := contents(t, root)[ciFile] + "# an edit\n"
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := p.Execute(t.Context(), nil).Err(); err == nil || !strings.Contains(err.Error(), ciFile+" changed during operation") {
		t.Errorf("got %v", err)
	}
	if contents(t, root)[ciFile] != edited {
		t.Error("the edit is gone")
	}
}

var topologyUpdate = output.Change{Action: output.Update, Kind: output.File, Name: ciFile}

func wantChanges(t *testing.T, p syncplan.Plan, want ...output.Change) {
	t.Helper()
	if steps := p.Steps(); len(steps) != 1 || !reflect.DeepEqual(steps[0].Changes, want) {
		t.Errorf("got steps %+v, want one with changes %+v", steps, want)
	}
}
