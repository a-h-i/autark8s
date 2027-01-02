// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clusterhealth

import (
	"slices"
	"strings"
	"testing"
)

const header = "NODE         MEMBER             DB SIZE   IN USE            LEADER             RAFT INDEX   RAFT TERM   RAFT APPLIED INDEX   LEARNER   PROTOCOL   STORAGE   ERRORS\n"

// The rows are recorded from the dev platform.
func TestOnlyAClearAnswerSaysThatEtcdHasALeader(t *testing.T) {
	const (
		leads = "10.32.1.12   a784cee9de3b196f   43 MB     24 MB (55.63%)   a784cee9de3b196f   11215        3           11215                false     3.7.4      3.7.0     \n"
		alone = "10.32.1.12   a784cee9de3b196f   43 MB     21 MB (48.53%)   0000000000000000   11540        3           11540                false     3.7.4      3.7.0     etcdserver: no leader\n"
	)
	for name, c := range map[string]struct {
		table                string
		leader, leads, fault bool
	}{
		"it leads":            {header + leads, true, true, false},
		"another leads":       {header + strings.Replace(leads, "a784cee9de3b196f", "6d7200ca83ed11b2", 1), true, false, false},
		"none":                {header + alone, false, false, false},
		"none, and no error":  {header + strings.Replace(alone, "etcdserver: no leader", "", 1), false, false, false},
		"nothing":             {"", false, false, true},
		"no row":              {header, false, false, true},
		"no header":           {leads, false, false, true},
		"two rows":            {header + leads + alone, false, false, true},
		"no leader's ID":      {header + strings.Replace(leads, "a784cee9de3b196f   11215", "11215", 1), false, false, true},
		"other columns first": {strings.Replace(strings.Replace(header, "MEMBER", "X", 1), "LEADER", "MEMBER", 1) + leads, false, false, true},
	} {
		status, err := ReadStatus("10.32.1.12", c.table)
		leader, leads := status.Leader != "", status.Leader != "" && status.Leader == status.Member
		if leader != c.leader || leads != c.leads || (err != nil) != c.fault {
			t.Errorf("%s: %v, %v, %v", name, leader, leads, err)
		}
	}
}

func TestStatusIdentifiesTheLocalMember(t *testing.T) {
	const row = "10.32.1.12   6bc3afb201090fb6   40 MB   40 MB (100.00%)   ebdf4a9814402e31   5489   3   5489   true   3.7.4   3.7.0"
	want := Status{Member: "6bc3afb201090fb6", Leader: "ebdf4a9814402e31", Learner: true}
	if got, err := ReadStatus("10.32.1.12", header+row); err != nil || got != want {
		t.Fatalf("got %+v, %v, want %+v", got, err, want)
	}
	for name, broken := range map[string]string{
		"another node":     strings.Replace(row, ".12", ".13", 1),
		"zero member":      strings.Replace(row, want.Member, "0000000000000000", 1),
		"unknown role":     strings.Replace(row, "true", "?", 1),
		"ID in error text": strings.Replace(row, want.Leader, "missing", 1) + "   " + want.Leader,
	} {
		if _, err := ReadStatus("10.32.1.12", header+broken); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

func TestVotersIncludeAnUnstartedMemberAndNeverALearner(t *testing.T) {
	const (
		columns  = "NODE         ID                 HOSTNAME     PEER URLS                 CLIENT URLS               LEARNER\n"
		voter    = "10.32.1.12   6bc3afb201090fb6   small-cp-2   https://10.32.1.12:2380   https://10.32.1.12:2379   false\n"
		starting = "10.32.1.12   5d0d12a43b2d2c28                https://10.32.1.10:2380                             false\n"
		learner  = "10.32.1.12   ebdf4a9814402e31   small-cp-3   https://10.32.1.13:2380   https://10.32.1.13:2379   true\n"
	)
	want := []string{"5d0d12a43b2d2c28", "6bc3afb201090fb6"}
	if got, err := readVoters("10.32.1.12", columns+voter+learner+starting); err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %v, %v, want %v", got, err, want)
	}
	for name, broken := range map[string]string{
		"no header":        voter,
		"no rows":          columns,
		"no voters":        columns + learner,
		"duplicate ID":     columns + voter + voter,
		"different source": columns + voter + strings.Replace(learner, ".12", ".13", 1),
		"truncated":        columns + voter + strings.TrimSuffix(starting, "false\n"),
		"bad ID":           columns + voter + strings.Replace(learner, "ebdf", "xxxx", 1),
		"wrong header":     strings.Replace(columns, "LEARNER", "VOTER", 1) + voter,
	} {
		if got, err := readVoters("10.32.1.12", broken); err == nil || got != nil {
			t.Errorf("%s gave %v, %v", name, got, err)
		}
	}
}
