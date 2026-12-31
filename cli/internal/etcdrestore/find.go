// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package etcdrestore starts a cluster's etcd from a snapshot, through talosctl.
package etcdrestore

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/access"
	"github.com/a-h-i/autark8s/cli/internal/runtimedir"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

const stepsByHand = "https://autark8s.org/docs/latest/procedures/start-etcd-from-a-snapshot/"

// AnswerLimit is how long a control plane has for each answer; a test shortens it.
var AnswerLimit = 15 * time.Second

// Talos asks a cluster's control planes, with a certificate of its own.
type Talos struct {
	env     tool.Env
	config  string
	cluster topology.Cluster
}

// Connect makes the certificate; remove deletes it.
func Connect(ctx context.Context, env tool.Env, cluster topology.Cluster) (t Talos, remove func(), err error) {
	certificate, err := access.Mint(ctx, env, cluster.Name, access.AdminRole, 1)
	if err != nil {
		return Talos{}, nil, err
	}
	private, remove, err := runtimedir.Private(ctx, env, cluster.Name)
	if err != nil {
		return Talos{}, nil, err
	}
	config, err := certificate.Talosconfig(cluster, private)
	if err != nil {
		remove()
		return Talos{}, nil, err
	}
	return Talos{env, config, cluster}, remove, nil
}

func (t Talos) run(ctx context.Context, address string, args ...string) (string, error) {
	out, err := t.env.Output(ctx, nil, "talosctl", append([]string{"--talosconfig", t.config, "--nodes", address}, args...)...)
	return string(out), err
}

// ask is run for a question, which has AnswerLimit.
func (t Talos) ask(ctx context.Context, address string, args ...string) (string, error) {
	limited, cancel := context.WithTimeout(ctx, AnswerLimit)
	defer cancel()
	return t.run(limited, address, args...)
}

// state is what a control plane's answers say of a restore.
type state int

const (
	unclear state = iota
	silent
	tooOld
	hasEtcd
	notReady
	waits
)

type plane struct {
	name, address string
	state         state
	// why is the fault behind silent and unclear.
	why error
	// said is the error its membership status shows.
	said string
}

// Target is the control plane to restore on.
type Target struct {
	Name, Address string
	// Time is the node's.
	Time time.Time
	// Gone are the control planes that were named as gone and don't answer.
	Gone []Absent
	// said is the error its membership status showed before the restore.
	said string
}

// Absent is a control plane without an answer.
type Absent struct {
	Name string
	Why  error
}

// Find asks every control plane, and gives the one named node, or without a name the first that waits for a bootstrap. It refuses
// unless each of the others waits too, or doesn't answer and is one of gone.
func (t Talos) Find(ctx context.Context, node string, gone []string) (Target, error) {
	var planes []plane
	for _, n := range t.cluster.Nodes {
		if n.ControlPlane {
			planes = append(planes, plane{name: n.Name, address: t.cluster.Address(n)})
		}
	}
	var wait sync.WaitGroup
	for i := range planes {
		wait.Go(func() { t.look(ctx, &planes[i]) })
	}
	wait.Wait()
	if ctx.Err() != nil {
		return Target{}, ctx.Err()
	}
	target, err := choose(planes, node, gone)
	if err != nil {
		return Target{}, err
	}
	said, err := t.ask(ctx, target.Address, "time")
	if err == nil {
		target.Time, err = nodeTime(said)
	}
	if err != nil {
		return Target{}, fmt.Errorf("the time of %s could not be read, for which it has to reach its first time server: %w", target.Name, err)
	}
	return target, nil
}

// choose picks the control plane to restore on, or refuses.
func choose(planes []plane, node string, gone []string) (Target, error) {
	var target *plane
	var absent []Absent
	var refusals []string
	for i, p := range planes {
		named := node == p.name
		switch p.state {
		case waits:
			if named || node == "" && target == nil {
				target = &planes[i]
			}
			continue
		case silent:
			if !named && slices.Contains(gone, p.name) {
				absent = append(absent, Absent{p.name, p.why})
				continue
			}
			refusals = append(refusals, fmt.Sprintf("%s does not answer, and may still run etcd: %v\nIf it is starting, wait and run this again. Only when the checks on the hosts show that it is gone, name it: --gone %s", p.name, p.why, p.name))
		case tooOld:
			refusals = append(refusals, fmt.Sprintf("%s runs a Talos older than 1.15, such as 1.14, which this command can't restore on. The steps by hand are in %s", p.name, stepsByHand))
		case hasEtcd:
			refusals = append(refusals, fmt.Sprintf("%s has an etcd already, which runs or has data. A restore beside it makes a second cluster. If you restored on it just now, look at `talosctl -n %s service etcd`: Running and OK means that the restore is done", p.name, p.address))
		case notReady:
			refusals = append(refusals, p.name+" still installs or starts: wait until its machine stage is running and its etcd waits to join, then run this again")
		default:
			refusals = append(refusals, fmt.Sprintf("nothing shows whether %s has an etcd: %v", p.name, p.why))
		}
	}
	if len(refusals) > 0 {
		return Target{}, errors.New(strings.Join(refusals, "\n"))
	}
	if target == nil && node != "" {
		return Target{}, fmt.Errorf("the cluster has no control plane %q", node)
	}
	if target == nil {
		return Target{}, errors.New("no control plane waits for a restore")
	}
	return Target{Name: target.name, Address: target.address, Gone: absent, said: target.said}, nil
}

// look asks the control plane how it is. Only one that gives no answer at all is silent.
func (t Talos) look(ctx context.Context, p *plane) {
	version, err := t.ask(ctx, p.address, "version")
	if err != nil {
		p.state, p.why = silent, err
		return
	}
	old, err := before115(version)
	if err != nil {
		p.why = err
		return
	}
	if old {
		p.state = tooOld
		return
	}
	_, err = t.ask(ctx, p.address, "service", "etcd")
	if err == nil {
		p.state = hasEtcd
		return
	}
	if !strings.Contains(err.Error(), `service "etcd" is not registered`) {
		p.why = err
		return
	}
	machine, err := t.get(ctx, p.address, "machinestatus")
	if err != nil {
		p.why = err
		return
	}
	membership, err := t.get(ctx, p.address, "etcdmembershipstatus")
	if err != nil {
		p.why = err
		return
	}
	p.said = membership.Error
	p.state = ofMembership(membership, machine.Stage)
}

// ofMembership is the state of a control plane that runs no etcd. One that joins with a member's ID still has that member's data.
func ofMembership(membership spec, stage string) state {
	switch {
	case membership.MemberID != "":
		return hasEtcd
	case membership.Phase == "joining" && stage == "running":
		return waits
	case membership.Phase == "" || membership.Phase == "preparing" || membership.Phase == "joining":
		return notReady
	}
	return hasEtcd
}

// spec has the fields that are read of a machinestatus and an etcdmembershipstatus.
type spec struct {
	Stage, Phase, Error string
	MemberID            string `yaml:"memberID"`
}

// get reads the node's one resource of the kind; it is empty while the node has none.
func (t Talos) get(ctx context.Context, address, kind string) (spec, error) {
	out, err := t.ask(ctx, address, "get", kind, "--output", "yaml")
	if err != nil {
		return spec{}, err
	}
	var resource struct{ Spec spec }
	file, err := yamledit.Parse([]byte(out))
	if err == nil {
		err = file.Docs()[0].Decode(&resource)
	}
	if err != nil {
		return spec{}, fmt.Errorf("talosctl's answer is not a %s", kind)
	}
	return resource.Spec, nil
}

var serverTag = regexp.MustCompile(`(?s)\nServer:.*?\n\s*Tag:\s+v(\d+)\.(\d+)\.`)

// before115 reads what `talosctl version` prints for one node.
func before115(version string) (bool, error) {
	match := serverTag.FindStringSubmatch(version)
	if match == nil {
		return false, errors.New("talosctl's answer has no version of the node")
	}
	major, _ := strconv.Atoi(match[1])
	minor, _ := strconv.Atoi(match[2])
	return major < 1 || major == 1 && minor < 15, nil
}

var goTime = regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d:\d\d(\.\d+)? \+0000 UTC`)

// nodeTime reads the first time that `talosctl time` prints, which is the node's; its time server's follows.
func nodeTime(table string) (time.Time, error) {
	found := goTime.FindString(table)
	if found == "" {
		return time.Time{}, errors.New("talosctl's answer is not a node's time")
	}
	return time.Parse("2006-01-02 15:04:05.999999999 -0700 MST", found)
}
