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

func (p upgradeProject) etcdCommands() string {
	return `*" etcd snapshot "*)
	echo snapshot >>` + p.answers + `/calls
	. ` + p.answers + `/snapshot; exit ;;
*" etcd status "*)
	[ ! -f ` + p.answers + `/offline ] || { echo ` + held + ` >&2; exit 1; }
	[ -s ` + p.answers + `/status-$4 ] || { echo "status unavailable" >&2; exit 1; }
	cat ` + p.answers + `/status-$4; exit ;;
*" etcd members "*)
	case "$(cat ` + p.answers + `/status-$4)" in
	*0000000000000000*)
		echo "NODE   ID   HOSTNAME   PEER URLS   CLIENT URLS   LEARNER"
		echo "error from node $4: rpc error: code = Unknown desc = etcdserver: no leader" >&2
		exit 1 ;;
	""|*"   true "*) echo "member list unavailable" >&2; exit 1 ;;
	esac
	cat ` + p.answers + `/members-$4; exit ;;
`
}

var memberIDs = map[string]string{cp1: "5d0d12a43b2d2c28", cp2: "6bc3afb201090fb6", cp3: "ebdf4a9814402e31"}

// members gives each control plane its local status and the same membership, with the others still learners.
func (p upgradeProject) members(t *testing.T, voters ...string) {
	t.Helper()
	for _, node := range []string{cp1, cp2, cp3} {
		address := addresses[node]
		p.status(t, node, memberIDs[voters[0]], !slices.Contains(voters, node))
		table := "NODE         ID                 HOSTNAME     PEER URLS                 CLIENT URLS               LEARNER\n"
		for _, member := range []string{cp1, cp2, cp3} {
			table += fmt.Sprintf("%s   %s   %s   https://%s:2380   https://%s:2379   %t\n", address, memberIDs[member], member, addresses[member], addresses[member], !slices.Contains(voters, member))
		}
		p.script(t, "members-"+address, table)
	}
}

func (p upgradeProject) status(t *testing.T, node, leader string, learner bool) {
	t.Helper()
	status := "NODE         MEMBER             DB SIZE   IN USE            LEADER             RAFT INDEX   RAFT TERM   RAFT APPLIED INDEX   LEARNER   PROTOCOL   STORAGE   ERRORS\n"
	status += fmt.Sprintf("%s   %s   43 MB     43 MB (100.00%%)   %s   5827         3           5827                 %-5t     3.7.5      3.7.0", addresses[node], memberIDs[node], leader, learner)
	if leader == "0000000000000000" {
		status += "     etcdserver: no leader"
	}
	p.script(t, "status-"+addresses[node], status+"\n")
}

func (p upgradeProject) noLeader(t *testing.T, nodes ...string) {
	t.Helper()
	for _, node := range nodes {
		p.status(t, node, "0000000000000000", false)
	}
}

func TestUpgradeNeedsAVerifiedEtcdMajority(t *testing.T) {
	for name, c := range map[string]struct {
		breakEtcd      func(*testing.T, upgradeProject)
		reason, detail string
	}{
		"lost": {func(t *testing.T, p upgradeProject) { p.noLeader(t, cp1, cp2, cp3) }, "etcd of small has no quorum", "small-cp-1 (10.32.1.10): etcd has no leader"},
		"unknown": {func(t *testing.T, p upgradeProject) {
			for _, node := range []string{cp1, cp2, cp3} {
				p.script(t, "members-"+addresses[node], held)
			}
		}, "could not verify etcd quorum on small", "small-cp-2 (10.32.1.12): could not read etcd members"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newUpgradeProject(t)
			c.breakEtcd(t, p)
			out, err := p.upgrade(t, noTerminal(), "--apply")
			if err == nil || len(p.calls(t)) != 0 || strings.Contains(out, "etcd snapshot") {
				t.Fatalf("got %v, ran %v", err, p.calls(t))
			}
			contains(t, out+err.Error(), c.reason, c.detail, "run `autark8s cluster upgrade small` again")
		})
	}
}
