// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package project

import (
	"maps"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func TestTheProjectsRetention(t *testing.T) {
	for text, want := range map[string]struct {
		clusters, hosts topology.Retention
		refused         string
	}{
		"": {},
		"observability: { ingest: { cluster: mon } }":                                     {},
		"observability: { retention: { clusters: { logs: 48h }, hosts: { audit: 2y } } }": {clusters: topology.Retention{"logs": "48h"}, hosts: topology.Retention{"audit": "2y"}},
		"observability: { retention: }":                                                   {refused: "observability.retention: "},
		"observability: { retention: { clusters: } }":                                     {refused: "observability.retention.clusters: "},
		"observability: { retention: { ci: { logs: 14d } } }":                             {refused: "observability.retention.ci: "},
		"observability: { retention: { hosts: { traces: 14d } } }":                        {refused: "observability.retention.hosts.traces: "},
		"observability: { retention: { clusters: { metrics: 12h } } }":                    {refused: "observability.retention.clusters.metrics: "},
	} {
		root := t.TempDir()
		ingestFile(t, root, File, text+"\n")
		clusters, hosts, err := ReadRetention(root)
		if want.refused != "" {
			if err == nil || !strings.Contains(err.Error(), File+": "+want.refused) {
				t.Errorf("%s: %v, want a refusal of %s", text, err, want.refused)
			}
		} else if err != nil || !maps.Equal(clusters, want.clusters) || !maps.Equal(hosts, want.hosts) {
			t.Errorf("%s gives %v and %v, %v", text, clusters, hosts, err)
		}
	}
}
