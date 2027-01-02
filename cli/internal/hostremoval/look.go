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

	"github.com/a-h-i/autark8s/cli/internal/model"
	"github.com/a-h-i/autark8s/cli/internal/openssh"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tofu"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// Look refuses a wrong name the choices or the folder hold, then a fault in what the removal uses of the project's topology, before
// it reads the host's part of every cluster's state, and whether the host answers. It changes no file of the project, and fails when any of them can't be read.
func Look(ctx context.Context, env tool.Env, project *model.Project, host string, choices ...Choice) (Seen, error) {
	hosts, err := project.Hosts()
	if err != nil {
		return Seen{}, err
	}
	seen := Seen{Host: host, Hosts: hosts, Project: project}
	if err := topology.CheckName(topology.HostKind, host); err != nil {
		return Seen{}, err
	}
	if !slices.Contains(hosts, host) {
		return Seen{}, topology.NoHostFile(host)
	}
	names, err := project.Clusters()
	if err != nil {
		return Seen{}, err
	}
	if err := checkNames(names, choices); err != nil {
		return Seen{}, err
	}
	if err := seen.open(names, choices); err != nil {
		return Seen{}, err
	}
	if err := checkLinks(env.Root(), names, host); err != nil {
		return Seen{}, err
	}
	seen.secrets = hasSecrets(env.Root(), host)
	for i := range seen.Clusters {
		c := &seen.Clusters[i]
		if err := c.readState(ctx, env, host); err != nil {
			return Seen{}, fmt.Errorf("%s: %w\nif %s was never built, move %s out of that folder, run the command again, and put it back without %s in it",
				c.Name, err, c.Name, topology.ClusterFile("", c.Name), host)
		}
	}
	// Without VMs, a file that states no sound address does not stop the removal.
	if len(seen.VMs()) > 0 {
		if err := seen.readAddress(); err != nil {
			return Seen{}, err
		}
	} else if stated, fault := topology.HostParts(topology.HostFile("", host), seen.host.Topology(), "address"); fault == nil {
		seen.Address = stated.Address
	} else {
		return seen, nil
	}
	seen.Answers, err = Answers(ctx, env, seen.Address)
	return seen, err
}

// checkLinks refuses two files that are one, of the clusters' and those deleted with the host: a change of the one would be a change of the other.
func checkLinks(root string, clusters []string, host string) error {
	var paths []string
	for _, name := range clusters {
		paths = append(paths, topology.ClusterFile(root, name))
	}
	for _, rel := range (Plan{Host: host, secrets: true}).Files() {
		paths = append(paths, filepath.Join(root, rel))
	}
	one, other, err := model.OneFile(paths...)
	if err != nil || one == "" {
		return err
	}
	return fmt.Errorf("%s and %s are the same file: make them two files, then run the command again; nothing was changed", project.FromRoot(root, one), project.FromRoot(root, other))
}

// hasSecrets is also true of a file that can't be looked at, which the removal then fails on.
func hasSecrets(root, host string) bool {
	_, err := os.Lstat(filepath.Join(root, project.HostVarsSecrets(host)))
	return !errors.Is(err, os.ErrNotExist)
}

// checkNames refuses a name in the folder or the choices that no file can have, before any file is opened.
func checkNames(clusters []string, choices []Choice) error {
	named := slices.Clone(clusters)
	for _, c := range choices {
		named = append(named, c.Cluster)
	}
	for _, name := range named {
		if err := topology.CheckName(topology.ClusterKind, name); err != nil {
			return err
		}
	}
	for _, c := range choices {
		if c.To == "" {
			continue
		}
		if err := topology.CheckName(topology.HostKind, c.To); err != nil {
			return err
		}
	}
	return nil
}

// open reads the host, the clusters and the destinations, refusing every wrong name before a fault in their content.
func (s *Seen) open(clusters []string, choices []Choice) error {
	host, err := s.Project.Host(s.Host)
	if err != nil {
		return err
	}
	s.host = host
	for _, name := range clusters {
		held, err := s.Project.Cluster(name)
		if err != nil {
			return err
		}
		s.Clusters = append(s.Clusters, Cluster{Name: name, held: held})
	}
	var destinations []string
	for _, c := range choices {
		if c.To == s.Host || !slices.Contains(s.Hosts, c.To) {
			continue
		}
		if _, err := s.Project.Host(c.To); err != nil {
			return err
		}
		destinations = append(destinations, c.To)
	}
	for i := range s.Clusters {
		if s.Clusters[i].Topology, err = s.Clusters[i].held.Placed(); err != nil {
			return err
		}
	}
	for _, name := range destinations {
		if err := s.lookUp(name); err != nil {
			return err
		}
	}
	if len(s.VMs()) > 0 {
		return s.readAddress()
	}
	return nil
}

func (s *Seen) readAddress() error {
	stated, err := s.host.Read("address")
	s.Address = stated.Address
	return err
}

func (c *Cluster) readState(ctx context.Context, env tool.Env, host string) error {
	var err error
	if c.root, err = tofu.OpenCluster(ctx, env, c.Name); err != nil {
		return err
	}
	if err := initialise(ctx, env.Root(), c.root); err != nil {
		return err
	}
	c.State, err = c.root.OnHost(ctx, host)
	return err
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
	_, err := openssh.Output(env.OutputCommand(limited, "ssh", args...))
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
