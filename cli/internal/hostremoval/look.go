// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hostremoval

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/openssh"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Look refuses a wrong name the choices or the folder hold, then reads the project's topology, the host's part of every cluster's state, and whether the host answers. It changes no file of the project, and fails when any of them can't be read.
func Look(ctx context.Context, env tool.Env, host string, choices ...Choice) (Seen, error) {
	hosts, err := topology.Hosts(env.Root())
	if err != nil {
		return Seen{}, err
	}
	seen := Seen{Host: host, Hosts: hosts, Root: env.Root()}
	if err := topology.CheckName(topology.HostKind, host); err != nil {
		return Seen{}, err
	}
	if !slices.Contains(hosts, host) {
		return Seen{}, topology.NoHostFile(host)
	}
	names, err := topology.Clusters(env.Root())
	if err != nil {
		return Seen{}, err
	}
	checked, err := checkNames(host, names, choices, func(kind topology.Kind, name string) ([]byte, error) {
		return topology.ReadNamed(env.Root(), kind, name)
	})
	if err != nil {
		return Seen{}, err
	}
	seen.destinations = checked.destinations
	for _, name := range names {
		c, err := lookAt(ctx, env, name, host, checked.clusters[name])
		if err != nil {
			return Seen{}, fmt.Errorf("%s: %w\nif %s was never built, move %s out of that folder, run the command again, and put it back without %s in it",
				name, err, name, topology.ClusterFile("", name), host)
		}
		seen.Clusters = append(seen.Clusters, c)
	}
	if len(seen.VMs()) == 0 {
		return seen, nil
	}
	if seen.Address, err = topology.ReadHostAddress(env.Root(), host); err != nil {
		return Seen{}, err
	}
	seen.Answers, err = Answers(ctx, env, seen.Address)
	return seen, err
}

// lookAt reads one cluster; raw is its file as its name was checked, or nil when it could not be read then.
func lookAt(ctx context.Context, env tool.Env, name, host string, raw []byte) (Cluster, error) {
	path := topology.ClusterFile(env.Root(), name)
	var err error
	if raw == nil {
		if raw, err = os.ReadFile(path); err != nil {
			return Cluster{}, err
		}
	}
	c := Cluster{Name: name, file: raw}
	if c.Topology, err = topology.ParseCluster(path, raw); err != nil {
		return c, err
	}
	if c.root, err = tofu.OpenCluster(ctx, env, name); err != nil {
		return c, err
	}
	if err := initialise(ctx, env.Root(), c.root); err != nil {
		return c, err
	}
	c.State, err = c.root.OnHost(ctx, host)
	return c, err
}

// initialise runs tofu init, which reading the state needs, and puts the provider lock file back as it was.
func initialise(ctx context.Context, project string, root tofu.Root) error {
	lock := filepath.Join(project, root.LockFile())
	before, readErr := os.ReadFile(lock)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return readErr
	}
	_, err := root.Init(ctx)
	after, _ := os.ReadFile(lock)
	switch {
	case bytes.Equal(before, after):
		return err
	case readErr != nil:
		return errors.Join(err, os.Remove(lock))
	}
	return errors.Join(err, os.WriteFile(lock, before, 0o644))
}

// answerLimit is how long a host has to answer.
const answerLimit = 5 * time.Second

// Answers says whether something answers for the host at address: on its SSH port, or to the operator's ssh, whose settings may lead through a jump host.
var Answers = func(ctx context.Context, env tool.Env, address string) (bool, error) {
	if accepts(ctx, net.JoinHostPort(address, "22")) {
		return true, nil
	}
	limited, cancel := context.WithTimeout(ctx, 3*answerLimit)
	defer cancel()
	args := openssh.Options("-o", "BatchMode=yes", "-o", "UpdateHostKeys=no", "-o", "ConnectTimeout=5", "-n", "root@"+address, "true")
	_, err := env.Output(limited, nil, "ssh", args...)
	return err == nil, ctx.Err()
}

// accepts says whether a machine is at address: one that refuses the connection is.
func accepts(ctx context.Context, address string) bool {
	conn, err := (&net.Dialer{Timeout: answerLimit}).DialContext(ctx, "tcp", address)
	if err != nil {
		return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET)
	}
	conn.Close()
	return true
}
