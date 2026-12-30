// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

const (
	ciFile = "topology/clusters/ci.yaml"
	mine   = listsFolder + "mine.yaml"
)

// retentionProject is listsProject once its lists have moved, with a patch of the person's own of a store.
func retentionProject(t *testing.T, patch string) string {
	t.Helper()
	root := listsProject(t)
	if out, stops := movesLists(t, root); out != "" || stops != nil {
		t.Fatalf("says %q, stops on %v", out, stops)
	}
	write(t, root, "kubernetes/observability/apps/kustomization.yaml", "kind: Kustomization\nresources: [lgtm]\n")
	if patch != "" {
		write(t, root, mine, patch)
		edited(t, root, listsOwn, "patches:\n", "patches:\n  - path: mine.yaml\n")
	}
	return root
}

// jsonPatch makes the person's patch a JSON patch of the store.
func jsonPatch(t *testing.T, store, ops string) string {
	t.Helper()
	root := retentionProject(t, ops)
	edited(t, root, listsOwn, "  - path: mine.yaml\n", "  - path: mine.yaml\n    target: { kind: HelmRelease, name: "+store+" }\n")
	return root
}

func storePatch(store, values string) string {
	return "kind: HelmRelease\nmetadata: { name: " + store + " }\nspec: { values: " + values + " }\n"
}

func keepsRetention(t *testing.T, root string, run func(update.KeepRetention, update.Env) ([]string, error)) (string, []update.Unsettled) {
	t.Helper()
	var out bytes.Buffer
	_, err := run(update.KeepRetention{}, update.Env{Root: root, Out: &out})
	var stop *update.Stop
	if errors.As(err, &stop) {
		return out.String(), stop.Files
	} else if err != nil {
		t.Fatal(err)
	}
	return out.String(), nil
}

const ciStates = "name: ci\ntelemetry: { retention: { logs: 14d, metrics: 14d }, signals: [metrics] }\n"

func TestTheUpdateStatesThe14DaysOfCi(t *testing.T) {
	t.Parallel()
	const metrics = "compactor_blocks_retention_period"
	for name, c := range map[string]struct {
		patch string
		ci    string
		says  []string
	}{
		"no patch":                  {"", ciStates, nil},
		"a patch of something else": {storePatch("mimir", "{ ingester: { replicas: 2 } }"), ciStates, nil},
		"a period of ci in a patch": {
			storePatch("mimir", "{ runtimeConfig: { overrides: { ci: { "+metrics+": 20d } } } }"),
			"name: ci\ntelemetry: { retention: { logs: 14d }, signals: [metrics] }\n",
			[]string{mine, "metrics of ci, for 20d", "telemetry.retention.metrics in " + ciFile},
		},
		"ci as every tenant by a patch": {
			storePatch("loki", "{ loki: { runtimeConfig: { overrides: { ci: } } } }"),
			"name: ci\ntelemetry: { retention: { metrics: 14d }, signals: [metrics] }\n", nil,
		},
		"a default in a patch": {
			storePatch("tempo", "{ tempo: { retention: 48h } }"), ciStates,
			[]string{mine, "traces of every tenant", "for 48h", "observability.retention.clusters.traces in autark8s.yaml"},
		},
		"the hosts in a patch": {
			storePatch("loki", "{ loki: { runtimeConfig: { overrides: { hosts: { retention_period: 90d } } } } }"), ciStates,
			[]string{mine, "logs of hosts, for 90d", "observability.retention.hosts.logs in autark8s.yaml"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := retentionProject(t, c.patch)
			out, stops := keepsRetention(t, root, update.KeepRetention.Apply)
			if stops != nil {
				t.Fatalf("stops on %v", stops)
			}
			if got := read(t, root, ciFile); got != c.ci {
				t.Errorf("ci is\n%swant\n%s", got, c.ci)
			}
			for _, want := range c.says {
				if !strings.Contains(out, want) {
					t.Errorf("says %q, without %q", out, want)
				}
			}
			if len(c.says) == 0 && out != "" {
				t.Errorf("says %q", out)
			}
			after := filesOf(t, root)
			if _, stops := keepsRetention(t, root, update.KeepRetention.Continue); stops != nil {
				t.Fatalf("again: stops on %v", stops)
			}
			for file, text := range filesOf(t, root) {
				if after[file] != text {
					t.Errorf("again: changes %s", file)
				}
			}
		})
	}
}

// With a default of the person's own, the platform's period for the cluster observability no longer shows in what is derived.
func TestTheUpdateStatesAPeriodThePlatformHadForAnotherCluster(t *testing.T) {
	t.Parallel()
	root := retentionProject(t, storePatch("mimir", "{ mimir: { structuredConfig: { limits: { compactor_blocks_retention_period: 60d } } } }"))
	if _, stops := keepsRetention(t, root, update.KeepRetention.Apply); stops != nil {
		t.Fatalf("stops on %v", stops)
	}
	if got := read(t, root, "topology/clusters/observability.yaml"); !strings.Contains(got, "retention: { metrics: 30d }") {
		t.Errorf("observability is\n%s", got)
	}
	if got := read(t, root, "topology/clusters/obs.yaml"); strings.Contains(got, "retention") {
		t.Errorf("obs is\n%s", got)
	}
}

func TestTheUpdateStopsBeforeAPeriodChanges(t *testing.T) {
	t.Parallel()
	json := func(store, ops string) func(*testing.T) string {
		return func(t *testing.T) string { return jsonPatch(t, store, ops) }
	}
	merge := func(store, values string) func(*testing.T) string {
		return func(t *testing.T) string { return retentionProject(t, storePatch(store, values)) }
	}
	const (
		metrics = "compactor_blocks_retention_period"
		limits  = "/spec/values/mimir/structuredConfig/limits/" + metrics
	)
	for name, c := range map[string]struct {
		project func(*testing.T) string
		says    []string
	}{
		"replace of ci": {
			json("mimir", "[{ op: replace, path: /spec/values/runtimeConfig/overrides/ci/"+metrics+", value: 20d }]"),
			[]string{"replace /spec/values/runtimeConfig/overrides/ci/" + metrics, "telemetry.retention.metrics in " + ciFile, "14 days"},
		},
		"replace of the hosts": {
			json("loki", "[{ op: replace, path: /spec/values/loki/runtimeConfig/overrides/hosts/retention_period, value: 90d }]"),
			[]string{"observability.retention.hosts.logs in autark8s.yaml"},
		},
		"replace of the audit rule": {
			json("loki", "[{ op: replace, path: /spec/values/loki/limits_config/retention_stream/0/period, value: 2y }]"),
			[]string{"observability.retention.clusters.audit in autark8s.yaml"},
		},
		"replace of a default":      {json("mimir", "[{ op: replace, path: "+limits+", value: 60d }]"), []string{"observability.retention.clusters.metrics"}},
		"replace of the traces":     {json("tempo", "[{ op: replace, path: /spec/values/tempo/retention, value: 60d }]"), []string{"observability.retention.clusters.traces"}},
		"metrics kept for ever":     {merge("mimir", "{ mimir: { structuredConfig: { limits: { "+metrics+": } } } }"), []string{"for ever", "from this version on for 30d", "such as 100y", "observability.retention.clusters.metrics"}},
		"the hosts as every tenant": {merge("loki", "{ loki: { runtimeConfig: { overrides: { hosts: } } } }"), []string{"logs of hosts for 720h", "for 8760h", "State 720h as observability.retention.hosts.logs"}},
		"no audit rule":             {merge("loki", "{ loki: { limits_config: { retention_stream: } } }"), []string{"State 720h as observability.retention.clusters.audit"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := c.project(t)
			before := filesOf(t, root)
			_, stops := keepsRetention(t, root, update.KeepRetention.Apply)
			if len(stops) == 0 {
				t.Fatal("does not stop")
			}
			for _, s := range stops {
				if s.File != mine || s.Kind != update.Rechecked {
					t.Errorf("stops on %+v", s)
				}
			}
			for _, want := range c.says {
				if !strings.Contains(stops[0].Why, want) {
					t.Errorf("stops with %q, without %q", stops[0].Why, want)
				}
			}
			for file, text := range filesOf(t, root) {
				if before[file] != text {
					t.Errorf("changes %s", file)
				}
			}
		})
	}
}

// The platform kept the tenants ci and observability by name, and neither has to be a cluster of the project.
func TestTheUpdateStopsBeforeADepartedTenantLosesData(t *testing.T) {
	t.Parallel()
	const metrics = "compactor_blocks_retention_period"
	defaults := "mimir: { structuredConfig: { limits: { " + metrics + ": %s } } }"
	for name, c := range map[string]struct{ period, kept, tenant, was string }{
		"observability": {"20d", "ci: { " + metrics + ": 14d }", "observability", "30d"},
		"ci":            {"7d", "observability: { " + metrics + ": 30d }", "ci", "14d"},
		"under a day":   {"12h", "observability: { " + metrics + ": 30d }", "ci", "14d"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			patch := func(more string) string {
				return storePatch("mimir", "{ "+strings.Replace(defaults, "%s", c.period, 1)+", runtimeConfig: { overrides: { "+c.kept+more+" } } }")
			}
			root := retentionProject(t, patch(""))
			for _, cluster := range []string{"ci", "observability"} {
				if err := os.Remove(filepath.Join(root, "topology/clusters", cluster+".yaml")); err != nil {
					t.Fatal(err)
				}
			}
			before := filesOf(t, root)
			_, stops := keepsRetention(t, root, update.KeepRetention.Apply)
			if len(stops) != 1 || stops[0].File != mine {
				t.Fatalf("stops on %+v", stops)
			}
			for _, want := range []string{"metrics of " + c.tenant + " for " + c.period, "not for " + c.was, "runtimeConfig.overrides." + c.tenant + "." + metrics + " to " + c.was} {
				if !strings.Contains(stops[0].Why, want) {
					t.Errorf("stops with %q, without %q", stops[0].Why, want)
				}
			}
			for file, text := range filesOf(t, root) {
				if before[file] != text {
					t.Errorf("changes %s", file)
				}
			}
			write(t, root, mine, patch(", "+c.tenant+": { "+metrics+": "+c.was+" }"))
			if _, stops := keepsRetention(t, root, update.KeepRetention.Continue); stops != nil {
				t.Errorf("still stops on %v", stops)
			}
		})
	}
}

func TestTheUpdateStopsAtAPatchThePeriodsCantStandBeside(t *testing.T) {
	t.Parallel()
	rules := storePatch("loki", `{ loki: { limits_config: { retention_stream: [{ selector: '{log_type="audit"}', priority: 1, period: 8760h }, { selector: '{app="x"}', priority: 2, period: 48h }] } } }`)
	from := func(first string) string {
		return "kind: HelmRelease\nmetadata: { name: tempo }\nspec: { valuesFrom: [" + first + "{ kind: Secret, name: mine }] }\n"
	}
	for name, c := range map[string]struct {
		stated, patch, settled, says string
	}{
		"rules of Loki's that an audit period would switch off": {"retention: { hosts: { audit: 2y } }, ", rules, "[]\n", "your rules would not hold for hosts"},
		"a list of values without the periods":                  {"", from(""), from("{ kind: ConfigMap, name: tempo-retention }, "), "{ kind: ConfigMap, name: tempo-retention }"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := retentionProject(t, c.patch)
			edited(t, root, "autark8s.yaml", "ingest: {", c.stated+"ingest: {")
			before := filesOf(t, root)
			for _, run := range []func(update.KeepRetention, update.Env) ([]string, error){update.KeepRetention.Apply, update.KeepRetention.Continue} {
				_, stops := keepsRetention(t, root, run)
				if len(stops) != 1 || stops[0].File != mine || !strings.Contains(stops[0].Why, c.says) {
					t.Fatalf("stops on %+v", stops)
				}
			}
			for file, text := range filesOf(t, root) {
				if before[file] != text {
					t.Errorf("changes %s", file)
				}
			}
			write(t, root, mine, c.settled)
			if _, stops := keepsRetention(t, root, update.KeepRetention.Continue); stops != nil {
				t.Errorf("still stops on %v", stops)
			}
		})
	}
}

func TestTheUpdateGoesOnOnceThePeriodIsStated(t *testing.T) {
	t.Parallel()
	root := jsonPatch(t, "mimir", "[{ op: replace, path: /spec/values/mimir/structuredConfig/limits/compactor_blocks_retention_period, value: 60d }]")
	if _, stops := keepsRetention(t, root, update.KeepRetention.Apply); len(stops) != 1 {
		t.Fatalf("stops on %v", stops)
	}
	write(t, root, mine, "[]\n")
	edited(t, root, "autark8s.yaml", "ingest: {", "retention: { clusters: { metrics: 60d } }, ingest: {")
	if _, stops := keepsRetention(t, root, update.KeepRetention.Continue); stops != nil {
		t.Fatalf("still stops on %v", stops)
	}
	if got := read(t, root, ciFile); got != ciStates {
		t.Errorf("ci is\n%s", got)
	}
	if got := read(t, root, listsFolder+"generated/retention-patch.yaml"); !strings.Contains(got, "metrics: 60d") || !strings.Contains(got, "metrics: 14d") {
		t.Errorf("derives\n%s", got)
	}
}

func TestThePeriodsWaitForTheListsOfTenants(t *testing.T) {
	t.Parallel()
	root := listsProject(t)
	write(t, root, "kubernetes/observability/apps/kustomization.yaml", "kind: Kustomization\nresources: [lgtm]\n")
	edited(t, root, listsOwn, "    options:\n", "    options:\n      immutable: true\n")
	before := filesOf(t, root)
	if _, stops := keepsRetention(t, root, update.KeepRetention.Apply); stops != nil {
		t.Errorf("stops on %v", stops)
	}
	for file, text := range filesOf(t, root) {
		if before[file] != text {
			t.Errorf("changes %s", file)
		}
	}
}

func TestThePeriodsOfAStackBesideAnOutsideIngest(t *testing.T) {
	t.Parallel()
	root := retentionProject(t, "")
	write(t, root, "autark8s.yaml", "observability: { ingest: { url: https://x.example.com } }\n")
	if _, stops := keepsRetention(t, root, update.KeepRetention.Apply); stops != nil {
		t.Fatalf("stops on %v", stops)
	}
	if got := read(t, root, ciFile); got != ciStates {
		t.Errorf("ci is\n%s", got)
	}
	if got := read(t, root, listsFolder+"generated/retention-patch.yaml"); !strings.Contains(got, "logs: 14d") {
		t.Errorf("derives\n%s", got)
	}
}

func TestAProjectWithoutLGTMOrWithoutCiStatesNothing(t *testing.T) {
	t.Parallel()
	without := retentionProject(t, "")
	if err := os.RemoveAll(filepath.Join(without, "kubernetes/observability/apps")); err != nil {
		t.Fatal(err)
	}
	noCi := retentionProject(t, "")
	if err := os.Remove(filepath.Join(noCi, ciFile)); err != nil {
		t.Fatal(err)
	}
	for name, root := range map[string]string{"no LGTM": without, "no ci": noCi} {
		if out, stops := keepsRetention(t, root, update.KeepRetention.Apply); out != "" || stops != nil {
			t.Errorf("%s: says %q, stops on %v", name, out, stops)
		}
		for file, text := range filesOf(t, root) {
			if strings.HasPrefix(file, "/topology") && strings.Contains(text, "retention") {
				t.Errorf("%s: states a period in %s", name, file)
			}
		}
	}
}

func TestATopologyFileTheUpdateCantAddToIsNamed(t *testing.T) {
	t.Parallel()
	root := retentionProject(t, "")
	write(t, root, ciFile, "{ name: ci }\n")
	_, stops := keepsRetention(t, root, update.KeepRetention.Apply)
	if len(stops) != 1 || stops[0].File != ciFile || !strings.Contains(stops[0].Why, "{ logs: 14d, metrics: 14d }") {
		t.Errorf("stops on %v", stops)
	}
}

// What the operations of a JSON patch set is stated where it is periods alone, and written anew where it is more.
func TestTheUpdateSaysWhatToDoWithEachOperationThatNoLongerBuilds(t *testing.T) {
	t.Parallel()
	const (
		metrics = "compactor_blocks_retention_period"
		ofCi    = "/spec/values/runtimeConfig/overrides/ci"
		rules   = "/spec/values/loki/limits_config/retention_stream"
		instead = "Write in place of it one operation"
	)
	for name, c := range map[string]struct {
		store, ops    string
		ciIsGone      bool
		says, without []string
	}{
		"a period and a limit of one tenant": {
			"mimir", "[{ op: replace, path: " + ofCi + "/" + metrics + ", value: 20d }, { op: add, path: " + ofCi + "/ingestion_rate, value: 5 }]", false,
			[]string{"its operations `replace " + ofCi + "/" + metrics + "` and `add " + ofCi + "/ingestion_rate` find", "path: " + ofCi + ", value: {\"" + metrics + "\":\"20d\",\"ingestion_rate\":5} }`"},
			[]string{"State "},
		},
		"the whole map of a tenant, with its period alone": {
			"mimir", "[{ op: replace, path: " + ofCi + ", value: { " + metrics + ": 20d } }]", false,
			[]string{"State 20d as telemetry.retention.metrics in " + ciFile}, []string{instead},
		},
		"a tenant's map taken out": {
			"mimir", "[{ op: remove, path: " + ofCi + " }]", false,
			[]string{"State 30d as telemetry.retention.metrics in " + ciFile, "14 days"}, []string{instead},
		},
		"a period of a tenant that is no cluster": {
			"mimir", "[{ op: replace, path: " + ofCi + "/" + metrics + ", value: 20d }]", true,
			[]string{"path: " + ofCi + ", value: {\"" + metrics + "\":\"20d\"} }`"}, []string{"State "},
		},
		"the audit rule taken out": {
			"loki", "[{ op: remove, path: " + rules + " }, { op: replace, path: /spec/values/loki/limits_config/retention_period, value: 60d }]", false,
			[]string{"State 60d as observability.retention.clusters.audit"}, []string{"100y"},
		},
		"another rule before the platform's": {
			"loki", "[{ op: add, path: " + rules + "/0, value: { selector: '{app=\"debug\"}', priority: 2, period: 48h } }, { op: replace, path: " + rules + "/1/period, value: 2y }]", false,
			[]string{instead, `{"period":"2y","priority":1,"selector":"{log_type=\"audit\"}"}`, `{app=\"debug\"}`}, []string{"State "},
		},
		"a check of a period": {
			"tempo", "[{ op: test, path: /spec/values/tempo/retention, value: 336h }]", false,
			[]string{"Take it out"}, []string{"State ", instead},
		},
		"a period moved to another tenant": {
			"mimir", "[{ op: move, from: " + ofCi + ", path: /spec/values/runtimeConfig/overrides/obs }]", false,
			[]string{"State 14d as telemetry.retention.metrics in topology/clusters/obs.yaml", "State 30d as telemetry.retention.metrics in " + ciFile}, []string{instead},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := jsonPatch(t, c.store, c.ops)
			if c.ciIsGone {
				if err := os.Remove(filepath.Join(root, ciFile)); err != nil {
					t.Fatal(err)
				}
			}
			_, stops := keepsRetention(t, root, update.KeepRetention.Apply)
			var all []string
			for _, s := range stops {
				all = append(all, s.Why)
			}
			why := strings.Join(all, "\n")
			for _, want := range c.says {
				if !strings.Contains(why, want) {
					t.Errorf("stops with %q, without %q", why, want)
				}
			}
			for _, wrong := range c.without {
				if strings.Contains(why, wrong) {
					t.Errorf("stops with %q, which has %q", why, wrong)
				}
			}
		})
	}
}

// A default stated on the way is as much a loss for a tenant the platform kept by name as one in a patch.
func TestAShorterDefaultStatedOnTheWayStopsForADepartedTenant(t *testing.T) {
	t.Parallel()
	const metrics = "compactor_blocks_retention_period"
	root := jsonPatch(t, "mimir", "[{ op: replace, path: /spec/values/mimir/structuredConfig/limits/"+metrics+", value: 7d }]")
	for _, cluster := range []string{"ci", "observability"} {
		if err := os.Remove(filepath.Join(root, "topology/clusters", cluster+".yaml")); err != nil {
			t.Fatal(err)
		}
	}
	if _, stops := keepsRetention(t, root, update.KeepRetention.Apply); len(stops) != 1 || !strings.Contains(stops[0].Why, "State 7d as observability.retention.clusters.metrics") {
		t.Fatalf("stops on %+v", stops)
	}
	write(t, root, mine, "[]\n")
	edited(t, root, "autark8s.yaml", "ingest: {", "retention: { clusters: { metrics: 7d } }, ingest: {")
	before := filesOf(t, root)
	_, stops := keepsRetention(t, root, update.KeepRetention.Continue)
	if len(stops) != 2 {
		t.Fatalf("stops on %+v", stops)
	}
	for i, c := range []struct{ tenant, was string }{{"ci", "14d"}, {"observability", "30d"}} {
		for _, want := range []string{"metrics of " + c.tenant + " for 7d", "not for " + c.was, "HelmRelease mimir, in " + listsOwn, "runtimeConfig.overrides." + c.tenant + "." + metrics + " to " + c.was} {
			if stops[i].File != "autark8s.yaml" || !strings.Contains(stops[i].Why, want) {
				t.Errorf("stops on %+v, without %q", stops[i], want)
			}
		}
	}
	for file, text := range filesOf(t, root) {
		if before[file] != text {
			t.Errorf("changes %s", file)
		}
	}
	keep := "{ op: add, path: /spec/values/runtimeConfig/overrides/%s, value: { " + metrics + ": %s } }"
	write(t, root, mine, "- "+fmt.Sprintf(keep, "ci", "14d")+"\n- "+fmt.Sprintf(keep, "observability", "30d")+"\n")
	if _, stops := keepsRetention(t, root, update.KeepRetention.Continue); stops != nil {
		t.Errorf("still stops on %+v", stops)
	}
	if got := read(t, root, listsFolder+"generated/retention-patch.yaml"); !strings.Contains(got, "metrics: 7d") {
		t.Errorf("derives\n%s", got)
	}
}
