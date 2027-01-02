// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/a-h-i/autark8s/tests/cluster"
	"github.com/a-h-i/autark8s/tests/harness"
)

var nodes = []string{"small-cp-1", "small-cp-2", "small-cp-3", "small-worker-1"}

type stage struct {
	runner                            harness.Runner
	adopter, work, host, from, target string
	hosts, planes                     map[string]string
	proxy                             cluster.APIProxy
}

func (s *stage) layout(raw []byte) error {
	type pool struct {
		Nodes map[string]struct {
			Host  string
			Octet int `json:"ip_last_octet"`
		}
	}
	var cfg struct {
		ID      int
		Pools   map[string]pool `json:"node_pools"`
		Version string          `json:"talos_version"`
	}
	if json.Unmarshal(raw, &cfg) != nil || cfg.Version == "" || cfg.Version == s.from || cfg.ID <= 0 {
		return errors.New("invalid target topology")
	}
	s.target = cfg.Version
	s.hosts = map[string]string{}
	s.planes = map[string]string{}
	s.proxy = cluster.APIProxy{Cluster: "small", Host: "small-host-2", Hosts: map[string]string{}}
	seen := make(map[int]bool)
	for role, p := range cfg.Pools {
		for name, n := range p.Nodes {
			if !slices.Contains(nodes, name) || s.hosts[name] != "" || n.Host == "" || n.Octet <= 0 || seen[n.Octet] {
				return errors.New("unexpected node layout")
			}
			seen[n.Octet] = true
			s.hosts[name] = n.Host
			if role == "controlplane" {
				s.proxy.Hosts[name] = n.Host
				s.planes[name] = fmt.Sprintf("10.32.%d.%d", cfg.ID, n.Octet)
			}
		}
	}
	if len(s.hosts) != 4 || len(s.planes) != 3 || s.planes["small-worker-1"] != "" {
		return errors.New("need three control planes and one worker")
	}
	return s.proxy.Validate()
}

func (s *stage) run(ctx context.Context, args ...string) (string, error) {
	r := s.runner.Run(ctx, harness.Command{Args: args})
	if err := r.Expect(0, ""); err != nil {
		return "", fmt.Errorf("%s (%s): %w", filepath.Base(args[0]), filepath.Base(r.Log), err)
	}
	return r.Stdout, nil
}

func (s *stage) kubectl(ctx context.Context, args ...string) (string, error) {
	return s.run(ctx, append([]string{"kubectl", "--request-timeout=20s"}, args...)...)
}

func (s *stage) etcd(ctx context.Context, before map[string]string) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	return agree(ctx, time.Second, func() (map[string]string, error) {
		var replies []cluster.EtcdReply
		for _, name := range nodes[:3] {
			ip := s.planes[name]
			ask := func(table string) (string, error) {
				call, stop := context.WithTimeout(ctx, 15*time.Second)
				defer stop()
				out, err := s.run(call, s.adopter, "talosctl", "-n", ip, "etcd", table)
				if err != nil && !errors.Is(err, harness.ErrMissingTool) {
					return "", fmt.Errorf("%w: %w", errCall, err)
				}
				return out, err
			}
			raw, err := ask("members")
			if err != nil {
				return nil, fmt.Errorf("%s members: %w", name, err)
			}
			members, err := cluster.Members(raw)
			if err != nil {
				return nil, err
			}
			raw, err = ask("status")
			if err != nil {
				return nil, fmt.Errorf("%s status: %w", name, err)
			}
			status, err := cluster.EtcdStatus(raw)
			if err != nil {
				return nil, err
			}
			replies = append(replies, cluster.EtcdReply{Members: members, Status: status})
		}
		return cluster.Voters(s.planes, replies, before)
	})
}

var errCall = errors.New("etcd call failed")

func agree(ctx context.Context, delay time.Duration, round func() (map[string]string, error)) (map[string]string, error) {
	var voters map[string]string
	err := harness.Wait(ctx, delay, func(context.Context) harness.Answer {
		var err error
		voters, err = round()
		if errors.Is(err, errCall) {
			return harness.CouldNotAsk(err.Error())
		}
		if errors.Is(err, cluster.ErrLeaders) || errors.Is(err, cluster.ErrNoLeader) {
			return harness.No(err.Error())
		}
		if err != nil {
			return harness.Permanent(err.Error())
		}
		return harness.Yes()
	})
	return voters, err
}

func (s *stage) ssh(ctx context.Context, command string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return s.run(ctx, s.adopter, "ssh", "root@"+s.host, command)
}

const journal = "journalctl -b -u haproxy.service -u systemd-journald.service --no-pager -o json --output-fields=MESSAGE,_COMM,_PID,_SYSTEMD_INVOCATION_ID"

var safeCursor = regexp.MustCompile(`^[a-zA-Z0-9;=._-]+$`)

func (s *stage) boundary(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	tail, err := s.ssh(ctx, journal+" -n 1")
	if err != nil {
		return "", err
	}
	var row struct {
		Cursor string `json:"__CURSOR"`
	}
	if json.Unmarshal([]byte(tail), &row) != nil || !safeCursor.MatchString(row.Cursor) {
		return "", errors.New("invalid journal tail")
	}
	var cursor string
	err = harness.Wait(ctx, time.Second, func(ctx context.Context) harness.Answer {
		raw, err := s.ssh(ctx, journal+" --after-cursor='"+row.Cursor+"'")
		if err != nil {
			return harness.CouldNotAsk(err.Error())
		}
		cursor, err = s.proxy.RequestCursor(raw)
		if err != nil || !safeCursor.MatchString(cursor) {
			return harness.No("waiting for Kubernetes traffic")
		}
		return harness.Yes()
	})
	return cursor, err
}

func (s *stage) checkJournal(ctx context.Context, first string, margin time.Duration) error {
	last, err := s.boundary(ctx)
	if err != nil {
		return err
	}
	raw, err := s.ssh(ctx, journal+" --cursor='"+first+"'")
	if err != nil {
		return err
	}
	return s.proxy.CheckJournal(raw, first, last, margin)
}

func (s *stage) observe(ctx context.Context, command []string) error {
	config, err := s.ssh(ctx, "cat /etc/haproxy/haproxy.cfg")
	if err != nil {
		return err
	}
	margin, err := cluster.DetectionMargin(config)
	if err != nil {
		return err
	}
	before, err := s.etcd(ctx, nil)
	if err != nil {
		return fmt.Errorf("before upgrade: %w", err)
	}
	socket := filepath.Join(s.work, "watch.sock")
	proxy, err := s.runner.Start(ctx, harness.Command{Args: []string{"kubectl", "proxy", "--unix-socket=" + socket}})
	if err != nil {
		return err
	}
	defer proxy.Stop()
	start, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err = proxy.Ready(start, 100*time.Millisecond, func(out string) harness.Answer {
		if strings.Contains(out, socket) {
			return harness.Yes()
		}
		return harness.No("waiting for private API socket")
	}); err != nil {
		return err
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	defer transport.CloseIdleConnections()
	log, err := os.OpenFile(filepath.Join(s.runner.Logs, "nodes.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	feed := stream{running: proxy.Running, client: &http.Client{Transport: transport, Timeout: 75 * time.Second}, url: "http://localhost/api/v1/nodes", log: log}
	first, err := s.boundary(ctx)
	if err != nil {
		return err
	}
	raw, err := s.kubectl(ctx, "get", "--raw=/api/v1/nodes")
	if err != nil {
		return err
	}
	w, err := cluster.StartNodes(raw, nodes, s.from)
	if err != nil {
		return err
	}
	fmt.Printf("Watching four nodes and three APIs with %v margin. Observer PID %d.\n", margin, os.Getpid())
	commandErr, watchErr := s.around(ctx, &feed, w, command)
	if commandErr != nil {
		fmt.Println("Upgrade command failed:", commandErr)
	}
	journalErr := s.checkJournal(ctx, first, margin)
	_, etcdErr := s.etcd(ctx, before)
	for _, o := range w.Outages {
		fmt.Printf("%s not Ready for %s (%s to %s)\n", o.Node, o.End.Sub(o.Start), o.Start.UTC().Format(time.RFC3339), o.End.UTC().Format(time.RFC3339))
	}
	if commandErr != nil {
		return errors.Join(errors.New("upgrade did not finish successfully"), watchErr, journalErr, etcdErr)
	}
	return errors.Join(watchErr, journalErr, etcdErr)
}

func (s *stage) around(ctx context.Context, feed *stream, w *cluster.NodeWatch, command []string) (error, error) {
	watch, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- feed.watch(watch, w, time.Second) }()
	_, commandErr := s.run(ctx, command...)
	end, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	markerErr := feed.markUntil(end, time.Second, func() (string, error) {
		out, err := s.kubectl(end, "annotate", "node", "small-worker-1", "autark8s.io/proof="+rand.Text(), "--overwrite", "-o", "jsonpath={.metadata.resourceVersion}")
		return strings.TrimSpace(out), err
	})
	if markerErr != nil {
		stop()
	}
	var err error
	select {
	case err = <-done:
	case <-end.Done():
		stop()
		<-done
		err = errors.New("timed out waiting for node watch marker")
	}
	if markerErr != nil {
		return commandErr, errors.Join(fmt.Errorf("mark end: %w", markerErr), err)
	}
	if err == nil {
		err = w.Finish(feed.end, s.target)
	}
	return commandErr, err
}

func execute(ctx context.Context, args []string) error {
	s := stage{runner: harness.Runner{Logs: os.Getenv("logs")}, adopter: os.Getenv("E2E_ADOPTER"), work: os.Getenv("E2E_WORK"), host: os.Getenv("E2E_HOST_ADDRESS"), from: os.Getenv("TALOS_FROM")}
	if len(args) == 0 || s.adopter == "" || s.work == "" || s.runner.Logs == "" || s.host == "" || s.from == "" {
		return errors.New("missing Talos stage inputs")
	}
	raw, err := os.ReadFile(filepath.Join(s.work, "layout.json"))
	if err != nil {
		return err
	}
	if err = s.layout(raw); err != nil {
		return err
	}
	switch args[0] {
	case "observe":
		if len(args) < 2 {
			return errors.New("missing upgrade command")
		}
		if err := s.observe(ctx, args[1:]); err != nil {
			return err
		}
		fmt.Println("Observed one boot ID change per node, no overlapping outages, all nodes Ready on", s.target, "and the original etcd voters agree.")
		return nil
	case "plan":
		return plan(os.Stdin, s.hosts, s.target)
	case "drain":
		raw, err := s.kubectl(ctx, "get", "pdb,validatingwebhookconfigurations", "-A", "-o", "json")
		if err != nil {
			return err
		}
		return blockers(raw)
	case "ready":
		if len(args) == 2 {
			return s.ready(ctx, args[1])
		}
	}
	return errors.New("unknown Talos step")
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	err := execute(ctx, os.Args[1:])
	cancel()
	stop()
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}
