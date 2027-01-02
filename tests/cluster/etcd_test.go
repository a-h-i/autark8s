// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

func recording(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// The lost3 run pinned talosctl 1.14.7. Second recording: cluster on 1.15.0, client version not recorded.
func TestMemberIdentityFromEachRecording(t *testing.T) {
	for _, tc := range []struct {
		path string
		want []Member
	}{
		{"../scripts/fixtures/lost3/members-lost", []Member{
			{"10.32.1.12", "5d0d12a43b2d2c28", "small-cp-1", false},
			{"10.32.1.12", "6bc3afb201090fb6", "small-cp-2", false},
			{"10.32.1.12", "ebdf4a9814402e31", "small-cp-3", false},
		}},
		{"testdata/members-1.15", []Member{
			{"10.32.1.10", "80735687dfc288d9", "small-cp-3", false},
			{"10.32.1.10", "b485b6c7572acdc6", "small-cp-2", false},
			{"10.32.1.10", "dd3ebf0a315465e0", "small-cp-1", false},
		}},
	} {
		got, err := Members(recording(t, tc.path))
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %+v, %v, want %+v", tc.path, got, err, tc.want)
		}
	}
}

func TestStatusKeepsLeaderAndAppliedIndexSeparateFromMemberAndIndex(t *testing.T) {
	raw := recording(t, "../scripts/fixtures/lost3/status-cp-2")
	want := Status{"10.32.1.12", "6bc3afb201090fb6", "ebdf4a9814402e31", 5489, 3, 5489, false, "3.7.4", "3.7.0", ""}
	if got, err := EtcdStatus(raw); err != nil || got != want {
		t.Errorf("got %+v, %v, want %+v", got, err, want)
	}
	want.Index, want.Leader, want.Learner, want.Errors = 5490, "0000000000000000", true, "etcdserver: no leader"
	raw = strings.Replace(raw, "5489", "5490", 1)
	raw = strings.Replace(raw, "false", "true", 1)
	raw = strings.Replace(raw, "ebdf4a9814402e31", want.Leader, 1)
	raw = strings.TrimSpace(raw) + "     " + want.Errors
	if got, err := EtcdStatus(raw); err != nil || got != want {
		t.Errorf("got %+v, %v, want %+v", got, err, want)
	}
}

func TestUnknownColumnsArePermanentAndUnreadableRowsGiveNoFacts(t *testing.T) {
	m := recording(t, "testdata/members-1.15")
	s := recording(t, "../scripts/fixtures/lost3/status-cp-2")
	for _, tc := range []struct {
		raw     string
		members bool
		want    string
	}{
		{strings.Replace(m, "HOSTNAME", "HOST", 1), true, ErrColumns.Error()},
		{strings.Replace(m, "false", "false   extra", 1), true, ErrColumns.Error()},
		{strings.Replace(s, "RAFT TERM", "TERM", 1), false, ErrColumns.Error()},
		{strings.Replace(s, "STORAGE", "STORAGE   EXTRA", 1), false, ErrColumns.Error()},
		{"", true, "no etcd table"},
		{strings.Split(m, "\n")[0], true, "no etcd rows"},
		{strings.Replace(m, "false", "False", 1), true, "invalid etcd member row 1"},
		{strings.Replace(m, "b485b6c7572acdc6", "bad-id", 1), true, "invalid etcd member row 2"},
		{strings.Replace(s, "5489", "-1", 1), false, "invalid etcd status row"},
		{strings.Replace(s, "40 MB", "40", 1), false, "invalid etcd status row"},
		{s + strings.Split(s, "\n")[1], false, "expected one etcd status row"},
	} {
		var err error
		if tc.members {
			var got []Member
			got, err = Members(tc.raw)
			if got != nil {
				t.Errorf("returned partial members: %+v", got)
			}
		} else {
			var got Status
			got, err = EtcdStatus(tc.raw)
			if got != (Status{}) {
				t.Errorf("returned partial status: %+v", got)
			}
		}
		if err == nil || err.Error() != tc.want || errors.Is(err, ErrColumns) != (tc.want == ErrColumns.Error()) {
			t.Errorf("got %v, want %q", err, tc.want)
		}
	}
}
