// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package clusterhealth reads the health of a running cluster.
package clusterhealth

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// AnswerLimit is how long each node has to answer; a test shortens it.
var AnswerLimit = 20 * time.Second

// Etcd is whether a control plane's etcd is healthy, or why that could not be read.
type Etcd struct {
	Healthy bool
	Err     error
}

var errNotServices = errors.New("talosctl's answer is not a list of services")

// EtcdHealth asks every address at once, one time each, for its services, and returns the answers in the addresses' order.
// No error of it repeats what talosctl printed.
func EtcdHealth(ctx context.Context, env tool.Env, talosconfig string, addresses []string) []Etcd {
	answers := make([]Etcd, len(addresses))
	askAll(ctx, env, talosconfig, addresses, func(i int, raw []byte, failed *readError) {
		if failed != nil {
			answers[i].Err = failed.error
			return
		}
		answers[i].Healthy, answers[i].Err = etcdHealthy(raw)
	}, "get", "services", "--output", "yaml")
	return answers
}

// Statuses returns local member statuses in address order. A failed read wraps the tool's error.
func Statuses(ctx context.Context, env tool.Env, talosconfig string, addresses []string) []Status {
	answers := make([]Status, len(addresses))
	askAll(ctx, env, talosconfig, addresses, func(i int, raw []byte, failed *readError) {
		if failed != nil {
			answers[i].Err = failed
			return
		}
		status, err := readStatus(string(raw))
		status.Err = err
		answers[i] = status
	}, "etcd", "status")
	return answers
}

type membership struct {
	voters []string
	err    error
}

func memberships(ctx context.Context, env tool.Env, talosconfig string, addresses []string) []membership {
	answers := make([]membership, len(addresses))
	askAll(ctx, env, talosconfig, addresses, func(i int, raw []byte, failed *readError) {
		if failed != nil {
			answers[i].err = failed.error
			return
		}
		answers[i].voters, answers[i].err = readVoters(string(raw))
	}, "etcd", "members")
	return answers
}

// readError keeps the tool's error out of the message.
type readError struct {
	error
	cause error
}

func (e readError) Unwrap() error { return e.cause }

// askAll calls record once per address, concurrently, with its index and answer.
func askAll(ctx context.Context, env tool.Env, talosconfig string, addresses []string, record func(int, []byte, *readError), args ...string) {
	var wait sync.WaitGroup
	for i, address := range addresses {
		wait.Go(func() {
			limited, cancel := context.WithTimeout(ctx, AnswerLimit)
			defer cancel()
			raw, err := env.Output(limited, nil, "talosctl", append([]string{"--talosconfig", talosconfig, "--nodes", address}, args...)...)
			if err != nil {
				record(i, nil, &readError{Unread(limited, "talosctl failed"), err})
				return
			}
			record(i, raw, nil)
		})
	}
	wait.Wait()
}

// Unread reports AnswerLimit if the deadline expired and the given failure otherwise.
func Unread(ctx context.Context, failed string) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("no answer within %s", AnswerLimit)
	}
	return errors.New(failed)
}

// etcdHealthy reads the Service resources `talosctl get services` printed. A service that does not run has none.
func etcdHealthy(raw []byte) (bool, error) {
	file, err := yamledit.Parse(raw)
	if err != nil {
		return false, errNotServices
	}
	healthy := false
	for _, document := range file.Docs() {
		var service struct {
			Metadata struct{ ID string }
			Spec     struct{ Running, Healthy, Unknown *bool }
		}
		err := document.Decode(&service)
		spec := service.Spec
		if err != nil || service.Metadata.ID == "" || spec.Running == nil || spec.Healthy == nil || spec.Unknown == nil {
			return false, errNotServices
		}
		if service.Metadata.ID == "etcd" {
			healthy = *spec.Running && *spec.Healthy && !*spec.Unknown
		}
	}
	return healthy, nil
}
