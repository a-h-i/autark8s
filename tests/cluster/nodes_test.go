// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cluster

import (
	"fmt"
	"strings"
	"testing"
)

func nodeJSON(name, rv, boot, ready, at, version string) string {
	return fmt.Sprintf(`{"metadata":{"name":%q,"uid":"uid-%s","resourceVersion":%q},"spec":{},
"status":{"nodeInfo":{"bootID":%q,"osImage":"Talos (%s)"},"conditions":[
{"type":"MemoryPressure","status":"False"},{"type":"Ready","status":%q,"lastTransitionTime":"2027-01-02T10:%sZ"}]}}`, name, name, rv, boot, version, ready, at)
}

func modify(n string) string { return `{"type":"MODIFIED","object":` + n + `}` }

func TestNodeHistory(t *testing.T) {
	initial := nodeJSON("cp", "1", "a", "True", "00:00", "v1") + "," + nodeJSON("worker", "2", "b", "True", "00:00", "v1")
	list := `{"metadata":{"resourceVersion":"3"},"items":[` + initial + `]}`
	down := modify(nodeJSON("cp", "4", "a", "False", "01:00", "v1"))
	unknown := modify(nodeJSON("cp", "5", "a", "Unknown", "02:00", "v1"))
	up := modify(nodeJSON("cp", "6", "c", "True", "21:00", "v2"))
	workerDown := modify(nodeJSON("worker", "7", "b", "False", "22:00", "v1"))
	end := modify(nodeJSON("worker", "8", "d", "True", "23:00", "v2"))
	bookmark := `{"type":"BOOKMARK","object":{"metadata":{"resourceVersion":"quiet"}}}`
	for _, tc := range []struct {
		name, list string
		events     []string
		want       string
	}{
		{"20 minutes including Unknown", list, []string{down, unknown, up, bookmark, workerDown, end}, ""},
		{"delayed detection", list, []string{unknown, up, workerDown, end}, "cp went directly from Ready to Unknown"},
		{"overlap", list, []string{down, workerDown}, "cp and worker"},
		{"too long despite change to Unknown", list, []string{down, unknown, strings.Replace(up, "21:00", "21:01", 1)}, "20m"},
		{"incomplete", list, []string{down, up, workerDown}, "end marker"},
		{"missing downtime", list, []string{up, workerDown, end}, "cp never"},
		{"never recovered", list, []string{down, up, workerDown, strings.Replace(end, "True", "False", 1)}, "worker still"},
		{"same boot", list, []string{down, up, workerDown, strings.Replace(end, `"d"`, `"b"`, 1)}, "worker: observed 0"},
		{"second reboot", list, []string{down, up, modify(nodeJSON("cp", "7", "a", "True", "21:00", "v2"))}, "cp: observed 2"},
		{"wrong target", list, []string{down, up, workerDown, strings.Replace(end, "v2", "v1", 1)}, "worker: expected"},
		{"cordon", list, []string{down, up, workerDown, strings.Replace(end, "{}", `{"unschedulable":true}`, 1)}, "worker still cordoned"},
		{"replaced", list, []string{strings.Replace(down, "uid-cp", "new", 1)}, "identity"},
		{"gap", list, []string{down, `{"type":"ERROR","object":{"code":410}}`}, "expired"},
		{"deleted", list, []string{strings.Replace(down, "MODIFIED", "DELETED", 1)}, "unexpected watch"},
		{"broken event", list, []string{"{"}, "invalid watch"},
		{"no version", list, []string{strings.Replace(bookmark, "quiet", "", 1)}, "resource version"},
		{"no Ready condition", list, []string{strings.Replace(down, "Ready", "DiskPressure", 1)}, "Ready condition"},
		{"missing initial node", strings.Replace(list, initial, nodeJSON("cp", "1", "a", "True", "00:00", "v1"), 1), nil, "missing"},
		{"wrong baseline", strings.Replace(list, "v1", "v2", 1), nil, "start"},
		{"unknown at start", strings.Replace(list, "True", "Unknown", 1), nil, "start"},
		{"bad list", "{}", nil, "list"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, err := StartNodes(tc.list, []string{"cp", "worker"}, "v1")
			if err == nil {
				if w.Version() != "3" {
					t.Fatal("did not start at list version")
				}
				for _, event := range tc.events {
					if err = w.Observe([]byte(event)); err != nil {
						break
					}
					if event == bookmark && w.Version() != "quiet" {
						t.Fatal("resume did not advance to bookmark")
					}
				}
				if err == nil {
					err = w.Finish("8", "v2")
				}
			}
			wantReason(t, err, tc.want)
		})
	}
}
