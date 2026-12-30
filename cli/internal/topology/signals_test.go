// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"slices"
	"strings"
	"testing"
)

func TestAClustersSignals(t *testing.T) {
	for text, want := range map[string][]string{
		"": {},
		"telemetry: { signals: [logs, metrics] }":                 {"metrics", "logs"},
		"telemetry: { signals: [traces, audit, metrics, logs] }":  {"metrics", "logs", "audit", "traces"},
		"telemetry: { signals: [] }":                              {},
		"telemetry: { retention: { logs: 7d } }":                  {},
		"telemetry: { signals: [logs], retention: { logs: 7d } }": {"logs"},
	} {
		c, err := ParseCluster("ci.yaml", []byte("name: ci\n"+text))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := c.Signals(); err != nil || !slices.Equal(got, want) {
			t.Errorf("%q gives %v, %v; want %v", text, got, err, want)
		}
	}
}

func TestAMalformedListOfSignalsIsRefused(t *testing.T) {
	for text, want := range map[string]string{
		"telemetry:":                                          "telemetry",
		"telemetry: {}":                                       "telemetry",
		"telemetry: { signals: }":                             "telemetry",
		"telemetry: { signals: metrics }":                     "telemetry",
		"telemetry: { signal: [metrics] }":                    "telemetry",
		"telemetry: { signals: [metrics], traces: yes }":      "telemetry",
		"telemetry: { retention: { logs: 7d }, traces: yes }": "telemetry",
		"telemetry: { signals: [metrics, profiles] }":         `"profiles"`,
		"telemetry: { signals: [metrics, metrics] }":          "twice",
	} {
		c, err := ParseCluster("topology/clusters/ci.yaml", []byte("name: ci\n"+text))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := c.Signals(); err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "ci.yaml") {
			t.Errorf("%q gives %v, %v; want a refusal that names %s", text, got, err, want)
		}
	}
}
