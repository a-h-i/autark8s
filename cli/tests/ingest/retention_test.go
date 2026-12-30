// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"maps"
	"reflect"
	"testing"
)

// tempoDefaults is what Tempo 3.1.2 reports under defaults at /status/runtime_config with the platform's values, without what it also
// reads from there for a tenant with an entry of its own.
const tempoDefaults = `
ingestion:
  rate_limit_bytes: 30000000
  burst_size_bytes: 30000000
  max_traces_per_user: 10000
read:
  max_bytes_per_tag_values_query: 1000000
metrics_generator:
  processors: [service-graphs, span-metrics]
  generate_native_histograms: classic
global:
  max_bytes_per_trace: 5000000
`

func TestAClusterWithItsOwnTracePeriodKeepsTemposLimits(t *testing.T) {
	p := newRetentionProject(t, "mon", "dev")
	p.retains(t, "dev", map[string]any{"traces": "3d"})
	p.syncs(t, "dev")
	entry, _ := at(p.inForce(t)["tempo"], "tempo", "per_tenant_overrides", "dev").(map[string]any)
	limits := maps.Clone(entry)
	delete(limits, "compaction")
	if want := decoded(t, []byte(tempoDefaults))[0]; !reflect.DeepEqual(limits, want) {
		t.Errorf("Tempo holds dev to %v, want its defaults %v", limits, want)
	}
}
