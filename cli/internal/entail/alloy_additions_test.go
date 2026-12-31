// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	if p := sync(t, root); p.Alloy != (Alloy{ByHand: true, HandSignals: "metrics, traces"}) {
		t.Errorf("says %+v", p.Alloy)
	}
}
