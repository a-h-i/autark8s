// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package clusterhealth

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Quorum counts distinct healthy voters and those whose health is unknown. Zero voters means no reliable list.
type Quorum struct {
	Voters, Healthy, Unknown int
	Problems                 []Problem
	lostWithoutList          bool
}

// Problem describes a failed read or unhealthy voter. A voter with no known machine has only its ID.
type Problem struct {
	Name, Address string
	Reason        string
}

// HasMajority says that enough voters are known healthy.
func (q Quorum) HasMajority() bool { return 2*q.Healthy > q.Voters }

// Lost reports a failed majority or direct evidence of loss when no voter list could be read.
func (q Quorum) Lost() bool {
	return q.lostWithoutList || q.Voters > 0 && 2*(q.Healthy+q.Unknown) <= q.Voters
}

// CheckQuorum asks every existing control plane for its service, local member and view of the cluster.
func CheckQuorum(ctx context.Context, env tool.Env, config string, cluster topology.Cluster, planes []topology.Node) Quorum {
	if len(planes) == 0 {
		return Quorum{Problems: []Problem{{Reason: "no existing control plane to ask for etcd members"}}}
	}
	addresses := make([]string, len(planes))
	for i, plane := range planes {
		addresses[i] = cluster.Address(plane)
	}
	var services []Etcd
	var statuses []Status
	var lists []membership
	var wait sync.WaitGroup
	wait.Go(func() { services = EtcdHealth(ctx, env, config, addresses) })
	wait.Go(func() { statuses = Statuses(ctx, env, config, addresses) })
	wait.Go(func() { lists = memberships(ctx, env, config, addresses) })
	wait.Wait()

	var q Quorum
	problem := func(i int, reason string) {
		q.Problems = append(q.Problems, Problem{planes[i].Name, addresses[i], reason})
	}
	var voters []string
	for i, list := range lists {
		if list.err != nil {
			continue
		}
		if voters != nil && !slices.Equal(voters, list.voters) {
			problem(i, "the etcd voter lists disagree")
			return q
		}
		voters = list.voters
	}

	type condition int
	const (
		unknown condition = iota
		down
		working
	)
	byID := make(map[string]condition)
	var answered, withLeader bool
	var failed int
	for i, status := range statuses {
		if status.Err == nil {
			answered = true
			withLeader = withLeader || status.Leader != ""
		}
		service := services[i]
		state := unknown
		switch {
		case status.Learner && len(voters) > 0:
			if slices.Contains(voters, status.Member) {
				problem(i, "etcd lists the local learner as a voter")
			}
		case status.Err == nil && status.Leader == "":
			state = down
			problem(i, "etcd has no leader")
		case service.Err == nil && !service.Healthy:
			state = down
			problem(i, "etcd is not healthy")
		case status.Err != nil:
			problem(i, "could not read the local etcd member: "+status.Err.Error())
		case service.Err != nil:
			problem(i, "could not read etcd health: "+service.Err.Error())
		case status.Learner:
			problem(i, "etcd is a learner")
		default:
			state = working
			if len(voters) == 0 {
				problem(i, "could not read etcd members: "+lists[i].err.Error())
			}
		}
		if state == down {
			failed++
		}
		if status.Err == nil {
			byID[status.Member] = max(byID[status.Member], state)
		}
	}

	q.Voters = len(voters)
	q.lostWithoutList = q.Voters == 0 && (answered && !withLeader || failed == len(planes))
	for _, id := range voters {
		state, found := byID[id]
		if !found {
			q.Problems = append(q.Problems, Problem{Reason: fmt.Sprintf("no control plane reported etcd voter %s", id)})
		}
		switch state {
		case working:
			q.Healthy++
		case unknown:
			q.Unknown++
		}
	}
	return q
}
