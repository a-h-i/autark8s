// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"fmt"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/topology/topologytest"
)

// withBackups is a valid cluster file with the schedule and the endpoint.
func withBackups(t *testing.T, schedule, endpoint string) []byte {
	t.Helper()
	return []byte(topologytest.Cluster(t, "name: ci\nid: 1\nnode_pools: { cps: { role: controlplane, nodes: { ci-1: { host: a } } } }\n") + fmt.Sprintf("etcd: { backups: { schedule: %q, s3: { bucket: snapshots, endpoint: %q, region: region-1 } } }\n", schedule, endpoint))
}

func TestAScheduleThatComesIsAccepted(t *testing.T) {
	for _, schedule := range []string{"17 2 * * *", "5 * * * *", "*/5 * * * *", "0 3 * * 0", "0 3 * * SUN", "30 1 1,15 * *", "0 0 29 2 *"} {
		if _, err := Validate("topology/clusters/ci.yaml", withBackups(t, schedule, "https://s3.example.com")); err != nil {
			t.Errorf("%q: %v", schedule, err)
		}
	}
}

func TestAScheduleOrAStoreThatCannotWorkIsRefusedByName(t *testing.T) {
	const store = "https://s3.example.com"
	for name, c := range map[string]struct{ schedule, endpoint, names string }{
		"a day that no month has":   {"0 0 31 2 *", store, "etcd.backups.schedule: \"0 0 31 2 *\" is a time that never comes"},
		"a zero step":               {"*/0 2 * * *", store, "etcd.backups.schedule: "},
		"a time zone in the fields": {"TZ=UTC 17 2 * *", store, "'/etcd/backups/schedule': must be five cron fields"},
		"a port past the last":      {"17 2 * * *", "https://s3.example.com:70000", "etcd.backups.s3.endpoint: 70000 is not a port"},
		"a variable in the address": {"17 2 * * *", "https://${HOST}.example.com", "'/etcd/backups/s3/endpoint': must be an https URL"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Validate("topology/clusters/ci.yaml", withBackups(t, c.schedule, c.endpoint))
			if err == nil || !strings.Contains(err.Error(), c.names) {
				t.Errorf("got %v, want it to say %q", err, c.names)
			}
		})
	}
}
