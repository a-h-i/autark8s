// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package etcdrestore

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/clusterhealth"
	"github.com/a-h-i/autark8s/cli/internal/upgrade"
	"github.com/a-h-i/autark8s/cli/internal/wait"
)

// SendLimit is how long sending the snapshot may take, and StartLimit how long etcd then has to start; a test shortens them.
var (
	SendLimit  = 30 * time.Minute
	StartLimit = 5 * time.Minute
)

// askEvery is short enough to meet a refusal before the next try to join is added to it, which takes Talos three seconds.
const askEvery = time.Second

// Recover sends the plain snapshot to the target once, and waits until etcd runs from it. Its error says whether nothing changed,
// etcd refused the snapshot, or nobody knows.
func (t Talos) Recover(ctx context.Context, target Target, plain string) error {
	sending, cancel := context.WithTimeout(ctx, SendLimit)
	defer cancel()
	_, sent := t.run(sending, target.Address, "bootstrap", "--recover-from="+plain)
	if sent != nil && ctx.Err() == nil && notTaken(sent) {
		return fmt.Errorf("%s did not take the snapshot, and nothing changed: %w", target.Name, sent)
	}
	starting, stop := context.WithTimeout(ctx, StartLimit)
	defer stop()
	err := wait.Until(starting, askEvery, func() (bool, error) {
		if clusterhealth.EtcdHealth(ctx, t.env, t.config, []string{target.Address})[0].Healthy {
			return true, nil
		}
		membership, err := t.get(ctx, target.Address, "etcdmembershipstatus")
		if err == nil && refusedSince(target.said, membership.Error) {
			return true, fmt.Errorf("etcd refused the snapshot, and %s waits for one again: %s", target.Name, membership.Error)
		}
		return false, nil
	})
	if err != context.DeadlineExceeded && err != context.Canceled {
		return err
	}
	why := fmt.Errorf("etcd on %s did not start within %s", target.Name, upgrade.Lasting(StartLimit))
	if ctx.Err() != nil {
		why = ctx.Err()
	} else if sent != nil {
		why = fmt.Errorf("%w, after %w", why, sent)
	}
	return fmt.Errorf("%w\n"+
		"The outcome is unknown: %s may have taken the snapshot, and then holds the cluster's state. Don't restore again, and don't wipe or reset any control plane.\n"+
		"These commands only look, and the restore is done once the last one says Running and OK:\n"+
		"  export TALOSCONFIG=\"$(autark8s cluster talosconfig %s)\"\n"+
		"  talosctl -n %s service etcd", why, target.Name, t.cluster.Name, target.Address)
}

// notTaken says whether talosctl's error shows that the node started no recovery; a connection that broke doesn't.
func notTaken(err error) bool {
	for _, sign := range []string{"error uploading snapshot", "code = FailedPrecondition", "code = AlreadyExists"} {
		if strings.Contains(err.Error(), sign) {
			return true
		}
	}
	return false
}

// refusedSince says whether now is a refusal of the snapshot that was sent when the node said before. Talos keeps showing an older
// refusal, with the error of its latest try to join after a semicolon; a new one stands alone at first.
func refusedSince(before, now string) bool {
	if !strings.HasPrefix(now, "failed to recover etcd from the snapshot") || now == before {
		return false
	}
	reason, _, tried := strings.Cut(now, "; ")
	earlier, _, _ := strings.Cut(before, "; ")
	return reason != earlier || !tried
}
