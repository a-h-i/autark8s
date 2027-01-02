// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"errors"
	"fmt"
	"maps"
)

var ErrLeaders = errors.New("etcd leaders disagree")

var ErrNoLeader = errors.New("etcdserver: no leader")

type EtcdReply struct {
	Members []Member
	Status  Status
}

func (r EtcdReply) voters(planes map[string]string) (map[string]string, error) {
	s := r.Status
	if s.Errors != "" && s.Errors != ErrNoLeader.Error() {
		return nil, errors.New("etcd status reported errors")
	}
	if len(r.Members) != len(planes) {
		return nil, errors.New("unexpected etcd voter count")
	}
	votes := make(map[string]string)
	ids := make(map[string]bool)
	for _, m := range r.Members {
		if m.Node != s.Node {
			return nil, errors.New("etcd reporter mismatch")
		}
		if m.Learner || s.Learner {
			return nil, errors.New("unexpected etcd learner")
		}
		if planes[m.Host] == "" || votes[m.Host] != "" || m.ID == "" || m.ID == "0000000000000000" || ids[m.ID] {
			return nil, errors.New("invalid voter name or ID")
		}
		votes[m.Host] = m.ID
		ids[m.ID] = true
	}
	if !ids[s.Leader] && !(s.Errors == ErrNoLeader.Error() && s.Leader == "0000000000000000") {
		return nil, errors.New("etcd leader outside voter set")
	}
	return votes, nil
}

// planes maps control planes to their addresses. A nil baseline establishes the original voter IDs.
func Voters(planes map[string]string, replies []EtcdReply, before map[string]string) (map[string]string, error) {
	if len(planes) == 0 || len(replies) != len(planes) {
		return nil, errors.New("need one etcd reply per control plane")
	}
	hosts := make(map[string]string)
	for name, ip := range planes {
		if name == "" || ip == "" || hosts[ip] != "" {
			return nil, errors.New("invalid control plane address map")
		}
		hosts[ip] = name
	}
	var leader string
	var election error
	for _, r := range replies {
		s := r.Status
		host := hosts[s.Node]
		if host == "" {
			return nil, errors.New("duplicate or unknown etcd responder")
		}
		delete(hosts, s.Node)
		votes, err := r.voters(planes)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", host, err)
		}
		if votes[host] != s.Member {
			return nil, fmt.Errorf("%s: wrong etcd member ID", host)
		}
		if before == nil {
			before = votes
		}
		if !maps.Equal(before, votes) {
			return nil, fmt.Errorf("%s: etcd voters changed or disagree", host)
		}
		if s.Errors == ErrNoLeader.Error() {
			election = ErrNoLeader
			continue
		}
		if election == nil && leader != "" && leader != s.Leader {
			election = ErrLeaders
		}
		leader = s.Leader
	}
	return before, election
}
