// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/upgrade"
)

const (
	confirmedLine = "all 4 nodes of small are Ready on Kubernetes v1.37.4\n"
	behindLine    = "small-worker-1 (10.32.1.11) runs Kubernetes v1.37.3\n"
	behindError   = "small is not on Kubernetes v1.37.4 on every node: run `autark8s cluster upgrade small` again"
)

// behind is the list of nodes with the named nodes' kubelets on v1.37.3.
func behind(t *testing.T, list string, names ...string) string {
	t.Helper()
	var all map[string]any
	if err := json.Unmarshal([]byte(list), &all); err != nil {
		t.Fatal(err)
	}
	for _, item := range all["items"].([]any) {
		node := item.(map[string]any)
		if slices.Contains(names, node["metadata"].(map[string]any)["name"].(string)) {
			node["status"].(map[string]any)["nodeInfo"].(map[string]any)["kubeletVersion"] = "v1.37.3"
		}
	}
	out, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// duringTheUpgrade makes the upgrade run script before it prints the recorded run.
func (p upgradeProject) duringTheUpgrade(t *testing.T, script string) {
	t.Helper()
	r := recording(t, "upgrade")
	p.script(t, "upgrade", script+p.output(t, "upgrade.out", r.Stdout, 1)+p.output(t, "upgrade.err", r.Stderr, 2))
}

// becomes makes the answer file hold text from the upgrade on.
func (p upgradeProject) becomes(t *testing.T, file, text string) string {
	t.Helper()
	later := filepath.Join(p.answers, "later-"+file)
	writeFile(t, later, text)
	return "cp " + later + " " + filepath.Join(p.answers, file) + "\n"
}

func TestAfterAnUpgradeAFaultIsOnStandardErrorAndTheConfirmationOnStandardOutput(t *testing.T) {
	p := newUpgradeProject(t)
	p.duringTheUpgrade(t, p.becomes(t, "services-10.32.1.12.out", testdata(t, "talosctl-get-services-unhealthy.yaml")))
	var out, errOut bytes.Buffer
	if err := p.upgradeInto(t.Context(), &out, &errOut, "--apply"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), confirmedLine+upgradedLine) {
		t.Errorf("standard output:\n%s", &out)
	}
	if want := recording(t, "dry-run").Stderr + recording(t, "upgrade").Stderr + etcdLine; errOut.String() != want {
		t.Errorf("standard error:\n%s\nwant:\n%s", &errOut, want)
	}
}

// Every kubelet starts a patch behind, as before a real upgrade, and only the check after a success may say so.
func TestNoKubeletVersionIsNamedBeforeAnUpgradeOrAfterOneThatFails(t *testing.T) {
	old := func(t *testing.T) upgradeProject {
		p := newUpgradeProject(t)
		p.nodes(t, behind(t, testdata(t, "kubectl-get-nodes.json"), "small-cp-1", "small-cp-2", "small-cp-3", "small-worker-1"))
		return p
	}
	t.Run("after the dry run", func(t *testing.T) {
		out, err := old(t).upgrade(t, noTerminal())
		if err != nil {
			t.Fatal(err)
		}
		if want := said(t, "dry-run") + dryOnly; out != want {
			t.Errorf("got:\n%s\nwant:\n%s", out, want)
		}
	})
	t.Run("after an upgrade that fails", func(t *testing.T) {
		p := old(t)
		p.replay(t, "upgrade", "interrupted-at-a-kubelet")
		out, err := p.upgrade(t, noTerminal(), "--apply")
		if err == nil || err.Error() != talosFailed {
			t.Errorf("got %v", err)
		}
		if strings.Contains(out, "runs Kubernetes") {
			t.Errorf("got:\n%s", out)
		}
	})
}

// Each fault appears during the upgrade, so only the read after it can name it.
func TestWhatTheReadAfterAnUpgradeFinds(t *testing.T) {
	nodes := func(list func(t *testing.T) string) func(*testing.T, upgradeProject) string {
		return func(t *testing.T, p upgradeProject) string { return p.becomes(t, "nodes.out", list(t)) }
	}
	recorded := func(t *testing.T) string { return testdata(t, "kubectl-get-nodes.json") }
	etcdUnhealthy := func(t *testing.T, p upgradeProject) string {
		return p.becomes(t, "services-10.32.1.12.out", testdata(t, "talosctl-get-services-unhealthy.yaml"))
	}
	for name, c := range map[string]struct {
		make    func(t *testing.T, p upgradeProject) string
		lines   string
		wantErr string
	}{
		"a kubelet behind":  {nodes(func(t *testing.T) string { return behind(t, recorded(t), "small-worker-1") }), behindLine, behindError},
		"a node not Ready":  {nodes(func(t *testing.T) string { return kubeNodes(t, "False", "small-worker-1") }), workerLine + upgradedLine, ""},
		"an unhealthy etcd": {etcdUnhealthy, etcdLine + confirmedLine + upgradedLine, ""},
		"a node not Ready and behind": {
			nodes(func(t *testing.T) string {
				return behind(t, kubeNodes(t, "False", "small-worker-1"), "small-worker-1")
			}),
			workerLine + behindLine, behindError,
		},
		"etcd that can't be read": {
			func(t *testing.T, p upgradeProject) string { return p.becomes(t, "services-10.32.1.13", "exit 1\n") },
			etcdUnread + "talosctl failed\n" + confirmedLine + upgradedLine, "",
		},
		"nodes that can't be read": {
			func(t *testing.T, p upgradeProject) string { return p.becomes(t, "nodes", "exit 1\n") },
			nodesUnread + "kubectl failed\n" + upgradedLine, "",
		},
		"nodes that hang": {
			func(t *testing.T, p upgradeProject) string {
				upgrade.AnswerLimit = time.Second
				return p.becomes(t, "nodes", "exec sleep 60\n")
			},
			nodesUnread + "no answer within 1s\n" + upgradedLine, "",
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := newUpgradeProject(t)
			p.duringTheUpgrade(t, c.make(t, p))
			out, err := p.upgrade(t, noTerminal(), "--apply")
			if c.wantErr == "" && err != nil || c.wantErr != "" && (err == nil || err.Error() != c.wantErr) {
				t.Errorf("got %v", err)
			}
			if want := said(t, "dry-run") + said(t, "upgrade") + c.lines; out != want {
				t.Errorf("got:\n%s\nwant:\n%s", out, want)
			}
		})
	}
}

func TestAVersionWithoutItsVIsTheSameVersion(t *testing.T) {
	p := newUpgradeProject(t)
	file := filepath.Join(p.root, "topology/clusters/small.yaml")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, file, strings.Replace(string(raw), "kubernetes_version: v1.37.4", "kubernetes_version: 1.37.4", 1))
	out, err := p.upgrade(t, noTerminal(), "--apply")
	if err != nil {
		t.Fatal(err)
	}
	if want := confirmedLine + "upgraded small to Kubernetes 1.37.4: run `autark8s cluster sync small` next\n"; !strings.HasSuffix(out, want) {
		t.Errorf("the output does not end %q:\n%s", want, out)
	}
}

func TestAnInterruptAfterAnUpgradeDropsTheReadAndStillSucceeds(t *testing.T) {
	p := newUpgradeProject(t)
	ready := filepath.Join(p.answers, "ready")
	p.duringTheUpgrade(t, p.becomes(t, "nodes", ": >"+ready+"\nexec sleep 60\n"))
	ctx := interruptOnce(t, ready)
	begun := time.Now()
	out, err := p.upgradeContext(ctx, noTerminal(), "--apply")
	if err != nil {
		t.Errorf("got %v", err)
	}
	if took := time.Since(begun); took > 10*time.Second {
		t.Errorf("it took %s", took)
	}
	if want := said(t, "dry-run") + said(t, "upgrade") + upgradedLine; out != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}
