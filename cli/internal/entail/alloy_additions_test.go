// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func TestAClusterThatAddsToItsAlloyIsSyncedAgain(t *testing.T) {
	for ingest, hasCredential := range map[string]bool{"{ cluster: t }": false, "{ url: https://x.example.com }": true} {
		root := withIngest(t, ingest)
		write(t, root, ownFile, "kind: Kustomization\ncomponents:\n  - drop\n")
		write(t, root, filterFolder+"kustomization.yaml", metricsFilter)
		if hasCredential {
			write(t, root, credentialPath, "kind: Secret\n")
		} else {
			runsLGTM(t, root)
		}
		sync(t, root)
		if len(alloyOf(t, root)) == 0 {
			t.Fatalf("%s: runs no Alloy", ingest)
		}
		if p, err := forCluster(root, "t", nil); err != nil || len(p.Changes) > 0 {
			t.Errorf("%s: a second sync changes %v, %v", ingest, changes(p), err)
		}
	}
}

func TestTheRefusalToTakeAlloyAwaySaysWhatTheClusterLacks(t *testing.T) {
	for name, c := range map[string]struct {
		lose func(t *testing.T, root string)
		want string
	}{
		"its credential": {
			func(t *testing.T, root string) {
				if err := os.Remove(filepath.Join(root, credentialPath)); err != nil {
					t.Fatal(err)
				}
			},
			"the cluster t adds to Alloy, and it would run none without its credential, " + credentialPath + ": take drop out of " + ownFile + " first",
		},
		"LGTM, as the ingest": {
			func(t *testing.T, root string) { state(t, root, "{ cluster: t }") },
			"the cluster t adds to Alloy, and it would run none until it runs LGTM, which waits: take drop out of " + ownFile + " first, and put it back once `autark8s cluster sync t` lists LGTM",
		},
		"the statement of its signals": {
			func(t *testing.T, root string) {
				const file = "topology/clusters/t.yaml"
				without, _, _ := strings.Cut(read(t, root, file), "telemetry:")
				write(t, root, file, without)
			},
			"the cluster t adds to Alloy, and it would run none without telemetry.signals in its topology file: take drop out of " + ownFile + " first",
		},
		"any signal": {
			func(t *testing.T, root string) { sends(t, root, "[]") },
			"the cluster t adds to Alloy, and it would run none: take drop out of " + ownFile + " first",
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := sendingOut(t)
			write(t, root, ownFile, "kind: Kustomization\ncomponents:\n  - drop\n")
			write(t, root, filterFolder+"kustomization.yaml", metricsFilter)
			sync(t, root)
			c.lose(t, root)
			if _, err := forCluster(root, "t", nil); err == nil || err.Error() != c.want {
				t.Errorf("got %v\nwant %s", err, c.want)
			}
		})
	}
}

func TestTheSignalsAClusterListsItselfAreNamed(t *testing.T) {
	root := withIngest(t, "{ cluster: t }")
	const alloy = "  - ../../autark8s/controllers/alloy"
	write(t, root, ownFile, "kind: Kustomization\nresources:\n"+alloy+"\n  - generated\ncomponents:\n"+alloy+"/signals/metrics\n"+alloy+"/signals/traces/\n"+alloy+"/write/local\n")
	want := Alloy{ByHand: true, HandSignals: "metrics, traces"}
	if p := sync(t, root); p.Alloy != want {
		t.Errorf("says %+v", p.Alloy)
	}
	c, err := topology.ReadCluster(root, "t")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := AlloyOf(root, c, project.Ingest{Cluster: "t"}); err != nil || got != want {
		t.Errorf("without a plan: %+v, %v", got, err)
	}
}

// checkAdditions judges the cluster t as its topology file and autark8s.yaml stand, the way a command that only declares does.
func checkAdditions(t *testing.T, root string) error {
	t.Helper()
	c, err := topology.ReadCluster(root, "t")
	if err != nil {
		t.Fatal(err)
	}
	ingest, err := project.ReadIngest(root)
	if err != nil {
		t.Fatal(err)
	}
	alloy, err := AlloyOf(root, c, ingest)
	if err != nil {
		t.Fatal(err)
	}
	return CheckAdditions(root, c, ingest, alloy)
}

func TestTheAdditionsAreJudgedFromTheProjectAloneAsTheFilesPlanJudgesThem(t *testing.T) {
	const (
		outside = "{ url: https://x.example.com }"
		drop    = "x = [otelcol.processor.batch.default.input]\n"
	)
	traces := strings.ReplaceAll(metricsFilter, "metrics-drop.alloy", "traces-drop.alloy")
	for name, c := range map[string]struct {
		filter, was, is, ingest string
		want                    string // empty is no refusal
	}{
		"the last signal, with an addition": {
			metricsFilter, "[metrics]", "[]", outside,
			"the cluster t adds to Alloy, and it would run none: take drop out of " + ownFile + " first",
		},
		"one of two signals, with an addition": {metricsFilter, "[metrics, logs]", "[logs]", outside, ""},
		"traces, with a filter for them": {
			traces, "[metrics, traces]", "[metrics]", outside,
			"the cluster t has a filter of its own for its traces, and would send none: Alloy does not start with the filter alone. Take drop out of " + ownFile + " first, or keep traces in telemetry.signals of topology/clusters/t.yaml",
		},
		"another signal, with a filter for traces": {traces, "[metrics, traces]", "[traces]", outside, ""},
		"traces, where no ingest gives an Alloy":   {traces, "", "[metrics]", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			root := withIngest(t, "")
			if c.was != "" {
				root = sendingOut(t)
			}
			write(t, root, ownFile, "kind: Kustomization\ncomponents:\n  - drop\n")
			write(t, root, filterFolder+"kustomization.yaml", c.filter)
			write(t, root, filterFolder+"traces-drop.alloy", drop)
			if c.was != "" {
				sends(t, root, c.was)
				sync(t, root)
			}
			state(t, root, c.ingest)
			sends(t, root, c.is)
			_, planned := forCluster(root, "t", nil)
			for who, err := range map[string]error{"the project alone": checkAdditions(t, root), "the files plan": planned} {
				if got := errorText(err); got != c.want {
					t.Errorf("%s: got %q\nwant %q", who, got, c.want)
				}
			}
		})
	}
}

func TestARefusalShowsNoControlCharacterOfAnEntry(t *testing.T) {
	traces := strings.ReplaceAll(metricsFilter, "metrics-drop.alloy", "traces-drop.alloy")
	for is, filter := range map[string]string{"[]": metricsFilter, "[metrics]": traces} {
		root := sendingOut(t)
		sync(t, root)
		write(t, root, ownFile, "kind: Kustomization\ncomponents:\n  - \"a\\e[2Jb\"\n")
		write(t, root, "kubernetes/t/controllers/a\x1b[2Jb/kustomization.yaml", filter)
		write(t, root, "kubernetes/t/controllers/a\x1b[2Jb/traces-drop.alloy", "x = [otelcol.processor.batch.default.input]\n")
		sends(t, root, is)
		if err := checkAdditions(t, root); err == nil || strings.Contains(err.Error(), "\x1b") || !strings.Contains(err.Error(), "ake a?[2Jb out of") {
			t.Errorf("%s: %q", is, errorText(err))
		}
	}
}

// A sync makes the password of the project's own ingest, so its lack takes no Alloy away.
func TestAPasswordThatASyncMakesKeepsTheAdditions(t *testing.T) {
	root := withIngest(t, "{ cluster: mon }")
	write(t, root, "kubernetes/mon/mon.autark8s.yaml", "")
	write(t, root, generatedFile, "resources: ["+platformAlloy+"]\n")
	write(t, root, ownFile, "kind: Kustomization\ncomponents:\n  - drop\n")
	write(t, root, filterFolder+"kustomization.yaml", metricsFilter)
	if err := checkAdditions(t, root); err != nil {
		t.Error(err)
	}
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
