// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestPlanStopsOnAnyOtherChange(t *testing.T) {
	var rows []string
	for _, r := range []struct{ address, action string }{
		{`module.host["h"].libvirt_volume.talos_iso`, `"delete","create"`},
		{`module.host["h"].module.vm["n"].terraform_data.config_iso`, `"create","delete"`},
		{`module.cluster.module.talos_cluster.talos_machine.this["n"]`, `"update"`},
	} {
		rows = append(rows, fmt.Sprintf(`{"address":%q,"change":{"actions":[%s],"before":{"image":"img:v1"},"after":{"image":"img:v2"}}}`, r.address, r.action))
	}
	raw := `{"resource_changes":[` + strings.Join(rows, ",") + "]}"
	for _, tc := range []struct{ from, to string }{
		{"", ""}, {"talos_iso", "disk"}, {"img:v2", "img:v1"}, {`"update"`, `"delete","create"`}, {"config_iso", "config_disk"}, {rows[0], rows[0] + "," + rows[0]}, {rows[0] + ",", ""},
	} {
		err := plan(strings.NewReader(strings.ReplaceAll(raw, tc.from, tc.to)), map[string]string{"n": "h"}, "v2")
		if (err == nil) != (tc.from == "") {
			t.Errorf("%s to %s: %v", tc.from, tc.to, err)
		}
	}
}

func TestPageWaitsForActivePodsAndMissingReplicas(t *testing.T) {
	raw := `{"items":[{"kind":"Pod","spec":{"nodeName":"n"},"status":{"phase":"Running","conditions":[{"type":"Ready","status":"True","lastTransitionTime":"2027-01-02T10:01:00Z"}]}},{"kind":"Pod","status":{"phase":"Failed"}},{"kind":"Pod","status":{"phase":"Succeeded"}},{"kind":"DaemonSet","status":{"desiredNumberScheduled":4,"numberReady":4}},{"kind":"Deployment","spec":{"replicas":2},"status":{"readyReplicas":2}},{"kind":"StatefulSet","spec":{"replicas":1},"status":{"readyReplicas":1}}]}`
	for _, tc := range []struct{ from, to string }{{"", ""}, {"True", "Unknown"}, {"Failed", "Pending"}, {`"numberReady":4`, `"numberReady":3`}, {`"readyReplicas":2`, `"readyReplicas":1`}, {`"readyReplicas":1`, `"readyReplicas":0`}, {"Running", "Succeeded"}} {
		got, err := workloads(strings.ReplaceAll(raw, tc.from, tc.to))
		if (err == nil) != (tc.from == "") || err == nil && got["n"].IsZero() {
			t.Errorf("%s to %s: %v %v", tc.from, tc.to, got, err)
		}
	}
}

func TestBlockers(t *testing.T) {
	raw := `{"items":[{"kind":"PodDisruptionBudget","status":{"disruptionsAllowed":1}},{"kind":"ValidatingWebhookConfiguration","webhooks":[{"rules":[{"apiGroups":[""],"operations":["CREATE"],"resources":["pods/status"]}]}]}]}`
	for _, tc := range []struct{ from, to string }{{"", ""}, {":1", ":0"}, {"pods/status", "pods/eviction"}, {"pods/status", "*/eviction"}, {"pods/status", "pods/*"}, {"pods/status", "*/*"}, {"pods/status", "*"}} {
		changed := strings.ReplaceAll(raw, tc.from, tc.to)
		if !json.Valid([]byte(changed)) {
			t.Fatal("invalid input")
		}
		err := blockers(string(changed))
		if (err == nil) != (tc.from == "" || tc.to == "*") {
			t.Errorf("%s: %v", tc.to, err)
		}
	}
}
