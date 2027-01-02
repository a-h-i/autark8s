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
}

// Problem describes a failed read or unhealthy voter. A voter with no known machine has only its ID.
type Problem struct {
	Name, Address string
	Reason        string
}

// HasMajority says that enough voters are known healthy.
func (q Quorum) HasMajority() bool { return 2*q.Healthy > q.Voters }

// Lost says that even if every unknown voter were healthy there would be no majority.
func (q Quorum) Lost() bool { return q.Voters > 0 && 2*(q.Healthy+q.Unknown) <= q.Voters }

// CheckQuorum asks every existing control plane for its service, local member and view of the cluster.
func CheckQuorum(ctx context.Context, env tool.Env, config string, cluster topology.Cluster, planes []topology.Node) Quorum {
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
			problem(i, "could not read etcd members: "+list.err.Error())
			continue
		}
		if voters != nil && !slices.Equal(voters, list.voters) {
			problem(i, "the etcd voter lists disagree")
			return q
		}
		voters = list.voters
	}
	if len(voters) == 0 {
		if len(planes) == 0 {
			q.Problems = append(q.Problems, Problem{Reason: "no existing control plane to ask for etcd members"})
		}
		return q
	}

	q.Voters = len(voters)
	for i, status := range statuses {
		if status.Err != nil {
			problem(i, "could not read the local etcd member: "+status.Err.Error())
		}
	}
	for _, id := range voters {
		i := slices.IndexFunc(statuses, func(s Status) bool { return s.Member == id })
		switch {
		case i < 0:
			q.Unknown++
			q.Problems = append(q.Problems, Problem{Reason: fmt.Sprintf("no control plane reported etcd voter %s", id)})
		case statuses[i].Learner:
			q.Unknown++
			problem(i, "etcd lists the local learner as a voter")
		case services[i].Err != nil:
			q.Unknown++
			problem(i, "could not read etcd health: "+services[i].Err.Error())
		case !services[i].Healthy:
			problem(i, "etcd is not healthy")
		default:
			q.Healthy++
		}
	}
	return q
}
