// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
)

// The acceptance tests of scenarios 1, 2, 3, 5 and 8 of
// design/plans/observability-from-the-project/iterations/2-signals-by-command-scenarios.md.
// Whoever builds the iteration does not change this file.

// ownTracesFilter is the folder of a cluster's own drop rules for its traces.
const ownTracesFilter = "alloy-traces-drop"

func yes() io.Reader { return interact.AsTerminal(strings.NewReader("y\n")) }

// remoteSending is the Alloy of a cluster that sends the signals to another's ingest.
func remoteSending(signals ...string) []string {
	out := []string{credentialFile, "alloy", "alloy/write/remote"}
	for _, s := range signals {
		out = append(out, "alloy/signals/"+s)
	}
	return out
}

// newSendingProject makes a project whose ingest is its cluster mon, without LGTM yet, and whose cluster ci sends metrics, logs and audit to it.
func newSendingProject(t *testing.T) ingestProject {
	t.Helper()
	p := newIngestProject(t, []string{"mon", "ci"}, "ci")
	p.must(t, "observability", "set", "--cluster", "mon", "--apply")
	p.runs(t, "mon", noAlloy)
	p.runs(t, "ci", remoteAlloy)
	return p
}

// lists holds the cluster's list of signals, in its order; an empty list is not a missing one.
func (p ingestProject) lists(t *testing.T, cluster string, want ...string) {
	t.Helper()
	telemetry, _ := readYAML(t, p.path(topology(cluster)))["telemetry"].(map[string]any)
	list, ok := telemetry["signals"].([]any)
	got := []string{}
	for _, s := range list {
		got = append(got, fmt.Sprint(s))
	}
	if !ok || !slices.Equal(got, want) {
		t.Errorf("%s lists %v (a list: %t), want %v", cluster, got, ok, want)
	}
}

func (p ingestProject) text(t *testing.T, file string) string {
	t.Helper()
	raw, err := os.ReadFile(p.path(file))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// listByHand writes the cluster's list by hand, or takes it out for nil, and syncs the cluster.
func (p ingestProject) listByHand(t *testing.T, cluster string, signals []any) {
	t.Helper()
	p.edit(t, topology(cluster), func(c map[string]any) {
		c["telemetry"] = map[string]any{"signals": signals}
		if signals == nil {
			delete(c, "telemetry")
		}
	})
	p.must(t, "cluster", "sync", cluster, "--files-only")
}

// hasOwnTracesFilter makes the cluster send traces too, with a filter of its own for them.
func (p ingestProject) hasOwnTracesFilter(t *testing.T, cluster string) {
	t.Helper()
	p.listByHand(t, cluster, []any{"metrics", "logs", "audit", "traces"})
	folder := filepath.Dir(p.path(p.own(cluster))) + "/" + ownTracesFilter + "/"
	writeFile(t, folder+"kustomization.yaml", "apiVersion: kustomize.config.k8s.io/v1alpha1\n"+
		"kind: Component\n"+
		"generatorOptions:\n"+
		"  disableNameSuffixHash: true\n"+
		"configMapGenerator:\n"+
		"  - name: alloy-node\n"+
		"    namespace: alloy\n"+
		"    behavior: merge\n"+
		"    files: [traces-drop.alloy]\n")
	writeFile(t, folder+"traces-drop.alloy", "otelcol.processor.filter \"drop\" {\n"+
		"  error_mode = \"ignore\"\n"+
		"  output {\n"+
		"    traces = [otelcol.processor.batch.default.input]\n"+
		"  }\n"+
		"}\n")
	p.edit(t, p.own(cluster), func(k map[string]any) { appendTo(k, "components", ownTracesFilter) })
	p.passesCheck(t)
}

// changesOnly runs do, and fails when a file changed that is neither the cluster's topology nor in its Kubernetes folder.
func (p ingestProject) changesOnly(t *testing.T, cluster string, do func()) {
	t.Helper()
	others := func() map[string]string {
		tree := projectTree(t, p.root)
		maps.DeleteFunc(tree, func(path, _ string) bool {
			return path == p.path(topology(cluster)) || strings.HasPrefix(path, p.path("kubernetes/"+cluster)+"/")
		})
		return tree
	}
	before := others()
	do()
	if after := others(); !maps.Equal(before, after) {
		t.Errorf("a change of %s changed a file that is not its own", cluster)
	}
}

// neverAsked is a terminal on which a question fails the test.
type neverAsked struct{ t *testing.T }

func (neverAsked) IsTerminal() bool { return true }

func (n neverAsked) Read([]byte) (int, error) {
	n.t.Error("asks before it refuses")
	return 0, errors.New("nobody answers")
}

// Scenario 1: I stop sending a signal.
func TestClusterSignalAcceptanceStopSendingASignal(t *testing.T) {
	p := newSendingProject(t)
	args := []string{"cluster", "signal", "remove", "ci", "audit"}
	for answer, in := range map[string]io.Reader{"no": interact.AsTerminal(strings.NewReader("n\n")), "no terminal and no --apply": noTerminal()} {
		p.unchanged(t, func() {
			out, err := p.says(t, in, args...)
			if err != nil || !strings.Contains(out, topology("ci")) {
				t.Errorf("%s: does not show the change to %s: %s", answer, topology("ci"), out)
			}
		})
	}
	p.changesOnly(t, "ci", func() {
		out, err := p.says(t, yes(), args...)
		if err != nil {
			t.Fatalf("yes: %s", out)
		}
		names(t, out, `(?i)\bcommit\b`, `(?i)\bpush\b`)
	})
	p.lists(t, "ci", "metrics", "logs")
	p.runs(t, "ci", remoteSending("metrics", "logs"))
	p.passesCheck(t)
}

// Scenario 2: I start sending signals. Its row with a name that is no signal is in the test of scenario 5.
func TestClusterSignalAcceptanceStartSendingSignals(t *testing.T) {
	project := newSendingProject(t)
	for name, c := range map[string]struct {
		given func(*testing.T, ingestProject)
		add   []string
		want  []string
	}{
		"traces beside the others": {
			func(*testing.T, ingestProject) {},
			[]string{"traces"}, []string{"metrics", "logs", "audit", "traces"},
		},
		"two, to a cluster without the list": {
			func(t *testing.T, p ingestProject) { p.listByHand(t, "ci", nil) },
			[]string{"metrics", "logs"}, []string{"metrics", "logs"},
		},
		"two, to a cluster with an empty list": {
			func(t *testing.T, p ingestProject) { p.listByHand(t, "ci", []any{}) },
			[]string{"metrics", "logs"}, []string{"metrics", "logs"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := project.copied(t)
			c.given(t, p)
			p.changesOnly(t, "ci", func() {
				if out, err := p.says(t, yes(), append([]string{"cluster", "signal", "add", "ci"}, c.add...)...); err != nil {
					t.Fatalf("yes: %s", out)
				}
			})
			p.lists(t, "ci", c.want...)
			p.runs(t, "ci", remoteSending(c.want...))
			p.passesCheck(t)
		})
	}
	t.Run("one it sends already", func(t *testing.T) {
		p := project.copied(t)
		p.unchanged(t, func() {
			out, err := p.says(t, noTerminal(), "cluster", "signal", "add", "ci", "metrics", "--apply")
			if err != nil {
				t.Errorf("does not pass: %s", out)
			}
			names(t, out, `\bci\b`, `\bmetrics\b`)
		})
	})
}

// Scenario 3: I take the last signal out.
func TestClusterSignalAcceptanceTakeTheLastSignalOut(t *testing.T) {
	project := newSendingProject(t)
	signals := []string{"metrics", "logs", "audit"}
	for name, c := range map[string]struct {
		cluster string
		runs    []string
		says    []string
	}{
		"of a cluster that sends to another":  {"ci", remoteAlloy, []string{`(?i)\balloy\b`, `(?i)\brules?\b`}},
		"of the cluster that is the ingest's": {"mon", localAlloy, []string{`(?i)\balloy\b`, `(?i)\bhosts?\b.*\brules?\b|\brules?\b.*\bhosts?\b`}},
	} {
		t.Run(name, func(t *testing.T) {
			p := project.copied(t)
			if c.cluster == "mon" {
				p.hasLGTM(t, "mon")
				p.hasSlack(t, "mon", map[string]string{"ci": "throwaway", "hosts": "throwaway", "mon": "throwaway"})
				p.must(t, "cluster", "sync", "mon", "--files-only")
				p.runs(t, "mon", localAlloy)
			}
			sending := projectTree(t, p.path("kubernetes"))
			remove := append([]string{"cluster", "signal", "remove", c.cluster}, signals...)
			p.unchanged(t, func() {
				out, err := p.says(t, interact.AsTerminal(strings.NewReader("n\n")), remove...)
				if err != nil {
					t.Fatalf("no: %s", out)
				}
				names(t, out, c.says...)
			})
			p.changesOnly(t, c.cluster, func() {
				if out, err := p.says(t, yes(), remove...); err != nil {
					t.Fatalf("yes: %s", out)
				}
			})
			p.lists(t, c.cluster)
			p.runs(t, c.cluster, noAlloy)
			p.passesCheck(t)
			if p.text(t, p.credential("ci")) != sending[p.path(p.credential("ci"))] {
				t.Error("the credential file of ci is not as it was")
			}
			p.unchanged(t, func() {
				if out := p.must(t, "cluster", "sync", c.cluster, "--files-only"); strings.Contains(out, "signal") {
					t.Errorf("a sync asks what the cluster sends:\n%s", out)
				}
			})

			p.must(t, append(append([]string{"cluster", "signal", "add", c.cluster}, signals...), "--apply")...)
			p.lists(t, c.cluster, signals...)
			p.runs(t, c.cluster, c.runs)
			if !maps.Equal(sending, projectTree(t, p.path("kubernetes"))) {
				t.Error("adding the signals again does not bring the cluster's files back as they were")
			}
		})
	}
}

// Scenario 5: the command stops where it would break something, or do nothing.
func TestClusterSignalAcceptanceRefusals(t *testing.T) {
	project := newSendingProject(t)
	nothing := func(*testing.T, ingestProject) {}
	byHand := func(t *testing.T, p ingestProject) {
		p.listsAlloy(t, "ci")
		p.must(t, "cluster", "sync", "ci", "--files-only")
	}
	notMoved := func(t *testing.T, p ingestProject) {
		p.edit(t, "autark8s.yaml", func(s map[string]any) {
			s["observability"].(map[string]any)["base_remote_url"] = ingestOutside
		})
	}
	unmoved := []string{`base_remote_url`, `autark8s update`}
	noSignal := []string{`\bprofiles\b`, `\bmetrics\b`, `\blogs\b`, `\baudit\b`, `\btraces\b`}
	for name, c := range map[string]struct {
		given func(*testing.T, ingestProject)
		args  string
		names []string
	}{
		"an addition to Alloy, and the last signal": {
			func(t *testing.T, p ingestProject) { p.hasOwnFilter(t, "ci") },
			"cluster signal remove ci metrics logs audit", []string{`\bci\b`, ownFilter},
		},
		"a filter for traces, and traces": {
			func(t *testing.T, p ingestProject) { p.hasOwnTracesFilter(t, "ci") },
			"cluster signal remove ci traces", []string{`\bci\b`, ownTracesFilter},
		},
		"a filter for traces, and a sync after traces is taken out by hand": {
			func(t *testing.T, p ingestProject) {
				p.hasOwnTracesFilter(t, "ci")
				p.edit(t, topology("ci"), func(c map[string]any) {
					c["telemetry"] = map[string]any{"signals": []any{"metrics", "logs", "audit"}}
				})
			},
			"cluster sync ci --files-only", []string{`\bci\b`, ownTracesFilter},
		},
		"Alloy listed by hand, and add":            {byHand, "cluster signal add ci traces", []string{`(?i)\balloy\b`, project.own("ci")}},
		"Alloy listed by hand, and remove":         {byHand, "cluster signal remove ci audit", []string{`(?i)\balloy\b`, project.own("ci")}},
		"a project that has not moved, and add":    {notMoved, "cluster signal add ci traces", unmoved},
		"a project that has not moved, and remove": {notMoved, "cluster signal remove ci audit", unmoved},
		"a project that has not moved, and list":   {notMoved, "cluster signal list", unmoved},
		"no such cluster, and add":                 {nothing, "cluster signal add nowhere metrics", []string{`\bnowhere\b`}},
		"no such cluster, and remove":              {nothing, "cluster signal remove nowhere metrics", []string{`\bnowhere\b`}},
		"no such signal beside one there is":       {nothing, "cluster signal add ci traces profiles", noSignal},
		"no such signal, and remove":               {nothing, "cluster signal remove ci profiles", noSignal},
	} {
		t.Run(name, func(t *testing.T) {
			p := project.copied(t)
			c.given(t, p)
			p.unchanged(t, func() {
				out, err := p.says(t, neverAsked{t}, strings.Fields(c.args)...)
				if err == nil {
					t.Fatalf("autark8s %s did not stop:\n%s", c.args, out)
				}
				names(t, out, c.names...)
			})
		})
	}
}

// Scenario 8: my file stays mine.
func TestClusterSignalAcceptanceMyFileStaysMine(t *testing.T) {
	project := newSendingProject(t)
	head, tail := handWritten(t, project, "ci")
	for name, c := range map[string]struct {
		list, args string
		signals    []string
		want       string // the list as text; empty where its layout is open
	}{
		"add to a list on one line": {
			"telemetry:\n  signals: [audit, logs, metrics]   # legal reads the audit log\n", "add ci traces",
			[]string{"audit", "logs", "metrics", "traces"},
			"telemetry:\n  signals: [audit, logs, metrics, traces]   # legal reads the audit log\n",
		},
		"remove from a list on one line": {
			"telemetry:\n  signals: [audit, logs, metrics]   # legal reads the audit log\n", "remove ci logs",
			[]string{"audit", "metrics"},
			"telemetry:\n  signals: [audit, metrics]   # legal reads the audit log\n",
		},
		"add to a list with one to a line": {
			"telemetry:\n  signals:\n    - audit   # legal reads it\n    - logs\n    - metrics\n", "add ci traces",
			[]string{"audit", "logs", "metrics", "traces"},
			"telemetry:\n  signals:\n    - audit   # legal reads it\n    - logs\n    - metrics\n    - traces\n",
		},
		"remove from a list with one to a line": {
			"telemetry:\n  signals:\n    - audit   # legal reads it\n    - logs\n    - metrics\n", "remove ci logs",
			[]string{"audit", "metrics"},
			"telemetry:\n  signals:\n    - audit   # legal reads it\n    - metrics\n",
		},
		"remove all of a list with one to a line": {
			"telemetry:\n  signals:\n    - audit\n    - logs\n", "remove ci audit logs",
			nil, "",
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := project.copied(t)
			writeFile(t, p.path(topology("ci")), head+c.list+tail)
			p.must(t, "cluster", "sync", "ci", "--files-only")
			p.passesCheck(t)
			before := p.besideTelemetry(t, "ci")
			p.must(t, append([]string{"cluster", "signal"}, append(strings.Fields(c.args), "--apply")...)...)
			p.lists(t, "ci", c.signals...)
			if after := p.besideTelemetry(t, "ci"); !reflect.DeepEqual(after, before) {
				t.Errorf("beside the signals the file holds %v, want %v", after, before)
			}
			got := p.text(t, topology("ci"))
			if !strings.HasPrefix(got, head) || !strings.HasSuffix(got, tail) || c.want != "" && got != head+c.want+tail {
				t.Errorf("more than the list differs from what was written by hand:\n%s", got)
			}
		})
	}
	t.Run("add to a file without the list", func(t *testing.T) {
		p := project.copied(t)
		written := head + tail
		writeFile(t, p.path(topology("ci")), written)
		p.must(t, "cluster", "sync", "ci", "--files-only")
		before := p.besideTelemetry(t, "ci")
		p.must(t, "cluster", "signal", "add", "ci", "logs", "--apply")
		p.lists(t, "ci", "logs")
		if after := p.besideTelemetry(t, "ci"); !reflect.DeepEqual(after, before) {
			t.Errorf("beside the signals the file holds %v, want %v", after, before)
		}
		if got := p.text(t, topology("ci")); !insertedInto(written, got) {
			t.Errorf("more than the list differs from what was written by hand:\n%s", got)
		}
	})
}

// besideTelemetry is what the cluster's topology file holds beside its signals.
func (p ingestProject) besideTelemetry(t *testing.T, cluster string) map[string]any {
	t.Helper()
	content := readYAML(t, p.path(topology(cluster)))
	delete(content, "telemetry")
	return content
}

// handWritten is the cluster's topology file as a person lays it out, before and after the place of the list.
func handWritten(t *testing.T, p ingestProject, cluster string) (head, tail string) {
	t.Helper()
	c := readYAML(t, p.path(topology(cluster)))
	node := c["node_pools"].(map[string]any)["controlplane"].(map[string]any)["nodes"].(map[string]any)[cluster+"-cp-1"].(map[string]any)
	head = fmt.Sprintf("# Ask ada before you grow this cluster.\nname: %v\nid: %v   # never use it again\n\n"+
		"talos_version:      %v\nkubernetes_version: %v\nrequirements: { data: internal }\n"+
		"extensions: [siderolabs/qemu-guest-agent]\napi_hostname: \"%v\"\n\nhosts:\n- host-1\n\n# What we send.\n",
		c["name"], c["id"], c["talos_version"], c["kubernetes_version"], c["api_hostname"])
	tail = "\nnode_pools:\n  controlplane:\n    role: controlplane\n    nodes:\n      " + cluster + "-cp-1:\n        {\n"
	for _, key := range slices.Sorted(maps.Keys(node)) {
		tail += fmt.Sprintf("          %s: %v,\n", key, node[key])
	}
	return head, tail + "        }\n# The end.\n"
}

// insertedInto says whether got is written with whole lines put in at one place.
func insertedInto(written, got string) bool {
	for i := 0; i <= len(written); i++ {
		if (i == 0 || written[i-1] == '\n') && strings.HasPrefix(got, written[:i]) && strings.HasSuffix(got, written[i:]) && len(got) > len(written) {
			return true
		}
	}
	return false
}
