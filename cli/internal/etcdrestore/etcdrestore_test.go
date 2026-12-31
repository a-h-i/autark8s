// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package etcdrestore

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestOnlyAControlPlaneWithoutAnyAnswerIsExcusedAsGone(t *testing.T) {
	why := errors.New("a fault")
	for name, c := range map[string]struct {
		others  state
		refuses string
	}{
		"silent":       {silent, ""},
		"unclear":      {unclear, "nothing shows whether cp-2 has an etcd: a fault"},
		"with an etcd": {hasEtcd, "cp-2 has an etcd already"},
		"not ready":    {notReady, "cp-2 still installs or starts"},
		"too old":      {tooOld, "cp-2 runs a Talos older than 1.15"},
	} {
		target, err := choose([]plane{{name: "cp-1", state: waits}, {name: "cp-2", state: c.others, why: why}}, "", []string{"cp-2"})
		switch {
		case c.refuses == "" && (err != nil || target.Name != "cp-1" || len(target.Gone) != 1):
			t.Errorf("%s: %+v, %v", name, target, err)
		case c.refuses != "" && (err == nil || !strings.Contains(err.Error(), c.refuses)):
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheNamedControlPlaneHasToBeOneThatWaits(t *testing.T) {
	planes := []plane{{name: "cp-1", state: waits}, {name: "cp-2", state: silent, why: errors.New("a fault")}}
	if _, err := choose(planes, "cp-2", []string{"cp-2"}); err == nil || !strings.Contains(err.Error(), "cp-2 does not answer") {
		t.Errorf("one that is gone: %v", err)
	}
	if _, err := choose(planes[:1], "worker-1", nil); err == nil || !strings.Contains(err.Error(), `no control plane "worker-1"`) {
		t.Errorf("one that is none: %v", err)
	}
}

func TestAControlPlaneThatHoldsAMembersDataDoesNotWait(t *testing.T) {
	for _, c := range []struct {
		membership spec
		stage      string
		want       state
	}{
		{spec{Phase: "joining"}, "running", waits},
		{spec{Phase: "joining"}, "installing", notReady},
		{spec{Phase: "preparing"}, "running", notReady},
		{spec{}, "booting", notReady},
		{spec{Phase: "joining", MemberID: "5d0d12a43b2d2c28"}, "running", hasEtcd},
		{spec{Phase: "learner", MemberID: "5d0d12a43b2d2c28"}, "running", hasEtcd},
		{spec{Phase: "member"}, "running", hasEtcd},
		{spec{Phase: "left"}, "running", hasEtcd},
	} {
		if got := ofMembership(c.membership, c.stage); got != c.want {
			t.Errorf("%+v, %s: %v, want %v", c.membership, c.stage, got, c.want)
		}
	}
}

func TestAnOldRefusalIsNotTakenForANewOne(t *testing.T) {
	const (
		waiting = "error getting etcd member list: context deadline exceeded"
		first   = "failed to recover etcd from the snapshot: expected sha256 [1], got [2]"
		second  = "failed to recover etcd from the snapshot: expected sha256 [1], got [3]"
	)
	for _, c := range []struct {
		before, now string
		want        bool
	}{
		{waiting, waiting, false},
		{waiting, "", false},
		{"", first, true},
		{waiting, first, true},
		{waiting, first + "; " + waiting, true},
		{first + "; " + waiting, first + "; " + waiting, false},
		{first + "; " + waiting, first + "; no endpoints", false},
		{first, first + "; " + waiting, false},
		{first + "; " + waiting, second + "; " + waiting, true},
		{first + "; " + waiting, first, true}, // the same file again
	} {
		if got := refusedSince(c.before, c.now); got != c.want {
			t.Errorf("before %q, now %q: %v", c.before, c.now, got)
		}
	}
}

func TestOnlyAnErrorThatShowsThatNothingStartedSaysSo(t *testing.T) {
	for text, want := range map[string]bool{
		"error uploading snapshot: rpc error: code = Unavailable desc = EOF":                                    true,
		"error executing bootstrap: rpc error: code = FailedPrecondition desc = bootstrap is not available yet": true,
		"error executing bootstrap: rpc error: code = AlreadyExists desc = etcd data directory is not empty":    true,
		"error executing bootstrap: rpc error: code = Unavailable desc = error reading from server: EOF":        false,
		"error executing bootstrap: rpc error: code = DeadlineExceeded desc = context deadline exceeded":        false,
		"signal: killed": false,
	} {
		if got := notTaken(errors.New(text)); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}

func TestTheNodesTimeIsNotItsTimeServers(t *testing.T) {
	got, err := nodeTime("NODE   NTP-SERVER   NODE-TIME   NTP-SERVER-TIME\n10.32.1.10   a   2027-01-02 03:04:05.678 +0000 UTC   2027-01-02 03:04:07 +0000 UTC\n")
	if want := time.Date(2027, 1, 2, 3, 4, 5, 678e6, time.UTC); err != nil || !got.Equal(want) {
		t.Errorf("%v, %v", got, err)
	}
	if got, err := nodeTime("NODE   NTP-SERVER   NODE-TIME   NTP-SERVER-TIME\n"); err == nil {
		t.Errorf("no time gives %v", got)
	}
}
