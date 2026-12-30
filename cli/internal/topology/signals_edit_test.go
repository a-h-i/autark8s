// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"strings"
	"testing"
)

func TestEditSignalsChangesOnlyTheList(t *testing.T) {
	for name, c := range map[string]struct {
		before, add, remove, after string
	}{
		"add to an empty list":                   {"telemetry:\n  signals: [] # none yet\nid: 1\n", "metrics logs", "", "telemetry:\n  signals: [metrics, logs] # none yet\nid: 1\n"},
		"add to a list in a one-line mapping":    {"telemetry: { signals: [logs] }\nid: 1\n", "metrics", "", "telemetry: { signals: [logs, metrics] }\nid: 1\n"},
		"add after a quoted one":                 {"telemetry:\n  signals: [ \"logs\", 'audit' ]\n", "metrics", "", "telemetry:\n  signals: [ \"logs\", 'audit', metrics ]\n"},
		"add to one a line in brackets":          {"telemetry:\n  signals: [\n    logs, # l\n    audit # a\n  ]\n", "metrics", "", "telemetry:\n  signals: [\n    logs, # l\n    audit, # a\n    metrics\n  ]\n"},
		"add after a closing comma":              {"telemetry:\n  signals: [\n    logs,\n    audit, # a\n  ]\n", "metrics", "", "telemetry:\n  signals: [\n    logs,\n    audit, # a\n    metrics,\n  ]\n"},
		"add to a list not indented":             {"telemetry:\n  signals:\n  - logs\n# hosts\nid: 1\n", "metrics audit", "", "telemetry:\n  signals:\n  - logs\n  - metrics\n  - audit\n# hosts\nid: 1\n"},
		"add to a file with no last line break":  {"telemetry:\n  signals:\n    - logs", "metrics", "", "telemetry:\n  signals:\n    - logs\n    - metrics"},
		"add the list to a file":                 {"id: 1\n# end\n", "metrics logs", "", "id: 1\n# end\ntelemetry:\n  signals: [metrics, logs]\n"},
		"add to a file with Windows line breaks": {"id: 1\r\ntelemetry:\r\n  signals:\r\n    - logs\r\n", "metrics", "", "id: 1\r\ntelemetry:\r\n  signals:\r\n    - logs\r\n    - metrics\r\n"},
		"add after text beyond ASCII":            {"telemetry: { \"signals\": [logs] } # für später\nname: é\n", "metrics", "", "telemetry: { \"signals\": [logs, metrics] } # für später\nname: é\n"},
		"remove the first":                       {"telemetry:\n  signals: [logs, audit] # l\n", "", "logs", "telemetry:\n  signals: [audit] # l\n"},
		"remove the last":                        {"telemetry:\n  signals: [logs, audit]\n", "", "audit", "telemetry:\n  signals: [logs]\n"},
		"remove all in brackets":                 {"telemetry:\n  signals: [logs, audit]\n", "", "audit logs", "telemetry:\n  signals: []\n"},
		"remove one a line in brackets":          {"telemetry:\n  signals: [\n    logs, # l\n    audit # a\n  ]\n", "", "audit", "telemetry:\n  signals: [\n    logs, # l\n  ]\n"},
		"remove from a list over two lines":      {"telemetry:\n  signals: [logs, audit, # two\n    metrics, traces]\n", "", "audit metrics", "telemetry:\n  signals: [logs, # two\n    traces]\n"},
		"remove with its comment":                {"telemetry:\n  signals:\n    # keep\n    - logs # l\n    - audit # a\n", "", "audit", "telemetry:\n  signals:\n    # keep\n    - logs # l\n"},
		"remove the last one a line":             {"telemetry:\n  signals: # what we send\n    - logs\nid: 1\n", "", "logs", "telemetry:\n  signals: [] # what we send\nid: 1\n"},
		"add beside periods":                     {"telemetry:\n  # kept\n  retention:\n    logs: 7d\nid: 1\n", "metrics logs", "", "telemetry:\n  # kept\n  retention:\n    logs: 7d\n  signals: [metrics, logs]\nid: 1\n"},
		"add beside periods in one line":         {"telemetry: { retention: { logs: 7d } }\n", "metrics", "", "telemetry: { signals: [metrics], retention: { logs: 7d } }\n"},
		"remove beside periods":                  {"telemetry:\n  signals: [logs]\n  retention: { logs: 7d }\n", "", "logs", "telemetry:\n  signals: []\n  retention: { logs: 7d }\n"},
		"one that is not listed":                 {"telemetry:\n  signals: [logs]\n", "", "audit", "telemetry:\n  signals: [logs]\n"},
		"one of a file without the list":         {"id: 1\n", "", "audit", "id: 1\n"},
	} {
		got, err := EditSignals([]byte(c.before), strings.Fields(c.add), strings.Fields(c.remove))
		if err != nil || string(got) != c.after {
			t.Errorf("%s: %v\n%s\nwant:\n%s", name, err, got, c.after)
		}
	}
}

func TestEditSignalsRefusesALayoutItWouldBreak(t *testing.T) {
	for name, before := range map[string]string{
		"a list used elsewhere": "x: &s [logs]\ntelemetry:\n  signals: *s\n",
		"a list given a name":   "telemetry:\n  signals: &s\n    - logs\nx: *s\n",
		"a file in braces":      "{ name: ci }\n",
		"two documents":         "name: ci\n---\nname: mon\n",
		"an entry given a name": "telemetry:\n  signals:\n    - &l logs\nx: *l\n",
	} {
		remove := []string{"logs"}
		add := []string{"metrics"}
		if got, err := EditSignals([]byte(before), add, remove); err == nil || !strings.Contains(err.Error(), "by hand") {
			t.Errorf("%s: %v\n%s", name, err, got)
		}
	}
}
