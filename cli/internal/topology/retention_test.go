// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package topology

import (
	"maps"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAPeriod(t *testing.T) {
	const day = 24 * time.Hour
	for text, want := range map[string]time.Duration{
		"24h": day, "48h": 2 * day, "2d": 2 * day, "4w": 28 * day, "1y": 365 * day, "1w2d": 9 * day, "1440m": day,
		"0": 0, "0d": 0, "": 0, "23h": 0, "1439m": 0, "1.5d": 0, "-30d": 0, "30": 0, "30 d": 0, "30D": 0, "2d1w": 0, "forever": 0, "99999999999y": 0,
	} {
		got, err := Period(text)
		if got != want || (err == nil) != (want > 0) {
			t.Errorf("%q is %v, %v; want %v", text, got, err, want)
		}
	}
}

func TestAClustersRetention(t *testing.T) {
	for text, want := range map[string]Retention{
		"":                               {},
		"telemetry: { signals: [logs] }": {},
		"telemetry: { retention: {} }":   {},
		"telemetry: { retention: { logs: 48h, audit: 2y } }":                                     {"logs": "48h", "audit": "2y"},
		"x: &p { logs: 48h }\ntelemetry: { signals: [logs], retention: { <<: *p, traces: 3d } }": {"logs": "48h", "traces": "3d"},
	} {
		c, err := ParseCluster("ci.yaml", []byte("name: ci\n"+text))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := c.Retention(); err != nil || !maps.Equal(got, want) {
			t.Errorf("%q gives %v, %v; want %v", text, got, err, want)
		}
	}
}

func TestAMalformedRetentionOfAClusterIsRefused(t *testing.T) {
	for text, want := range map[string]string{
		"telemetry: []":                             "telemetry must be a mapping",
		"telemetry: { retention: }":                 "telemetry.retention: must be a mapping",
		"telemetry: { retention: 30d }":             "telemetry.retention: must be a mapping",
		"telemetry: { retention: { logs: } }":       "telemetry.retention.logs: ",
		"telemetry: { retention: { logs: 30 } }":    `telemetry.retention.logs: "30" is none`,
		"telemetry: { retention: { 1: 30d } }":      "telemetry.retention: must be a mapping",
		"telemetry: { retention: { log: 30d } }":    "telemetry.retention.log: no signal",
		"telemetry: { retention: { logs: [30d] } }": "telemetry.retention.logs: ",
	} {
		c, err := ParseCluster("topology/clusters/ci.yaml", []byte("name: ci\n"+text))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := c.Retention(); err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "ci.yaml") {
			t.Errorf("%q gives %v, %v; want a refusal that says %s", text, got, err, want)
		}
	}
}

func TestAClusterNamedHostsStatesNoPeriod(t *testing.T) {
	for text, refused := range map[string]bool{"telemetry: { signals: [logs] }": false, "telemetry: { retention: { logs: 30d } }": true} {
		c, err := ParseCluster("topology/clusters/hosts.yaml", []byte("name: hosts\n"+text))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Retention(); (err != nil) != refused || refused && !strings.Contains(err.Error(), "observability.retention.hosts") {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func TestValidateRefusesAPeriodTheSchemaLetsThrough(t *testing.T) {
	raw, err := os.ReadFile("../../../fixture-projects/forgejo/topology/clusters/production.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cluster, _, _ := strings.Cut(string(raw), "telemetry:")
	for _, c := range []struct{ path, text, want string }{
		{"autark8s.yaml", "observability: { retention: { clusters: { logs: 24h }, hosts: { audit: 1y } } }\n", ""},
		{"autark8s.yaml", "observability: { retention: { clusters: { logs: 23h } } }\n", "autark8s.yaml: observability.retention.clusters.logs: "},
		{"autark8s.yaml", "observability: { retention: { hosts: { logs: 0d } } }\n", "autark8s.yaml: observability.retention.hosts.logs: "},
		{"topology/clusters/production.yaml", cluster + "telemetry: { retention: { logs: 24h } }\n", ""},
		{"topology/clusters/production.yaml", cluster + "telemetry: { retention: { logs: 23h } }\n", "production.yaml: telemetry.retention.logs: "},
		{"topology/clusters/hosts.yaml", strings.Replace(cluster, "name: production", "name: hosts", 1) + "telemetry: { retention: { logs: 30d } }\n", "hosts.yaml: telemetry.retention: "},
	} {
		if _, err := Validate(c.path, []byte(c.text)); (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s with %q: %v; want %q", c.path, c.text[max(0, len(c.text)-80):], err, c.want)
		}
	}
}
