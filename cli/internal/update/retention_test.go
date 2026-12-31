// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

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

// sameData says whether two texts of YAML state the same.
func sameData(t *testing.T, a, b string) bool {
	t.Helper()
	var x, y any
	if err := errors.Join(yaml.Unmarshal([]byte(a), &x), yaml.Unmarshal([]byte(b), &y)); err != nil {
		t.Fatal(err)
	}
	return reflect.DeepEqual(x, y)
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
			[]string{mine, "metrics of ci, for 20d", "telemetry.retention in topology/clusters/<name>.yaml"},
		},
		"ci as every tenant by a patch": {
			storePatch("loki", "{ loki: { runtimeConfig: { overrides: { ci: } } } }"),
			"name: ci\ntelemetry: { retention: { metrics: 14d }, signals: [metrics] }\n", nil,
		},
		"a default in a patch": {
			storePatch("tempo", "{ tempo: { retention: 48h } }"), ciStates,
			[]string{mine, "traces of every tenant", "for 48h", "observability.retention.clusters"},
		},
		"the hosts in a patch": {
			storePatch("loki", "{ loki: { runtimeConfig: { overrides: { hosts: { retention_period: 90d } } } } }"), ciStates,
			[]string{mine, "logs of hosts, for 90d", "observability.retention.hosts in autark8s.yaml"},
		},
		"the traces of a tenant in a patch": {
			storePatch("tempo", "{ tempo: { per_tenant_overrides: { obs: { compaction: { block_retention: 90d } } } } }"), ciStates,
			[]string{mine, "traces of obs, for 90d"},
		},
		"the audit rule of a tenant in a patch": {
			storePatch("loki", `{ loki: { runtimeConfig: { overrides: { obs: { retention_stream: [{ selector: '{log_type="audit"}', priority: 1, period: 2y }] } } } } }`), ciStates,
			[]string{mine, "audit of obs, for 2y"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := retentionProject(t, c.patch)
			out, stops := keepsRetention(t, root, update.KeepRetention.Apply)
			if stops != nil {
				t.Fatalf("stops on %v", stops)
			}
			if got := read(t, root, ciFile); !sameData(t, got, c.ci) {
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
	if got := read(t, root, "topology/clusters/observability.yaml"); !sameData(t, got, "name: observability\ntelemetry: { retention: { metrics: 30d }, signals: [metrics] }\n") {
		t.Errorf("observability is\n%s", got)
	}
	if got := read(t, root, "topology/clusters/obs.yaml"); strings.Contains(got, "retention") {
		t.Errorf("obs is\n%s", got)
	}
}

// The person says which periods to state, so a stop names none, and no setting for one of them.
func TestTheUpdateStopsAtAPatchOfThePlatformsPeriods(t *testing.T) {
	t.Parallel()
	json := func(store, ops string) func(*testing.T) string {
		return func(t *testing.T) string { return jsonPatch(t, store, ops) }
	}
	merge := func(store, values string) func(*testing.T) string {
		return func(t *testing.T) string { return retentionProject(t, storePatch(store, values)) }
	}
	const (
		metrics = "compactor_blocks_retention_period"
		ofCi    = "/spec/values/runtimeConfig/overrides/ci"
		limits  = "/spec/values/mimir/structuredConfig/limits/" + metrics
		ofLoki  = "/spec/values/loki/limits_config/retention_stream"
		stated  = "telemetry.retention in topology/clusters/<name>.yaml, for every cluster under observability.retention.clusters and for the hosts under observability.retention.hosts in autark8s.yaml"
		page    = "docs/latest/project/settings/#observabilityretention shows how"
	)
	for name, c := range map[string]struct {
		project func(*testing.T) string
		says    []string
		without string
	}{
		"replace of ci":             {json("mimir", "[{ op: replace, path: "+ofCi+"/"+metrics+", value: 20d }]"), []string{"`replace " + ofCi + "/" + metrics + "`", stated}, page},
		"a tenant's map taken out":  {json("mimir", "[{ op: remove, path: "+ofCi+" }]"), []string{"`remove " + ofCi + "`", stated}, page},
		"replace of the hosts":      {json("loki", "[{ op: replace, path: /spec/values/loki/runtimeConfig/overrides/hosts/retention_period, value: 90d }]"), []string{stated}, page},
		"replace of a default":      {json("mimir", "[{ op: replace, path: "+limits+", value: 60d }]"), []string{stated}, page},
		"replace of the traces":     {json("tempo", "[{ op: replace, path: /spec/values/tempo/retention, value: 60d }]"), []string{stated}, page},
		"replace of the audit rule": {json("loki", "[{ op: replace, path: "+ofLoki+"/0/period, value: 2y }]"), []string{"`replace " + ofLoki + "/0/period`", stated}, page},
		"the rules taken out":       {json("loki", "[{ op: remove, path: "+ofLoki+" }]"), []string{"`remove " + ofLoki + "`", stated}, page},
		"a rule of one's own":       {json("loki", "[{ op: add, path: "+ofLoki+"/-, value: { selector: '{app=\"debug\"}', priority: 2, period: 48h } }]"), []string{"`add " + ofLoki + "/-`", page}, stated},
		"a limit of one tenant":     {json("mimir", "[{ op: add, path: "+ofCi+"/ingestion_rate, value: 5 }]"), []string{"`add " + ofCi + "/ingestion_rate`", page}, stated},
		"a period and a limit":      {json("mimir", "[{ op: replace, path: "+ofCi+"/"+metrics+", value: 20d }, { op: add, path: "+ofCi+"/ingestion_rate, value: 5 }]"), []string{stated, page}, ""},
		"metrics kept for ever":     {merge("mimir", "{ mimir: { structuredConfig: { limits: { "+metrics+": } } } }"), []string{"the metrics of every tenant", stated}, page},
		"the hosts as every tenant": {merge("loki", "{ loki: { runtimeConfig: { overrides: { hosts: } } } }"), []string{"the logs of hosts", stated}, page},
		"the rules set to null":     {merge("loki", "{ loki: { limits_config: { retention_stream: } } }"), []string{"the audit of every tenant", stated}, page},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := c.project(t)
			before := filesOf(t, root)
			_, stops := keepsRetention(t, root, update.KeepRetention.Apply)
			if len(stops) != 1 || stops[0].File != mine || stops[0].Kind != update.Rechecked {
				t.Fatalf("stops on %+v", stops)
			}
			why := stops[0].Why
			for _, want := range c.says {
				if !strings.Contains(why, want) {
					t.Errorf("stops with %q, without %q", why, want)
				}
			}
			if c.without != "" && strings.Contains(why, c.without) {
				t.Errorf("stops with %q, which has %q", why, c.without)
			}
			if chosen := regexp.MustCompile(`\b\d+[ywdh]\b|retention(\.(clusters|hosts))?\.(metrics|logs|audit|traces)`).FindString(why); chosen != "" {
				t.Errorf("stops with %q, which chooses %q", why, chosen)
			}
			for file, text := range filesOf(t, root) {
				if before[file] != text {
					t.Errorf("changes %s", file)
				}
			}
			write(t, root, mine, "[]\n")
			if _, stops := keepsRetention(t, root, update.KeepRetention.Continue); stops != nil {
				t.Errorf("still stops on %v", stops)
			}
			if got := read(t, root, ciFile); !sameData(t, got, ciStates) {
				t.Errorf("ci is\n%s", got)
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

func TestTheUpdateGoesOnBesideAStoreThatThePersonDeletes(t *testing.T) {
	t.Parallel()
	for _, store := range []string{"mimir", "loki", "tempo"} {
		t.Run(store, func(t *testing.T) {
			t.Parallel()
			root := retentionProject(t, "kind: HelmRelease\nmetadata: { name: "+store+", namespace: lgtm }\n$patch: delete\n")
			if _, stops := keepsRetention(t, root, update.KeepRetention.Apply); stops != nil {
				t.Fatalf("stops on %+v", stops)
			}
			if got := read(t, root, ciFile); !sameData(t, got, ciStates) {
				t.Errorf("ci is\n%s", got)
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
	if got := read(t, root, ciFile); !sameData(t, got, ciStates) {
		t.Errorf("ci is\n%s", got)
	}
	if got := read(t, root, listsFolder+"generated/retention-patch.yaml"); !strings.Contains(got, "metrics: 60d") || !strings.Contains(got, "metrics: 14d") {
		t.Errorf("derives\n%s", got)
	}
}

func TestTheUpdateKeepsWhatThePersonStated(t *testing.T) {
	t.Parallel()
	const ofCi = "name: ci\ntelemetry: { retention: { logs: 7d }, signals: [metrics] }\n"
	for name, c := range map[string]struct{ patch, ci, project, want string }{
		"a period of ci": {"", ofCi, "", "name: ci\ntelemetry: { retention: { logs: 7d, metrics: 14d }, signals: [metrics] }\n"},
		"the clusters' period, beside the patch that took the platform's away": {
			storePatch("mimir", "{ mimir: { structuredConfig: { limits: { compactor_blocks_retention_period: } } } }"),
			"name: ci\ntelemetry: { signals: [metrics] }\n", "retention: { clusters: { metrics: 60d } }, ", ciStates,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := retentionProject(t, c.patch)
			write(t, root, ciFile, c.ci)
			edited(t, root, "autark8s.yaml", "ingest: {", c.project+"ingest: {")
			if _, stops := keepsRetention(t, root, update.KeepRetention.Continue); stops != nil {
				t.Fatalf("stops on %v", stops)
			}
			if got := read(t, root, ciFile); !sameData(t, got, c.want) {
				t.Errorf("ci is\n%swant\n%s", got, c.want)
			}
		})
	}
}

func TestAnLGTMNoStatedPeriodReachesStopsTheUpdate(t *testing.T) {
	t.Parallel()
	const apps = "kubernetes/observability/apps/kustomization.yaml"
	root := retentionProject(t, "")
	if err := os.RemoveAll(filepath.Join(root, listsFolder)); err != nil {
		t.Fatal(err)
	}
	write(t, root, "autark8s.yaml", "observability: { ingest: { url: https://x.example.com } }\n")
	write(t, root, apps, "kind: Kustomization\nresources: [../../autark8s/apps/lgtm]\n")
	before := filesOf(t, root)
	_, stops := keepsRetention(t, root, update.KeepRetention.Apply)
	var whys []string
	for _, s := range stops {
		if s.File != apps {
			t.Errorf("stops on %s", s.File)
		}
		whys = append(whys, s.Why)
	}
	for _, signal := range []string{"metrics", "logs"} {
		if want := "no stated period reaches it, and the " + signal + " of ci would no longer be kept for "; strings.Count(strings.Join(whys, "\n"), want) != 1 {
			t.Errorf("stops with %q, want %q once", whys, want)
		}
	}
	if after := filesOf(t, root); !reflect.DeepEqual(after, before) {
		t.Errorf("the files are %v, were %v", after, before)
	}
}

func TestTheUpdateListsThePeriodsWhereNoTenantWasListed(t *testing.T) {
	t.Parallel()
	root := retentionProject(t, "")
	if err := os.RemoveAll(filepath.Join(root, listsFolder, "generated")); err != nil {
		t.Fatal(err)
	}
	write(t, root, listsOwn, "kind: Kustomization\nresources: [../../../autark8s/apps/lgtm]\n")
	if _, stops := keepsRetention(t, root, update.KeepRetention.Apply); stops != nil {
		t.Fatalf("stops on %v", stops)
	}
	if got := read(t, root, listsOwn); !sameData(t, got, "kind: Kustomization\nresources: [../../../autark8s/apps/lgtm]\ncomponents: [generated]\n") {
		t.Errorf("the kustomization is\n%s", got)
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
	if got := read(t, root, ciFile); !sameData(t, got, ciStates) {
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
	for text, want := range map[string]string{
		"name: ci\nnode_pool: {}\n":                  "'node_pool' not allowed",
		"name: ci\ntelemetry: { signals: [oops] }\n": "/telemetry/signals/0",
		"name: ci\n---\nname: ci\n":                  "YAML document",
	} {
		root := retentionProject(t, "")
		write(t, root, ciFile, text)
		_, stops := keepsRetention(t, root, update.KeepRetention.Apply)
		if len(stops) != 1 || stops[0].File != ciFile || !strings.Contains(stops[0].Why, want) || !strings.Contains(stops[0].Why, "{ logs: 14d, metrics: 14d }") {
			t.Errorf("%q: stops on %v", text, stops)
		} else if strings.Contains(stops[0].Why, ciFile) {
			t.Errorf("%q: names the file twice: %s", text, stops[0].Why)
		}
		if got := read(t, root, ciFile); got != text {
			t.Errorf("%q becomes\n%s", text, got)
		}
	}
}
