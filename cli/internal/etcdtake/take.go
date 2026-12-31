// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package etcdtake takes a snapshot of a cluster's etcd, through talosctl.
package etcdtake

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"filippo.io/age"

	"github.com/a-h-i/autark8s/cli/internal/access"
	"github.com/a-h-i/autark8s/cli/internal/etcdsnapshot"
	"github.com/a-h-i/autark8s/cli/internal/runtimedir"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// role may ask etcd's status and take a snapshot, and nothing that changes the cluster.
const role = "os:etcd:backup"

// answerLimit is how long a control plane has to say how its etcd is.
const answerLimit = 15 * time.Second

// stallLimit is how long a snapshot may go without growing; a test shortens it.
var stallLimit = 30 * time.Second

// Taken is a snapshot that was taken.
type Taken struct {
	Path string
	// Node is the control plane it is from.
	Node string
	// Leader says whether etcd had a leader there.
	Leader bool
}

// Take saves the state of the cluster's etcd to a new file in folder, encrypted to the recipients. It asks the control plane named
// node, or without a name one whose etcd has a leader.
func Take(ctx context.Context, env tool.Env, cluster topology.Cluster, node, folder string, to []age.Recipient) (Taken, error) {
	planes, err := controlPlanes(cluster, node)
	if err != nil {
		return Taken{}, err
	}
	certificate, err := access.Mint(ctx, env, cluster.Name, role, 1)
	if err != nil {
		return Taken{}, err
	}
	private, remove, err := runtimedir.Private(ctx, env, cluster.Name)
	if err != nil {
		return Taken{}, err
	}
	defer remove()
	talosconfig, err := certificate.Talosconfig(cluster, private)
	if err != nil {
		return Taken{}, err
	}
	talos := talosctl{env, talosconfig}
	answers := talos.askAll(ctx, cluster, planes)
	if ctx.Err() != nil {
		return Taken{}, ctx.Err()
	}
	from, err := choose(answers, node != "")
	if err != nil {
		return Taken{}, fmt.Errorf("no snapshot of %s was taken: %w", cluster.Name, err)
	}

	work, err := os.MkdirTemp("", "autark8s-snapshot-*")
	if err != nil {
		return Taken{}, err
	}
	defer os.RemoveAll(work)
	plain := filepath.Join(work, "snapshot")
	taken := Taken{Path: filepath.Join(folder, etcdsnapshot.FileName(cluster.Name, time.Now())), Node: from.node.Name, Leader: from.leader}
	err = talos.save(ctx, cluster.Address(from.node), plain)
	if err == nil {
		err = etcdsnapshot.Encrypt(ctx, plain, taken.Path, to)
	}
	if ctx.Err() != nil {
		return Taken{}, ctx.Err()
	}
	if err != nil {
		return Taken{}, fmt.Errorf("no snapshot of %s was taken, from %s: %w", cluster.Name, from.node.Name, err)
	}
	return taken, nil
}

// controlPlanes are the cluster's, or only the one with the name.
func controlPlanes(cluster topology.Cluster, name string) ([]topology.Node, error) {
	var planes []topology.Node
	var names []string
	for _, n := range cluster.Nodes {
		if !n.ControlPlane {
			continue
		}
		if n.Name == name {
			return []topology.Node{n}, nil
		}
		planes, names = append(planes, n), append(names, n.Name)
	}
	if len(planes) == 0 {
		return nil, fmt.Errorf("the cluster %s has no control plane node", cluster.Name)
	}
	if name != "" {
		return nil, fmt.Errorf("%s has no control plane %q: it has %s", cluster.Name, name, strings.Join(names, ", "))
	}
	return planes, nil
}

// answer is what a control plane said of its etcd.
type answer struct {
	node topology.Node
	// leader says that its etcd has one, and leads that it is this one.
	leader, leads bool
	err           error
}

// choose picks the control plane to take a snapshot from: the leader itself, since another may lack the last writes. An etcd without a leader is taken only when it is named.
func choose(answers []answer, named bool) (answer, error) {
	for _, a := range answers {
		if a.leads {
			return a, nil
		}
	}
	var without, silent []string
	for _, a := range answers {
		switch {
		case a.err != nil:
			silent = append(silent, a.node.Name+": "+a.err.Error())
		case a.leader || named:
			return a, nil
		default:
			without = append(without, a.node.Name)
		}
	}
	if len(without) == 0 {
		return answer{}, fmt.Errorf("no control plane gave an answer about its etcd\n%s", strings.Join(silent, "\n"))
	}
	text := fmt.Sprintf("etcd has no leader on %s, so what it holds may be old. To save it as it is, name the control plane: --node %s", strings.Join(without, ", "), without[0])
	return answer{}, errors.New(strings.Join(append([]string{text}, silent...), "\n"))
}

// talosctl asks the cluster's nodes through the hosts' API proxy.
type talosctl struct {
	env    tool.Env
	config string
}

func (t talosctl) run(ctx context.Context, address string, args ...string) ([]byte, error) {
	return t.env.Output(ctx, nil, "talosctl", append([]string{"--talosconfig", t.config, "--nodes", address}, args...)...)
}

// askAll asks every control plane at once whether its etcd has a leader, and returns the answers in their order.
func (t talosctl) askAll(ctx context.Context, cluster topology.Cluster, planes []topology.Node) []answer {
	answers := make([]answer, len(planes))
	var wait sync.WaitGroup
	for i, node := range planes {
		wait.Go(func() {
			limited, cancel := context.WithTimeout(ctx, answerLimit)
			defer cancel()
			out, err := t.run(limited, cluster.Address(node), "etcd", "status")
			answers[i] = answer{node: node, err: err}
			if err == nil {
				answers[i].leader, answers[i].leads, answers[i].err = readStatus(string(out))
			}
		})
	}
	wait.Wait()
	return answers
}

var memberID = regexp.MustCompile(`(?:^|\s)([0-9a-f]{16})(?:\s|$)`)

const noLeader = "0000000000000000"

// readStatus reads the table `talosctl etcd status` prints for one node, whose two IDs are the member's and its leader's.
func readStatus(table string) (leader, leads bool, err error) {
	header, row, _ := strings.Cut(strings.TrimSpace(table), "\n")
	ids := memberID.FindAllStringSubmatch(row, -1)
	if strings.Contains(row, "\n") || len(ids) != 2 || !leaderAfterMember.MatchString(header) {
		return false, false, errors.New("talosctl's answer is not the status of one etcd member")
	}
	return ids[1][1] != noLeader, ids[1][1] == ids[0][1], nil
}

var leaderAfterMember = regexp.MustCompile(`\bMEMBER\b.*\bLEADER\b`)

var errStalled = errors.New("the control plane did not answer: no more of the snapshot came")

// save writes the snapshot of the etcd at address to path. A snapshot can take long, so only one that stops growing is given up.
func (t talosctl) save(ctx context.Context, address, path string) error {
	watched, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	limit := stallLimit
	go func() {
		size, grown := int64(-1), time.Now()
		for {
			select {
			case <-watched.Done():
				return
			case <-time.After(limit / 30):
			}
			if _, err := os.Stat(path); err == nil {
				// All of it is here, and talosctl checks it.
				return
			}
			info, err := os.Stat(path + ".part")
			if err == nil && info.Size() != size {
				size, grown = info.Size(), time.Now()
			}
			if time.Since(grown) > limit {
				stop(errStalled)
				return
			}
		}
	}()
	_, err := t.run(watched, address, "etcd", "snapshot", path)
	if errors.Is(context.Cause(watched), errStalled) {
		return fmt.Errorf("%w for %s", errStalled, limit)
	}
	return err
}
