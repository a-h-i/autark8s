// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"maps"
	"testing"
)

func TestVoters(t *testing.T) {
	planes := map[string]string{"a": "10", "b": "12", "c": "13"}
	before := map[string]string{"a": "aa", "b": "bb", "c": "cc"}
	for _, tc := range []struct {
		name   string
		change func([]EtcdReply)
		want   string
	}{
		{"new leader", func(r []EtcdReply) {
			for i := range r {
				r[i].Status.Leader = "bb"
			}
		}, ""},
		{"missing plane", func(r []EtcdReply) { r[2] = r[1] }, "duplicate"},
		{"member missing", func(r []EtcdReply) { r[1].Members = r[1].Members[:2] }, "voter count"},
		{"wrong reporter", func(r []EtcdReply) { r[0].Members[1].Node = "13" }, "reporter"},
		{"learner", func(r []EtcdReply) { r[0].Members[0].Learner = true }, "learner"},
		{"status learner", func(r []EtcdReply) { r[1].Status.Learner = true }, "learner"},
		{"disagreement", func(r []EtcdReply) { r[0].Members[1].ID = "other" }, "voters changed"},
		{"replaced", func(r []EtcdReply) {
			for i := range r {
				r[i].Members[2].ID = "new"
			}
			r[2].Status.Member = "new"
		}, "voters changed"},
		{"duplicate ID", func(r []EtcdReply) { r[2].Members[2].ID = "aa" }, "invalid voter"},
		{"leader absent", func(r []EtcdReply) { r[1].Status.Leader = "0000000000000000" }, "leader outside"},
		{"two leaders", func(r []EtcdReply) { r[2].Status.Leader = "cc" }, "leaders disagree"},
		{"stale status", func(r []EtcdReply) { r[1].Status.Member = "aa" }, "member ID"},
		{"election and alarm", func(r []EtcdReply) { r[1].Status.Leader = "bb"; r[2].Status.Errors = "alarm" }, "reported errors"},
		{"no leader reported", func(r []EtcdReply) {
			r[1].Status.Errors = "etcdserver: no leader"
			r[1].Status.Leader = "0000000000000000"
		}, "no leader"},
		{"no leader and learner", func(r []EtcdReply) { r[1].Status.Errors = "etcdserver: no leader"; r[1].Status.Learner = true }, "learner"},
		{"no leader and changed voter", func(r []EtcdReply) { r[1].Status.Errors = "etcdserver: no leader"; r[1].Members[2].ID = "new" }, "voters changed"},
		{"alarm", func(r []EtcdReply) { r[0].Status.Errors = "alarm" }, "reported errors"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var replies []EtcdReply
			for _, name := range []string{"a", "b", "c"} {
				ip := planes[name]
				replies = append(replies, EtcdReply{[]Member{{ip, "aa", "a", false}, {ip, "bb", "b", false}, {ip, "cc", "c", false}}, Status{Node: ip, Member: before[name], Leader: "aa"}})
			}
			got, err := Voters(planes, replies, nil)
			if err != nil || !maps.Equal(got, before) {
				t.Fatalf("baseline %v: %v", got, err)
			}
			tc.change(replies)
			_, err = Voters(planes, replies, got)
			wantReason(t, err, tc.want)
		})
	}
}
