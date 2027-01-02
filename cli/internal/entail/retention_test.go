// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package entail

import (
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/topology"
)

const (
	lgtmOfT     = "kubernetes/t/apps/lgtm/"
	periodsOfT  = lgtmOfT + "generated/" + RetentionPatch
	outsideURL  = "url: https://x.example.com"
	clusterFile = "topology/clusters/t.yaml"
)

// A folder beside LGTM's deletes a release of its own, not the platform's.
func TestADeletionInAFolderBesideLGTMLeavesTheStoreToBeChecked(t *testing.T) {
	const release, inLGTM = "kind: HelmRelease\nmetadata: { name: loki }\n", "kind: HelmRelease\nmetadata: { name: loki, namespace: lgtm }\n"
	root := withLGTM(t, "", "")
	write(t, root, "kubernetes/t/apps/kustomization.yaml", "kind: Kustomization\nresources: [lgtm, other]\n")
	write(t, root, "kubernetes/t/apps/other/kustomization.yaml", "kind: Kustomization\nresources: [loki.yaml]\npatches: [{ path: gone.yaml }]\n")
	write(t, root, "kubernetes/t/apps/other/gone.yaml", inLGTM+"$patch: delete\n")
	write(t, root, lgtmOfT+"mine.yaml", release+"spec: { valuesFrom: null }\n")
	write(t, root, lgtmOfT+"kustomization.yaml", "kind: Kustomization\nresources: [../../../autark8s/apps/lgtm]\npatches: [{ path: mine.yaml }]\n")
	if _, err := forCluster(root, "t", nil); err == nil || !strings.Contains(err.Error(), lgtmOfT+"mine.yaml takes the ConfigMap loki-retention out") {
		t.Errorf("refused with %v", err)
	}
	write(t, root, lgtmOfT+"mine.yaml", inLGTM+"$patch: delete\n")
	if _, err := forCluster(root, "t", nil); err != nil {
		t.Errorf("the store deleted where it is built: %v", err)
	}
}

// withLGTM is a project whose cluster t runs LGTM and sends logs to an ingest outside the project. The cluster and the project state
// the retention, in braces, each unless empty.
func withLGTM(t *testing.T, own, project string) string {
	t.Helper()
	root := sendingOut(t)
	runsLGTM(t, root)
	restate(t, root, own, project)
	return root
}

func restate(t *testing.T, root, own, project string) {
	t.Helper()
	text, _, _ := strings.Cut(read(t, root, clusterFile), "telemetry:")
	telemetry := "signals: [logs]"
	if own != "" {
		telemetry += ", retention: " + own
	}
	write(t, root, clusterFile, text+"telemetry: { "+telemetry+" }\n")
	settings := "ingest: { " + outsideURL + " }"
	if project != "" {
		settings += ", retention: " + project
	}
	raw := read(t, root, "autark8s.yaml")
	write(t, root, "autark8s.yaml", "observability: { "+settings+" }\n"+raw[strings.Index(raw, "\n")+1:])
}

// derivedValues are the periods the derived patch gives the platform's input.
func derivedValues(t *testing.T, root string) Periods {
	t.Helper()
	var patch struct {
		Spec struct {
			Values Periods `yaml:"defaultValues"`
		}
	}
	if err := yaml.Unmarshal([]byte(read(t, root, periodsOfT)), &patch); err != nil {
		t.Fatal(err)
	}
	return patch.Spec.Values
}

func TestThePlatformsPeriodsAreThoseOfItsInput(t *testing.T) {
	raw, err := os.ReadFile("../../../kubernetes/apps/lgtm/retention/input.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var input struct {
		Spec struct {
			Values Periods `yaml:"defaultValues"`
		}
	}
	if err := yaml.Unmarshal(raw, &input); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(input.Spec.Values, platformPeriods) {
		t.Errorf("the input has %v, and the CLI compares with %v", input.Spec.Values, platformPeriods)
	}
}

func TestWhatIsStatedIsAllThatIsDerived(t *testing.T) {
	type tenants = map[string]topology.Retention
	for name, c := range map[string]struct {
		own, project string
		want         Periods
	}{
		"nothing":                              {"", "", Periods{}},
		"as it is written":                     {"{ logs: 48h, metrics: 2w }", "{ clusters: { audit: 2y }, hosts: { logs: 1y } }", Periods{topology.Retention{"audit": "2y"}, tenants{"t": {"logs": "48h", "metrics": "2w"}, "hosts": {"logs": "1y"}}}},
		"a default for traces, for Tempo":      {"{ traces: 4w }", "{ clusters: { traces: 4w } }", Periods{topology.Retention{"traces": "672h"}, tenants{"t": {"traces": "4w"}}}},
		"a default for traces that is no hour": {"", "{ clusters: { traces: 1d30m } }", Periods{topology.Retention{"traces": "24h30m0s"}, nil}},
		// One text for one period leaves the tenant with the default rules.
		"audit as long as the clusters'":      {"{ audit: 2y }", "{ clusters: { audit: 730d } }", Periods{topology.Retention{"audit": "730d"}, tenants{"t": {"audit": "730d"}}}},
		"audit of the clusters as the hosts'": {"", "{ clusters: { audit: 365d } }", Periods{topology.Retention{"audit": "365d"}, tenants{"hosts": {"audit": "365d"}}}},
	} {
		t.Run(name, func(t *testing.T) {
			root := withLGTM(t, c.own, c.project)
			sync(t, root)
			if got := derivedValues(t, root); !maps.Equal(got.Clusters, c.want.Clusters) || !maps.EqualFunc(got.Tenants, c.want.Tenants, func(a, b topology.Retention) bool { return maps.Equal(a, b) }) {
				t.Errorf("derives %v, want %v", got, c.want)
			}
			var own struct{ Components []string }
			if err := yaml.Unmarshal([]byte(read(t, root, lgtmOfT+"kustomization.yaml")), &own); err != nil || !slices.Equal(own.Components, []string{"generated"}) {
				t.Errorf("the kustomization of LGTM lists the components %v, %v", own.Components, err)
			}
			if again := changes(sync(t, root)); len(again) > 0 {
				t.Errorf("a second sync changes %v", again)
			}
		})
	}
}

// The stores of an LGTM that was the ingest still hold its tenants' data.
func TestAnLGTMThatIsNoLongerTheIngestKeepsItsTenants(t *testing.T) {
	root := withLGTM(t, "", "")
	state(t, root, "{ cluster: t }")
	writePlan(t, root, planOfReceiver(t, root))
	before := read(t, root, lgtmOfT+"generated/kustomization.yaml")
	restate(t, root, "", "{ clusters: { logs: 60d } }")
	got := changes(sync(t, root))
	if want := "change t/apps/lgtm/generated/" + RetentionPatch; !slices.Contains(got, want) {
		t.Errorf("the changes are %v, without %q", got, want)
	}
	if after := read(t, root, lgtmOfT+"generated/kustomization.yaml"); after != before {
		t.Errorf("the derived list was\n%s\nand is\n%s", before, after)
	}
}

func planOfReceiver(t *testing.T, root string) Plan {
	t.Helper()
	p, err := forCluster(root, "t", nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestShorterPeriodsAreNamedOnceByTenantAndSignal(t *testing.T) {
	const day = 24 * time.Hour
	root := withLGTM(t, "{ logs: 7d, traces: 60d }", "")
	p := planOfReceiver(t, root)
	if want := []Shorter{{"t", "logs", 30 * day, 7 * day}}; !slices.Equal(p.Retention.Shorter, want) || !slices.Equal(p.Retention.Stacks, []string{"t"}) {
		t.Errorf("shorter are %v in %v, want %v", p.Retention.Shorter, p.Retention.Stacks, want)
	}
	writePlan(t, root, p)
	if p := planOfReceiver(t, root); len(p.Retention.Shorter) > 0 {
		t.Errorf("a second sync names %v", p.Retention.Shorter)
	}
	// Without its 60 days the cluster falls back to the platform's 14.
	restate(t, root, "{ logs: 30d }", "")
	if got, want := planOfReceiver(t, root).Retention.Shorter, []Shorter{{"t", "traces", 60 * day, 14 * day}}; !slices.Equal(got, want) {
		t.Errorf("a period taken out: shorter are %v, want %v", got, want)
	}
}

func TestATracePeriodInMillisecondsIsNamedWhenItBecomesShorter(t *testing.T) {
	const day = 24 * time.Hour
	root := withLGTM(t, "", "{ clusters: { traces: 30d1ms } }")
	sync(t, root)
	restate(t, root, "", "{ clusters: { traces: 7d } }")
	if got, want := planOfReceiver(t, root).Retention.Shorter, []Shorter{{"t", "traces", 30*day + time.Millisecond, 7 * day}}; !slices.Equal(got, want) {
		t.Errorf("shorter are %v, want %v", got, want)
	}
}

// A writer of another project may have no Alertmanager config here, and so no name.
func TestAShorterDefaultIsNamedWhenNoTenantShowsIt(t *testing.T) {
	const day = 24 * time.Hour
	root := withLGTM(t, "{ logs: 90d }", "")
	sync(t, root)
	restate(t, root, "{ logs: 90d }", "{ clusters: { logs: 7d, traces: 7d } }")
	p := planOfReceiver(t, root)
	// The cluster itself shows the default for traces.
	if want := []Shorter{{"t", "traces", 14 * day, 7 * day}, {"", "logs", 30 * day, 7 * day}}; !slices.Equal(p.Retention.Shorter, want) || !slices.Equal(p.Retention.Stacks, []string{"t"}) {
		t.Errorf("shorter are %v in %v, want %v", p.Retention.Shorter, p.Retention.Stacks, want)
	}
	writePlan(t, root, p)
	if again := planOfReceiver(t, root).Retention.Shorter; len(again) > 0 {
		t.Errorf("a second sync names %v", again)
	}
}

func TestAPatchOfWhatTempoHoldsEveryTenantToIsNamedWhereItDoesNotReach(t *testing.T) {
	const mine = lgtmOfT + "mine.yaml"
	for name, c := range map[string]struct {
		own, values string
		want        map[string][]string
	}{
		"the defaults":                    {"{ traces: 3d }", "overrides: { defaults: { ingestion: { max_traces_per_user: 5 } } }", map[string][]string{mine: {"t"}}},
		"the tenant *":                    {"{ traces: 3d }", "per_tenant_overrides: { '*': { ingestion: { max_traces_per_user: 5 } } }", map[string][]string{mine: {"t"}}},
		"another tenant":                  {"{ traces: 3d }", "per_tenant_overrides: { x: { ingestion: { max_traces_per_user: 5 } } }", nil},
		"the tenant *, and no own period": {"", "per_tenant_overrides: { '*': { ingestion: { max_traces_per_user: 5 } } }", nil},
	} {
		t.Run(name, func(t *testing.T) {
			root := withLGTM(t, c.own, "")
			write(t, root, mine, "kind: HelmRelease\nmetadata: { name: tempo }\nspec: { values: { tempo: { "+c.values+" } } }\n")
			write(t, root, lgtmOfT+"kustomization.yaml", "kind: Kustomization\nresources: [../../../autark8s/apps/lgtm]\npatches: [{ path: mine.yaml }]\n")
			if got := planOfReceiver(t, root).Retention.Passed; !reflect.DeepEqual(got, c.want) {
				t.Errorf("names %v, want %v", got, c.want)
			}
		})
	}
}

func TestADerivedFileThatCantBeReadIsNamed(t *testing.T) {
	root := withLGTM(t, "", "")
	sync(t, root)
	write(t, root, periodsOfT, "<<<<<<< ours\nspec: {}\n=======\n")
	p := planOfReceiver(t, root)
	if !slices.Equal(p.Retention.Unread, []string{periodsOfT}) {
		t.Errorf("names %v", p.Retention.Unread)
	}
	writePlan(t, root, p)
	if p := planOfReceiver(t, root); len(p.Retention.Unread) > 0 {
		t.Errorf("once written anew it names %v", p.Retention.Unread)
	}
}

func TestAPatchThatTakesThePeriodsAwayIsRefused(t *testing.T) {
	const mine = lgtmOfT + "mine.yaml"
	for name, c := range map[string]struct {
		target, patch string
		refused       bool
	}{
		"a list of its own":                    {"", "kind: HelmRelease\nmetadata: { name: loki }\nspec: { valuesFrom: [{ kind: Secret, name: mine }] }\n", true},
		"no list":                              {"", "kind: HelmRelease\nmetadata: { name: loki }\nspec: { valuesFrom: null }\n", true},
		"an operation that removes it":         {", target: { name: loki }", "[{ op: remove, path: /spec/valuesFrom/0 }]", true},
		"a list with the periods":              {"", "kind: HelmRelease\nmetadata: { name: loki }\nspec: { valuesFrom: [{ kind: ConfigMap, name: loki-retention }, { kind: Secret, name: mine }] }\n", false},
		"one that a second document puts back": {"", "kind: HelmRelease\nmetadata: { name: loki }\nspec: { valuesFrom: null }\n---\nkind: HelmRelease\nmetadata: { name: loki }\nspec: { valuesFrom: [{ kind: ConfigMap, name: loki-retention }] }\n", false},
		"a deletion that may miss":             {", target: { kind: HelmRelease, name: loki, labelSelector: remove=yes }", "$patch: delete\n", true},
		"one by its label alone":               {", target: { labelSelector: remove=yes }", "kind: HelmRelease\nmetadata: { name: loki }\n$patch: delete\n", true},
		"a store that is deleted":              {"", "kind: HelmRelease\nmetadata: { name: loki, namespace: lgtm }\n$patch: delete\n", false},
		"one without its namespace":            {"", "kind: HelmRelease\nmetadata: { name: loki }\n$patch: delete\n", true},
		"an operation that adds one":           {", target: { name: loki }", "[{ op: add, path: /spec/valuesFrom/-, value: { kind: Secret, name: mine } }]", false},
	} {
		t.Run(name, func(t *testing.T) {
			root := withLGTM(t, "", "")
			write(t, root, mine, c.patch)
			write(t, root, lgtmOfT+"kustomization.yaml", "kind: Kustomization\nresources: [../../../autark8s/apps/lgtm]\npatches: [{ path: mine.yaml"+c.target+" }]\n")
			_, err := forCluster(root, "t", nil)
			if refused := err != nil && strings.Contains(err.Error(), mine+" takes the ConfigMap loki-retention out"); refused != c.refused || err != nil && !refused {
				t.Errorf("refused %v: %v", refused, err)
			}
		})
	}
}

func TestLokisRulesInAPatchStandBesideAuditPeriodsAsLongAsTheClusters(t *testing.T) {
	for project, want := range map[string][]string{
		"{ hosts: { audit: 1y } }": nil,
		"{ hosts: { audit: 2y } }": {lgtmOfT + "mine.yaml changes Loki's default retention rules", "would not hold for hosts", "State the clusters' period for it as observability.retention.hosts.audit in autark8s.yaml"},
	} {
		root := withLGTM(t, "", project)
		write(t, root, lgtmOfT+"mine.yaml", "kind: HelmRelease\nmetadata: { name: loki }\nspec: { values: { loki: { limits_config: { retention_stream: [{ selector: '{app=\"x\"}', priority: 2, period: 48h }] } } } }\n")
		write(t, root, lgtmOfT+"kustomization.yaml", "kind: Kustomization\nresources: [../../../autark8s/apps/lgtm]\npatches: [{ path: mine.yaml }]\n")
		_, err := forCluster(root, "t", nil)
		if (err != nil) != (len(want) > 0) {
			t.Errorf("%s: %v", project, err)
			continue
		}
		for _, part := range want {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("%s: refused with %q, without %q", project, err, part)
			}
		}
	}
}

func TestWhereAStatedPeriodHasNoEffect(t *testing.T) {
	notes := func(root string) Retention {
		t.Helper()
		p := planOfReceiver(t, root)
		all, err := RetentionNotes(root)
		if err != nil {
			t.Fatal(err)
		}
		if p.Retention.Unapplied != all.Unapplied || !slices.Equal(p.Retention.Unreached, all.Unreached) || !reflect.DeepEqual(p.Retention.Unsent["t"], all.Unsent["t"]) {
			t.Errorf("sync notes %+v, and check %+v", p.Retention, all)
		}
		return all
	}
	root := withLGTM(t, "{ logs: 60d, metrics: 60d }", "")
	if n := notes(root); n.Unapplied || len(n.Unreached) > 0 || !slices.Equal(n.Unsent["t"], []string{"metrics"}) {
		t.Errorf("a signal it does not send: %+v", n)
	}
	write(t, root, "kubernetes/t/apps/kustomization.yaml", "kind: Kustomization\nresources: [../../autark8s/apps/lgtm]\n")
	if err := os.RemoveAll(root + "/" + lgtmOfT); err != nil {
		t.Fatal(err)
	}
	if n := notes(root); n.Unapplied || !slices.Equal(n.Unreached, []string{"t"}) {
		t.Errorf("an LGTM without a folder: %+v", n)
	}
	write(t, root, "kubernetes/t/apps/kustomization.yaml", "kind: Kustomization\nresources: []\n")
	if n := notes(root); !n.Unapplied {
		t.Errorf("no LGTM: %+v", n)
	}
	restate(t, root, "", "")
	if n := notes(root); n.Unapplied || len(n.Unsent) > 0 {
		t.Errorf("nothing stated: %+v", n)
	}
}
