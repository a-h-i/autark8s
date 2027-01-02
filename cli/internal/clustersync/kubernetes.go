// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package clustersync holds what changes a cluster: the facts and their gatherers, the guards, each change, and the plans that chain them.
package clustersync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/access"
	"github.com/a-h-i/autark8s/cli/internal/syncplan"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/upgrade"
)

// certificateHours is how long the certificate of one upgrade lasts.
const certificateHours = 12

// noVersionChanged says what a dry run that ends the run leaves.
const noVersionChanged = "no version changed"

// Kubernetes is the upgrade of a cluster's Kubernetes to the version of its file. It prints what talosctl shows, and tells what its
// checks find.
type Kubernetes struct {
	// Again begins the line on carrying on. It is empty where the run says at its end how to go on.
	Again string
	// FailedDry is said after a dry run that failed or took too long, when not empty.
	FailedDry string
	// Quiet shows talosctl's dry run only where it fails.
	Quiet bool
	// Docs is the website's documentation for this CLI.
	Docs string
	// Checked, when not nil, gets what each check read.
	Checked func(Checked)

	cluster topology.Cluster
	run     upgrade.Run
	// tell gets each message as it comes out of the run.
	tell func(syncplan.Message)
	// dir is the run's private folder.
	dir string
}

// NewKubernetes writes a talosconfig into dir, with a certificate that outlasts the upgrade. tell gets each message of the run.
func NewKubernetes(ctx context.Context, env tool.Env, c topology.Cluster, dir string, out, errOut io.Writer, tell func(syncplan.Message)) (Kubernetes, error) {
	certificate, err := access.Mint(ctx, env, c.Name, access.AdminRole, certificateHours)
	if err != nil {
		return Kubernetes{}, err
	}
	talosconfig, err := certificate.Talosconfig(c, dir)
	if err != nil {
		return Kubernetes{}, err
	}
	return Kubernetes{cluster: c, dir: dir, tell: tell, run: upgrade.Run{
		Env: env, Talosconfig: talosconfig, Version: c.KubernetesVersion, Out: out, ErrOut: errOut,
	}}, nil
}

// Preview runs talosctl's dry run and checks etcd and the nodes; it fails where the upgrade can't be offered. It returns what
// the check read.
func (k Kubernetes) Preview(ctx context.Context) (upgrade.State, error) {
	dry := k.run
	var quiet held
	if k.Quiet {
		dry.Out, dry.ErrOut = quiet.streams(k.run.Out, k.run.ErrOut)
	}
	shown, err := dry.Do(ctx, true)
	if err != nil || !shown.Followed() {
		quiet.show()
	}
	if err != nil {
		stopped := k.stopped("the dry run", shown, err, noVersionChanged)
		found := k.check(ctx, nil)
		k.sayStopped(found)
		if k.FailedDry != "" && ctx.Err() == nil {
			k.warn(k.FailedDry)
		}
		return found, stopped
	}
	found := k.check(ctx, nil)
	if ctx.Err() != nil {
		return found, fmt.Errorf("%w; %s", ctx.Err(), noVersionChanged)
	}
	k.say(found)
	if !shown.Followed() {
		return found, fmt.Errorf("autark8s can't follow this talosctl's steps: its dry run of %s showed none it knows, so nothing is upgraded. It follows the talosctl the platform pins", k.cluster.Name)
	}
	if found.Fault() {
		k.warn("an upgrade can stop halfway while this lasts")
	}
	return found, nil
}

// Run runs the upgrade, and where it stops lists what is done, checks again and says how to carry on.
func (k Kubernetes) Run(ctx context.Context) error {
	done, err := k.run.Do(ctx, false)
	if err == nil {
		return nil
	}
	stopped := k.stopped("the upgrade", done, err, "")
	finished := k.finished(done)
	k.listFinished(finished)
	after := k.check(ctx, finished)
	k.sayStopped(after)
	k.carryOn(done, after.Fault())
	return stopped
}

// LeftBehind checks the cluster after an upgrade, and says whether a kubelet is on another version.
func (k Kubernetes) LeftBehind(ctx context.Context) bool {
	after := k.check(ctx, nil)
	after.Wanted = k.run.Version
	k.say(after)
	if after.Behind() {
		return true
	}
	if line := after.Confirmation(); line != "" {
		k.tell(syncplan.Message{Text: line})
	}
	return false
}

// warn tells a warning, which goes to standard error beside what talosctl shows.
func (k Kubernetes) warn(text string) {
	k.tell(syncplan.Message{Text: text, Warning: true, Stderr: true})
}

// say tells what the check found.
func (k Kubernetes) say(s upgrade.State) {
	for _, found := range s.Lines() {
		// A read that failed can quote several lines of a tool.
		lines := strings.Split(found, "\n")
		k.tell(syncplan.Message{Text: lines[0], Lines: lines[1:], Warning: true, Stderr: true})
	}
}

// sayStopped tells what the check found after a run of talosctl that did not end well.
func (k Kubernetes) sayStopped(s upgrade.State) {
	k.say(s)
	if line := s.Gone(k.Docs); line != "" {
		k.warn(line)
	}
}

// stopped is the error of a run of talosctl that did not end well; more is what else the person should know of it.
func (k Kubernetes) stopped(what string, p upgrade.Progress, err error, more string) error {
	var long upgrade.TooLong
	switch {
	case errors.As(err, &long):
		err = fmt.Errorf("%s of %s was stopped: %w", what, k.cluster.Name, k.slow(long))
		if more != "" {
			err = fmt.Errorf("%w; %s", err, more)
		}
		return err
	case errors.Is(err, context.Canceled):
		err = fmt.Errorf("%s of %s was cut off: %w", what, k.cluster.Name, err)
	}
	if more != "" {
		return fmt.Errorf("%w; %s", err, more)
	}
	return err
}

// slow says which step took too long, and what talosctl waited for.
func (k Kubernetes) slow(long upgrade.TooLong) error {
	step, limit := long.Step, upgrade.Lasting(upgrade.Limit)
	switch step.Kind {
	case upgrade.Pull:
		return &tool.Quoted{
			Text: fmt.Sprintf("pulling %s on %s took more than %s", step.Image, k.node(step.Node), limit),
			Err:  fmt.Errorf("pulling an image on %s took more than %s", k.node(step.Node), limit),
		}
	case upgrade.Manifests:
		return fmt.Errorf("updating the manifests took more than %s", limit)
	case upgrade.Component:
		if step.Waiting == "" {
			return fmt.Errorf("%s on %s took more than %s: talosctl had started its update", step.Component, k.node(step.Node), limit)
		}
		return &tool.Quoted{
			Text: fmt.Sprintf("%s on %s took more than %s: the last talosctl said of it was %q", step.Component, k.node(step.Node), limit, step.Waiting),
			Err:  fmt.Errorf("%s on %s took more than %s", step.Component, k.node(step.Node), limit),
		}
	}
	return fmt.Errorf("the start took more than %s: talosctl showed no step", limit)
}

// node names the node at address as the cluster's file does, with the address talosctl prints.
func (k Kubernetes) node(address string) string {
	for _, n := range k.cluster.Nodes {
		if k.cluster.Address(n) == address {
			return upgrade.Named(n.Name, address)
		}
	}
	return address
}

// Checked is what a check of an upgrade read, and after an upgrade that stopped, what that run had finished on each node.
type Checked struct {
	Health   upgrade.State
	Finished []Finished
}

// Finished are the components that an upgrade finished on a node. One that is not in the cluster's file has no name.
type Finished struct {
	Name, Address string
	Components    []string
}

// check reads the health of etcd and the nodes, and tells Checked of it.
func (k Kubernetes) check(ctx context.Context, finished []Finished) upgrade.State {
	found := k.run.Check(ctx, k.cluster, k.dir)
	if k.Checked != nil {
		k.Checked(Checked{found, finished})
	}
	return found
}

// finished is every node of the cluster's file with what this run finished on it, then any other node that talosctl named.
func (k Kubernetes) finished(p upgrade.Progress) []Finished {
	var all []Finished
	for _, n := range k.cluster.Nodes {
		address := k.cluster.Address(n)
		all = append(all, Finished{n.Name, address, p.Done(address)})
	}
	for _, a := range p.Addresses() {
		if !slices.ContainsFunc(all, func(f Finished) bool { return f.Address == a }) {
			all = append(all, Finished{"", a, p.Done(a)})
		}
	}
	return all
}

// listFinished tells what this run finished on each node.
func (k Kubernetes) listFinished(all []Finished) {
	var nodes []string
	for _, f := range all {
		done := strings.Join(f.Components, ", ")
		if done == "" {
			done = "nothing"
		}
		nodes = append(nodes, fmt.Sprintf("  %s: %s", k.node(f.Address), done))
	}
	k.tell(syncplan.Message{Text: "this run finished, on each node:", Lines: nodes, Stderr: true})
}

// carryOn says how a stopped upgrade carries on; fault when the check found one, which the lines above name.
func (k Kubernetes) carryOn(p upgrade.Progress, fault bool) {
	once := "the cluster is healthy"
	if step := p.Step(); step.Node != "" {
		once = k.node(step.Node) + " is healthy"
	}
	if fault {
		once = "that is fixed"
	}
	switch {
	case k.Again == "":
		k.warn("the upgrade carries on from there once " + once)
	case fault:
		k.warn(k.Again + " once that is fixed: it carries on from there")
	default:
		k.warn(k.Again + ": it carries on from there once " + once)
	}
}
