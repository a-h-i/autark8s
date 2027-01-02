// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/tests/cluster"
)

func TestRetryWholeRoundOnElectionAndFailedCall(t *testing.T) {
	for _, failure := range []error{cluster.ErrLeaders, cluster.ErrNoLeader, errCall, errors.New("wrong voters")} {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		calls := 0
		votes, err := agree(ctx, time.Millisecond, func() (map[string]string, error) {
			calls++
			if calls == 1 {
				return nil, failure
			}
			return map[string]string{"cp": "a"}, nil
		})
		cancel()
		if failure.Error() != "wrong voters" {
			if err != nil || calls != 2 || votes["cp"] != "a" {
				t.Fatal(calls, votes, err)
			}
		} else if err == nil || calls != 1 || !strings.Contains(err.Error(), "wrong voters") {
			t.Fatal(calls, err)
		}
	}
}

func TestTopologyRefusedBeforeMutation(t *testing.T) {
	raw := `{"id":1,"talos_version":"v1.15.0","node_pools":{"controlplane":{"nodes":{"small-cp-1":{"host":"small-host","ip_last_octet":10},"small-cp-2":{"host":"small-host-2","ip_last_octet":12},"small-cp-3":{"host":"small-host-3","ip_last_octet":13}}},"worker":{"nodes":{"small-worker-1":{"host":"small-host-2","ip_last_octet":11}}}}}`
	s := stage{from: "v1.14.7"}
	if err := s.layout([]byte(raw)); err != nil || s.planes["small-cp-2"] != "10.32.1.12" {
		t.Fatal(s.planes, err)
	}
	for _, tc := range []struct{ from, to string }{
		{"small-host-3", "small-host-2"}, {"small-cp-1", "unknown"}, {"v1.15.0", "v1.14.7"}, {"13", "12"},
	} {
		if err := s.layout([]byte(strings.Replace(raw, tc.from, tc.to, 1))); err == nil {
			t.Errorf("accepted %s to %s", tc.from, tc.to)
		}
	}
}

func TestMarkerArrivesBeforeWriteReturns(t *testing.T) {
	s := stream{}
	arrived := make(chan bool, 1)
	if err := s.mark(func() (string, error) {
		go func() { arrived <- s.reached("last") }()
		return "last", nil
	}); err != nil || !<-arrived {
		t.Fatal("missed marker", err)
	}
	if err := s.mark(func() (string, error) { return "", nil }); err == nil {
		t.Fatal("accepted empty marker")
	}
}
