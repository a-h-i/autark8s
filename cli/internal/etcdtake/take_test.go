// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package etcdtake

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

const header = "NODE         MEMBER             DB SIZE   IN USE            LEADER             RAFT INDEX   RAFT TERM   RAFT APPLIED INDEX   LEARNER   PROTOCOL   STORAGE   ERRORS\n"

// The rows are recorded from the dev platform.
func TestOnlyAClearAnswerSaysThatEtcdHasALeader(t *testing.T) {
	const (
		leads = "10.32.1.12   a784cee9de3b196f   43 MB     24 MB (55.63%)   a784cee9de3b196f   11215        3           11215                false     3.7.4      3.7.0     \n"
		alone = "10.32.1.12   a784cee9de3b196f   43 MB     21 MB (48.53%)   0000000000000000   11540        3           11540                false     3.7.4      3.7.0     etcdserver: no leader\n"
	)
	for name, c := range map[string]struct {
		table         string
		leader, fault bool
	}{
		"a leader":            {header + leads, true, false},
		"none":                {header + alone, false, false},
		"none, and no error":  {header + strings.Replace(alone, "etcdserver: no leader", "", 1), false, false},
		"nothing":             {"", false, true},
		"no row":              {header, false, true},
		"no header":           {leads, false, true},
		"two rows":            {header + leads + alone, false, true},
		"no leader's ID":      {header + strings.Replace(leads, "a784cee9de3b196f   11215", "11215", 1), false, true},
		"other columns first": {strings.Replace(strings.Replace(header, "MEMBER", "X", 1), "LEADER", "MEMBER", 1) + leads, false, true},
	} {
		if leader, err := hasLeader(c.table); leader != c.leader || (err != nil) != c.fault {
			t.Errorf("%s: %v, %v", name, leader, err)
		}
	}
}

func TestANodeThatIsNoControlPlaneIsRefusedWithThoseThereAre(t *testing.T) {
	cluster := topology.Cluster{Name: "small", Nodes: []topology.Node{{Name: "small-cp-1", ControlPlane: true}, {Name: "small-cp-2", ControlPlane: true}, {Name: "small-worker-1"}}}
	for _, name := range []string{"small-worker-1", "small-cp-9"} {
		_, err := controlPlanes(cluster, name)
		if err == nil || !strings.Contains(err.Error(), name) || !strings.HasSuffix(err.Error(), "it has small-cp-1, small-cp-2") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOnlyASnapshotThatStopsGrowingIsGivenUp(t *testing.T) {
	was := stallLimit
	t.Cleanup(func() { stallLimit = was })
	stallLimit = time.Second
	for name, c := range map[string]struct{ script, says string }{
		"a slow one":           {"for i in 1 2 3 4 5 6 7 8; do printf x >>\"$path.part\"; sleep 0.25; done; mv \"$path.part\" \"$path\"", ""},
		"a long check after":   {"printf x >\"$path\"; sleep 2", ""},
		"one that stops":       {"printf x >\"$path.part\"; exec sleep 60", "did not answer"},
		"one that never comes": {"exec sleep 60", "did not answer"},
	} {
		t.Run(name, func(t *testing.T) {
			tooltest.Stub(t, "talosctl", "#!/bin/sh\nfor path; do :; done\n"+c.script+"\n")
			err := talosctl{tooltest.Env(t, t.TempDir()), "none"}.save(t.Context(), "10.32.1.10", filepath.Join(t.TempDir(), "snapshot"))
			if c.says == "" && err != nil || c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)) {
				t.Errorf("it ends with %v, want %q", err, c.says)
			}
		})
	}
}
