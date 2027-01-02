// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

var memberIDs = map[string]string{cp1: "5d0d12a43b2d2c28", cp2: "6bc3afb201090fb6", cp3: "ebdf4a9814402e31"}

// members gives each control plane its local status and the same membership, with the others still learners.
func (p skewProject) members(t *testing.T, voters ...string) {
	t.Helper()
	for _, node := range []string{cp1, cp2, cp3} {
		address := addresses[node]
		p.status(t, node, memberIDs[voters[0]], !slices.Contains(voters, node))
		table := "NODE         ID                 HOSTNAME     PEER URLS                 CLIENT URLS               LEARNER\n"
		for _, member := range []string{cp1, cp2, cp3} {
			table += fmt.Sprintf("%s   %s   %s   https://%s:2380   https://%s:2379   %t\n", address, memberIDs[member], member, addresses[member], addresses[member], !slices.Contains(voters, member))
		}
		p.answer(t, "members-"+address, table)
	}
}

func (p skewProject) status(t *testing.T, node, leader string, learner bool) {
	t.Helper()
	status := "NODE         MEMBER             DB SIZE   IN USE            LEADER             RAFT INDEX   RAFT TERM   RAFT APPLIED INDEX   LEARNER   PROTOCOL   STORAGE   ERRORS\n"
	status += fmt.Sprintf("%s   %s   43 MB     43 MB (100.00%%)   %s   5827         3           5827                 %-5t     3.7.5      3.7.0", addresses[node], memberIDs[node], leader, learner)
	if leader == "0000000000000000" {
		status += "     etcdserver: no leader"
	}
	p.answer(t, "status-"+addresses[node], status+"\n")
}

func (p skewProject) noLeader(t *testing.T, nodes ...string) {
	t.Helper()
	for _, node := range nodes {
		p.status(t, node, "0000000000000000", false)
	}
}

func (p skewProject) omitsUpgrade(t *testing.T, want ...string) string {
	t.Helper()
	p.staleFile(t)
	out, err := p.sync(t, noTerminal(), "--apply")
	calls := p.calls(t)
	if err != nil || slices.Contains(calls, "upgrade:dry") || slices.Contains(calls, "upgrade:run") || !slices.Contains(calls, "tofu:apply") || !strings.Contains(out, "commit and push") {
		t.Fatalf("%v, ran %v:\n%s", err, calls, out)
	}
	contains(t, out, append(want, "this sync does not upgrade")...)
	if strings.Contains(out, held) {
		t.Fatal("the read echoed the tool's output")
	}
	return out
}

func TestSyncCountsOnlyEtcdVoters(t *testing.T) {
	project := func(t *testing.T) skewProject {
		return on(t, "v1.37.4", "v1.36.8", bumped(cp1), bumped(cp2), bumped(cp3), bumped(wk1))
	}
	t.Run("a healthy learner cannot replace a voter", func(t *testing.T) {
		p := project(t)
		p.members(t, cp1, cp2)
		p.cluster().unhealthyEtcd(t, addresses[cp2])
		out := p.omitsUpgrade(t, "etcd of ci has no quorum", "small-cp-2 (10.32.1.12)")
		if strings.Contains(out, "could not read etcd members") {
			t.Fatalf("reported a learner's expected refusal:\n%s", out)
		}
	})
	t.Run("two learners cannot block a healthy voter", func(t *testing.T) {
		p := project(t)
		p.members(t, cp1)
		p.cluster().unhealthyEtcd(t, addresses[cp2])
		p.cluster().unhealthyEtcd(t, addresses[cp3])
		p.upgrades(t)
	})
	t.Run("two voters remain outside the file", func(t *testing.T) {
		p := on(t, "v1.37.4", "v1.36.8", bumped(cp1), bumped(wk1))
		p.topology(t, "v1.37.4", cp1, wk1)
		p.omitsUpgrade(t, "could not verify", memberIDs[cp2], memberIDs[cp3])
	})
	t.Run("no membership answer", func(t *testing.T) {
		p := project(t)
		for _, node := range []string{cp1, cp2, cp3} {
			p.answer(t, "members-"+addresses[node], held)
		}
		p.omitsUpgrade(t, "could not verify", "small-cp-1", "small-cp-2", "small-cp-3")
	})
	t.Run("the voter lists disagree", func(t *testing.T) {
		p := project(t)
		p.answer(t, "members-"+addresses[cp3], strings.Replace(p.stubbed(t, "members-"+addresses[cp3]), "false", "true", 1))
		p.omitsUpgrade(t, "could not verify", "disagree")
	})
	t.Run("the same voter answers twice", func(t *testing.T) {
		p := project(t)
		p.answer(t, "status-"+addresses[cp2], p.stubbed(t, "status-"+addresses[cp1]))
		p.cluster().unhealthyEtcd(t, addresses[cp3])
		p.omitsUpgrade(t, "could not verify", memberIDs[cp2])
	})
	t.Run("two distinct healthy IDs suffice during a leader change", func(t *testing.T) {
		p := project(t)
		p.answer(t, "status-"+addresses[cp2], p.stubbed(t, "status-"+addresses[cp1]))
		p.status(t, cp3, memberIDs[cp3], false)
		p.upgrades(t)
	})
	t.Run("service health lags leader loss", func(t *testing.T) {
		p := project(t)
		p.noLeader(t, cp2)
		p.cluster().unhealthyEtcd(t, addresses[cp3])
		p.omitsUpgrade(t, "etcd of ci has no quorum", "small-cp-2 (10.32.1.12): etcd has no leader")
	})
	t.Run("a learner listed as a voter", func(t *testing.T) {
		p := project(t)
		p.status(t, cp2, memberIDs[cp1], true)
		p.cluster().unhealthyEtcd(t, addresses[cp3])
		p.omitsUpgrade(t, "could not verify", "etcd lists the local learner as a voter")
	})
	t.Run("a learner sees a leader but cannot list voters", func(t *testing.T) {
		p := on(t, "v1.37.4", "v1.36.8", bumped(cp1), bumped(wk1))
		p.topology(t, "v1.37.4", cp1, wk1)
		p.status(t, cp1, memberIDs[cp2], true)
		p.cluster().unhealthyEtcd(t, addresses[cp1])
		p.omitsUpgrade(t, "could not verify etcd quorum", "small-cp-1 (10.32.1.10): etcd is a learner")
	})
	t.Run("the only status read names no leader", func(t *testing.T) {
		p := project(t)
		p.noLeader(t, cp1)
		for _, node := range []string{cp2, cp3} {
			p.answer(t, "status-"+addresses[node], "")
			p.cluster().etcd(t, addresses[node], "exit 1")
		}
		trace, out, err := p.traced(t, "--apply")
		if err != nil {
			t.Fatalf("%v:\n%s\n%s", err, out, trace)
		}
		for _, raw := range []string{"status unavailable", "member list unavailable", "etcdserver: no leader", "PEER URLS"} {
			if strings.Contains(out+trace, raw) {
				t.Errorf("sync echoed %q:\n%s\n%s", raw, out, trace)
			}
		}
		contains(t, out, "etcd has no leader", "once etcd is recovered", "could not read the local etcd member")
		contains(t, trace, "etcd has no quorum")
	})
	t.Run("all services are down and no status answers", func(t *testing.T) {
		p := project(t)
		for _, node := range []string{cp1, cp2, cp3} {
			p.answer(t, "status-"+addresses[node], "")
			p.cluster().unhealthyEtcd(t, addresses[node])
		}
		p.omitsUpgrade(t, "etcd of ci has no quorum", "etcd is not healthy")
	})
	t.Run("no status and one missing service answer", func(t *testing.T) {
		p := project(t)
		for _, node := range []string{cp1, cp2, cp3} {
			p.answer(t, "status-"+addresses[node], "")
			p.cluster().unhealthyEtcd(t, addresses[node])
		}
		p.cluster().etcd(t, addresses[cp3], "exit 1")
		p.omitsUpgrade(t, "could not verify", "etcd is not healthy", "could not read the local etcd member")
	})
	t.Run("a healthy majority without the last answer", func(t *testing.T) {
		p := project(t)
		p.answer(t, "status-"+addresses[cp3], held)
		p.answer(t, "members-"+addresses[cp3], held)
		p.upgrades(t)
	})
	t.Run("the missing answer could give a majority", func(t *testing.T) {
		p := project(t)
		p.cluster().unhealthyEtcd(t, addresses[cp2])
		p.cluster().etcd(t, addresses[cp3], "exit 1")
		p.omitsUpgrade(t, "could not verify", "small-cp-2 (10.32.1.12): etcd is not healthy", "small-cp-3 (10.32.1.13): could not read etcd health")
	})
	t.Run("an unverified quorum still guards a change across a minor", func(t *testing.T) {
		p := behindAMinor(t)
		p.cluster().unhealthyEtcd(t, addresses[cp2])
		p.answer(t, "status-"+addresses[cp3], held)
		out := p.refused(t, changeRefused("v1.36.8", "v1.37.4", everyNode,
			"No upgrade runs without a verified etcd quorum: take the change of the machine configs out, sync, then put it back and sync again once the voters can be checked."))
		contains(t, out, "small-cp-3 (10.32.1.13): could not read the local etcd member")
	})
}
