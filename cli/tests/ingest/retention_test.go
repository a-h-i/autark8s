// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"bytes"
	"errors"
	"maps"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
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

// updates runs the step that keeps the periods, and returns what it stops on.
func (p ingestProject) updates(t *testing.T) []update.Unsettled {
	t.Helper()
	_, err := update.KeepRetention{}.Apply(update.Env{Root: p.path(""), Out: &bytes.Buffer{}})
	var stop *update.Stop
	if errors.As(err, &stop) {
		return stop.Files
	} else if err != nil {
		t.Fatal(err)
	}
	return nil
}

func TestAPatchRewrittenAsTheUpdateSaysKeepsWhatItSetAndEveryPeriod(t *testing.T) {
	type values = map[string]any
	const file = "of-mine.yaml"
	clusters := []string{"mon", "ci"}
	project := newRetentionProject(t, clusters...)
	for name, c := range map[string]struct {
		store, path string
		value       any
		at          []string
		want        any
	}{
		"a rule for other logs": {
			"loki", "/spec/values/loki/limits_config/retention_stream/-", values{"selector": `{app="debug"}`, "priority": 2, "period": "48h"},
			[]string{"loki", "limits_config", "retention_stream"},
			[]any{values{"selector": `{log_type="audit"}`, "priority": 1, "period": "8760h"}, values{"selector": `{app="debug"}`, "priority": 2, "period": "48h"}},
		},
		"another limit of ci": {
			"mimir", "/spec/values/runtimeConfig/overrides/ci/max_global_series_per_user", 300000,
			[]string{"runtimeConfig", "overrides", "ci", "max_global_series_per_user"}, 300000,
		},
		"another limit of the hosts": {
			"loki", "/spec/values/loki/runtimeConfig/overrides/hosts/ingestion_rate_mb", 20,
			[]string{"loki", "runtimeConfig", "overrides", "hosts", "ingestion_rate_mb"}, 20,
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := project.copied(t)
			p.patched(t, file, c.store, []any{values{"op": "add", "path": c.path, "value": c.value}})
			stops := p.updates(t)
			if len(stops) != 1 || !strings.HasSuffix(stops[0].File, file) {
				t.Fatalf("stops on %+v", stops)
			}
			why := stops[0].Why
			if strings.Contains(why, "State ") || strings.Contains(why, "retention.") {
				t.Errorf("has a period stated for what is none: %s", why)
			}
			advised := regexp.MustCompile("`({ op: add, .*})`").FindStringSubmatch(why)
			if advised == nil {
				t.Fatalf("does not say what to write: %s", why)
			}
			writeFile(t, p.path(lgtmOfMon+file), "- "+advised[1]+"\n")
			if stops := p.updates(t); stops != nil {
				t.Fatalf("still stops on %+v", stops)
			}
			s := p.inForce(t)
			s.keep(t, clusters, map[string]kept{"ci": {"metrics": "14d", "logs": "14d"}})
			if got := at(s[c.store], c.at...); !reflect.DeepEqual(got, c.want) {
				t.Errorf("the patch set %v, and now %v", c.want, got)
			}
		})
	}
}
