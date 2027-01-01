// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"maps"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

// tempoBuiltIn are the defaults of Tempo 3.1.2's own, as it reports them at /status/runtime_config, without those it also reads for a
// tenant with an entry of its own.
const tempoBuiltIn = `
ingestion: {rate_limit_bytes: 30000000, burst_size_bytes: 30000000, max_traces_per_user: 10000}
read: {max_bytes_per_tag_values_query: 1000000}
metrics_generator: {generate_native_histograms: classic}
global: {max_bytes_per_trace: 5000000}
`

func TestAClusterWithItsOwnTracePeriodKeepsTemposLimits(t *testing.T) {
	t.Parallel()
	p := newRetentionProject(t, "mon", "dev")
	p.retains(t, "dev", map[string]any{"traces": "3d"})
	p.syncs(t, "dev")
	tempo := p.inForce(t)["tempo"]
	entry, _ := at(tempo, "tempo", "per_tenant_overrides", "dev").(map[string]any)
	limits := maps.Clone(entry)
	delete(limits, "compaction")
	platforms, _ := at(tempo, "tempo", "overrides", "defaults").(map[string]any)
	if len(platforms) == 0 {
		t.Fatal("the HelmRelease of Tempo has no defaults for every tenant")
	}
	if want := laidOver(decoded(t, []byte(tempoBuiltIn))[0], platforms); !reflect.DeepEqual(limits, want) {
		t.Errorf("Tempo holds dev to %v, want its defaults %v", limits, want)
	}
}

func TestEveryCommandThatDerivesThePeriodsNamesAShorterOne(t *testing.T) {
	t.Parallel()
	project := newRetentionProject(t, "mon", "dev")
	project.retains(t, "clusters", map[string]any{"logs": "7d"})
	for name, args := range map[string][]string{
		"observability set":     {"observability", "set", "--cluster", "mon", "--apply"},
		"cluster add":           ingestClusterArgs("prod"),
		"cluster sync":          {"cluster", "sync", "mon", "--files-only"},
		"cluster signal add":    {"cluster", "signal", "add", "dev", "traces", "--apply"},
		"cluster signal remove": {"cluster", "signal", "remove", "dev", "audit", "--apply"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := project.copied(t)
			out := p.must(t, args...)
			saysAll(t, out, "retention: logs of dev: from 30 days to 7 days\n", "retention: data older than that is deleted for good once the change reaches mon\n")
			if n := strings.Count(out, "logs of dev: "); n != 1 {
				t.Errorf("names the period of dev %d times:\n%s", n, out)
			}
			p.inForce(t).keep(t, []string{"mon", "dev"}, map[string]kept{"clusters": {"logs": "7d"}})
		})
	}
}

func TestCheckSaysThatAPeriodWithoutLGTMHasNoEffect(t *testing.T) {
	t.Parallel()
	p := newIngestProject(t, []string{"mon", "ci"})
	p.retains(t, "clusters", map[string]any{"logs": "7d"})
	out, err := exec.Command(p.cli, "--project", p.root, "check", "--only", "cluster-files").CombinedOutput()
	if err != nil {
		t.Errorf("autark8s check: %v", err)
	}
	saysAll(t, string(out), "retention: no cluster of this project runs LGTM: the periods it states have no effect here\n")
}
