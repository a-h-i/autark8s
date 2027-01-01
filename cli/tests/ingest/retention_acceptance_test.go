// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"fmt"
	"maps"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/internal/yamledit"
)

// The acceptance tests of retention stated in the project, as the maintainer approved its scenarios. The update's are in
// mise-tasks/tests/manage-projects/retention-update-acceptance.
// They read the periods in force and what the commands say, not the names of the derived files, the input or its keys.

// partner is a writer of another project, which the project says nothing about.
const partner = "partner"

// kept is how long a tenant's signals are kept, as Prometheus durations.
type kept map[string]string

// today is what a tenant keeps in a project that states nothing.
func today(tenant string) kept {
	if tenant == "hosts" {
		return kept{"metrics": "1y", "logs": "1y", "audit": "1y"}
	}
	return kept{"metrics": "30d", "logs": "30d", "traces": "14d", "audit": "1y"}
}

// stores are the values Mimir, Loki and Tempo run with, by release.
type stores map[string]map[string]any

// storesOf are the values of the stores in the LGTM that the cluster of the project's folder kubernetes/ runs.
func storesOf(t *testing.T, kubernetes, cluster string) stores {
	t.Helper()
	return storesIn(t, builtLGTM(t, kubernetes, cluster))
}

// storesIn renders the ResourceSets of a build, and lays each release's own values over those it reads from ConfigMaps, as Flux does.
func storesIn(t *testing.T, build []byte) stores {
	t.Helper()
	objects := decoded(t, build)
	// The stack's own build holds the ResourceSet of the periods and its input.
	objects = append(objects, rendered(t, objects)...)
	s := stores{}
	for _, object := range objects {
		name, _ := at(object, "metadata", "name").(string)
		if object["kind"] != "HelmRelease" || !slices.Contains([]string{"mimir", "loki", "tempo"}, name) {
			continue
		}
		values := map[string]any{}
		sources, _ := at(object, "spec", "valuesFrom").([]any)
		for _, source := range sources {
			values = laidOver(values, valuesFrom(t, objects, name, source.(map[string]any)))
		}
		own, _ := at(object, "spec", "values").(map[string]any)
		s[name] = laidOver(values, own)
	}
	if len(s) != 3 {
		t.Fatalf("the stack has the stores %v, want Mimir, Loki and Tempo", slices.Sorted(maps.Keys(s)))
	}
	return s
}

func toYAML(t *testing.T, value any) string {
	t.Helper()
	raw, err := yaml.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func decoded(t *testing.T, raw []byte) []map[string]any {
	t.Helper()
	docs, err := yamledit.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, doc := range docs {
		object := map[string]any{}
		if err := doc.Decode(&object); err != nil {
			t.Fatal(err)
		}
		out = append(out, object)
	}
	return out
}

// rendered is what the Flux Operator makes of the ResourceSets among the objects.
func rendered(t *testing.T, objects []map[string]any) []map[string]any {
	t.Helper()
	folder := t.TempDir()
	write := func(name string, objects ...map[string]any) string {
		file := filepath.Join(folder, name)
		var docs []string
		for _, object := range objects {
			docs = append(docs, toYAML(t, object))
		}
		writeFile(t, file, strings.Join(docs, "---\n"))
		return file
	}
	var sets, inputs, out []map[string]any
	for _, object := range objects {
		switch object["kind"] {
		case "ResourceSet":
			sets = append(sets, object)
		case "ResourceSetInputProvider":
			inputs = append(inputs, object)
		}
	}
	for _, set := range sets {
		args := []string{"build", "rset", "-f", write("set.yaml", set)}
		if at(set, "spec", "inputsFrom") != nil {
			args = append(args, "--inputs-from-provider", write("inputs.yaml", inputs...))
		}
		made, err := exec.Command("flux-operator", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("the ResourceSet %v does not render: %v\n%s", at(set, "metadata", "name"), err, made)
		}
		out = append(out, decoded(t, made)...)
	}
	return out
}

// valuesFrom reads the values a release takes from a ConfigMap.
func valuesFrom(t *testing.T, objects []map[string]any, release string, source map[string]any) map[string]any {
	t.Helper()
	key, _ := source["valuesKey"].(string)
	if key == "" {
		key = "values.yaml"
	}
	for _, object := range objects {
		if object["kind"] != source["kind"] || at(object, "metadata", "name") != source["name"] {
			continue
		}
		if text, ok := at(object, "data", key).(string); ok {
			return decoded(t, []byte(text))[0]
		}
	}
	t.Fatalf("%s takes values from %v, which nothing makes", release, source)
	return nil
}

// laidOver is Flux's merge of two sets of values: maps merge, and anything else is replaced.
func laidOver(under, over map[string]any) map[string]any {
	out := maps.Clone(under)
	for key, value := range over {
		a, isMap := out[key].(map[string]any)
		b, wasMap := value.(map[string]any)
		if isMap && wasMap {
			value = laidOver(a, b)
		}
		out[key] = value
	}
	return out
}

// at is the value at the path, or nil.
func at(values any, path ...string) any {
	for _, key := range path {
		inner, _ := values.(map[string]any)
		values = inner[key]
	}
	return values
}

// written is a tenant's period for a signal as its store reads it, and whether it is the store's default.
func (s stores) written(tenant, signal string) (period string, isDefault bool) {
	var own, all any
	switch signal {
	case "metrics":
		own = at(s["mimir"], "runtimeConfig", "overrides", tenant, "compactor_blocks_retention_period")
		all = at(s["mimir"], "mimir", "structuredConfig", "limits", "compactor_blocks_retention_period")
	case "logs":
		own = at(s["loki"], "loki", "runtimeConfig", "overrides", tenant, "retention_period")
		all = at(s["loki"], "loki", "limits_config", "retention_period")
	case "audit":
		// A tenant with rules of its own does not read the default ones.
		if rules := at(s["loki"], "loki", "runtimeConfig", "overrides", tenant, "retention_stream"); rules != nil {
			own = auditPeriod(rules)
		} else {
			all = auditPeriod(at(s["loki"], "loki", "limits_config", "retention_stream"))
		}
		if own == nil && all == nil {
			return s.written(tenant, "logs")
		}
	case "traces":
		own = at(s["tempo"], "tempo", "per_tenant_overrides", tenant, "compaction", "block_retention")
		all = at(s["tempo"], "tempo", "retention")
	}
	if own != nil {
		return fmt.Sprint(own), false
	}
	return fmt.Sprint(all), true
}

// auditPeriod is the period of the rule for the audit log, the one of the highest priority.
func auditPeriod(rules any) any {
	var period any
	highest := 0
	list, _ := rules.([]any)
	for _, rule := range list {
		selector, _ := at(rule, "selector").(string)
		priority, _ := at(rule, "priority").(int)
		if strings.Contains(selector, `log_type="audit"`) && (period == nil || priority > highest) {
			period, highest = at(rule, "period"), priority
		}
	}
	return period
}

// makesMetrics are the metrics Tempo makes from the tenant's traces. A tenant's own block replaces the defaults.
func (s stores) makesMetrics(tenant string) []any {
	block := at(s["tempo"], "tempo", "per_tenant_overrides", tenant)
	if block == nil {
		block = at(s["tempo"], "tempo", "overrides", "defaults")
	}
	processors, _ := at(block, "metrics_generator", "processors").([]any)
	return processors
}

// lasts is a tenant's period for a signal. Tempo reads its default as a Go duration, and every other period is Prometheus's.
func (s stores) lasts(t *testing.T, tenant, signal string) time.Duration {
	t.Helper()
	text, isDefault := s.written(tenant, signal)
	if signal == "traces" && isDefault {
		period, err := time.ParseDuration(text)
		if err != nil {
			t.Errorf("Tempo does not take its default period: %v", err)
		}
		return period
	}
	return duration(t, text)
}

var durationPart = regexp.MustCompile(`^(\d+)(ms|[ywdhms])`)

// duration reads a Prometheus duration.
func duration(t *testing.T, text string) time.Duration {
	t.Helper()
	units := map[string]time.Duration{
		"y": 365 * 24 * time.Hour, "w": 7 * 24 * time.Hour, "d": 24 * time.Hour, "h": time.Hour, "m": time.Minute, "s": time.Second, "ms": time.Millisecond,
	}
	var total time.Duration
	for rest := text; rest != "" || text == ""; {
		part := durationPart.FindStringSubmatch(rest)
		if part == nil {
			t.Errorf("%q is no Prometheus duration", text)
			return 0
		}
		n, err := strconv.Atoi(part[1])
		if err != nil {
			t.Fatal(err)
		}
		total += time.Duration(n) * units[part[2]]
		rest = rest[len(part[0]):]
	}
	return total
}

// keep holds what every tenant keeps: today's periods, but for those of changed. Its key "clusters" is every tenant but the hosts.
func (s stores) keep(t *testing.T, clusters []string, changed map[string]kept) {
	t.Helper()
	for _, tenant := range append([]string{"hosts", partner}, clusters...) {
		want := today(tenant)
		if tenant != "hosts" {
			maps.Copy(want, changed["clusters"])
		}
		maps.Copy(want, changed[tenant])
		for _, signal := range slices.Sorted(maps.Keys(want)) {
			if got := s.lasts(t, tenant, signal); got != duration(t, want[signal]) {
				t.Errorf("the %s of %s are kept %v days, want %s", signal, tenant, got.Hours()/24, want[signal])
			}
		}
	}
}

// retains writes periods by hand: into autark8s.yaml for "clusters" and "hosts", else into the topology file of the cluster.
func (p ingestProject) retains(t *testing.T, whom string, periods map[string]any) {
	t.Helper()
	file, path := "autark8s.yaml", []string{"observability", "retention", whom}
	if whom != "clusters" && whom != "hosts" {
		file, path = topology(whom), []string{"telemetry", "retention"}
	}
	p.edit(t, file, func(content map[string]any) {
		for _, key := range path {
			inner, ok := content[key].(map[string]any)
			if !ok {
				inner = map[string]any{}
				content[key] = inner
			}
			content = inner
		}
		clear(content)
		maps.Copy(content, periods)
	})
}

// syncs brings the files in line from the cluster, without a question.
func (p ingestProject) syncs(t *testing.T, cluster string) string {
	t.Helper()
	return p.must(t, "cluster", "sync", cluster, "--files-only")
}

// inForce are the stores of mon, the cluster that runs LGTM.
func (p ingestProject) inForce(t *testing.T) stores {
	t.Helper()
	return storesOf(t, p.path("kubernetes"), "mon")
}

func newRetentionProject(t *testing.T, clusters ...string) ingestProject {
	t.Helper()
	if _, err := exec.LookPath("flux-operator"); err != nil {
		t.Skip("flux-operator is not installed")
	}
	return newTenantsProject(t, clusters)
}

// Scenario 1: a project that states nothing keeps today's periods.
func TestRetentionAcceptanceNothingStated(t *testing.T) {
	t.Parallel()
	// The platform names no cluster, so one called ci is like any other.
	clusters := []string{"mon", "ci"}
	p := newRetentionProject(t, clusters...)
	t.Run("before the first sync", func(t *testing.T) {
		platform := t.TempDir()
		writeFile(t, filepath.Join(platform, "new/apps/lgtm/kustomization.yaml"),
			"apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: [../../../autark8s/apps/lgtm]\n")
		storesOf(t, platform, "new").keep(t, clusters, nil)
	})
	t.Run("after a sync", func(t *testing.T) {
		p.syncs(t, "mon")
		p.inForce(t).keep(t, clusters, nil)
	})
	t.Run("the fixture, whose cluster ci states its 14 days", func(t *testing.T) {
		storesOf(t, "../../../fixture-projects/forgejo/kubernetes", "observability").
			keep(t, []string{"ci", "observability", "production"}, map[string]kept{"ci": {"metrics": "14d", "logs": "14d"}})
	})
}

// Scenario 2: a stated period is in force for whom it is stated.
func TestRetentionAcceptanceAStatedPeriod(t *testing.T) {
	t.Parallel()
	clusters := []string{"mon", "prod", "dev"}
	project := newRetentionProject(t, clusters...)
	metricsFor60 := map[string]any{"metrics": "60d"}

	t.Run("metrics for the clusters", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.retains(t, "clusters", metricsFor60)
		p.syncs(t, "dev")
		p.inForce(t).keep(t, clusters, map[string]kept{"clusters": {"metrics": "60d"}})
		p.passesCheck(t)
	})
	t.Run("logs for the hosts", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.retains(t, "hosts", map[string]any{"logs": "90d"})
		p.syncs(t, "mon")
		p.inForce(t).keep(t, clusters, map[string]kept{"hosts": {"logs": "90d"}})
	})
	t.Run("traces and logs for a cluster, beside the project's metrics", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		metrics := p.inForce(t).makesMetrics("dev")
		if len(metrics) == 0 {
			t.Fatal("Tempo makes no metrics from traces today")
		}
		p.retains(t, "clusters", metricsFor60)
		p.retains(t, "dev", map[string]any{"traces": "3d", "logs": "7d"})
		p.syncs(t, "dev")
		s := p.inForce(t)
		s.keep(t, clusters, map[string]kept{"clusters": {"metrics": "60d"}, "dev": {"traces": "3d", "logs": "7d"}})
		if got := s.makesMetrics("dev"); !slices.Equal(got, metrics) {
			t.Errorf("Tempo makes %v from the traces of dev, want %v", got, metrics)
		}
	})
	t.Run("a signal the cluster does not send", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.edit(t, topology("dev"), func(c map[string]any) { c["telemetry"] = map[string]any{"signals": []any{"metrics"}} })
		p.retains(t, "dev", map[string]any{"traces": "3d"})
		p.syncs(t, "dev")
		p.inForce(t).keep(t, clusters, map[string]kept{"dev": {"traces": "3d"}})
		p.passesCheck(t)
	})
	t.Run("retention and no signals", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.statesNoSignals(t, "dev")
		p.retains(t, "dev", map[string]any{"traces": "3d"})
		want := map[string]kept{"dev": {"traces": "3d"}}
		p.syncs(t, "dev")
		p.runs(t, "dev", noAlloy)
		p.inForce(t).keep(t, clusters, want)
		for _, change := range []string{"add", "remove"} {
			p.must(t, "cluster", "signal", change, "dev", "metrics", "--apply")
			if got := at(readYAML(t, p.path(topology("dev"))), "telemetry", "retention", "traces"); got != "3d" {
				t.Errorf("after cluster signal %s, dev states %v for traces, want 3d", change, got)
			}
			p.inForce(t).keep(t, clusters, want)
		}
	})
	t.Run("a period in hours stays in hours", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.retains(t, "dev", map[string]any{"logs": "48h"})
		p.syncs(t, "dev")
		s := p.inForce(t)
		s.keep(t, clusters, map[string]kept{"dev": {"logs": "2d"}})
		if got, _ := s.written("dev", "logs"); got != "48h" {
			t.Errorf("Loki gets %q for dev, want 48h as it was written", got)
		}
	})
	t.Run("weeks of traces for the clusters", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.retains(t, "clusters", map[string]any{"traces": "4w"})
		p.syncs(t, "dev")
		s := p.inForce(t)
		s.keep(t, clusters, map[string]kept{"clusters": {"traces": "4w"}})
		if got, isDefault := s.written(partner, "traces"); got != "672h" || !isDefault {
			t.Errorf("Tempo's default is %q, want 672h", got)
		}
	})
	t.Run("a change without a sync", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.retains(t, "clusters", metricsFor60)
		p.syncs(t, "mon")
		p.passesCheck(t)
		p.retains(t, "clusters", map[string]any{"metrics": "61d"})
		p.isBehind(t, regexp.QuoteMeta(derivedOfMon))
	})
}

// Scenario 3: audit has its own period.
func TestRetentionAcceptanceAudit(t *testing.T) {
	t.Parallel()
	clusters := []string{"mon", "prod", "dev"}
	project := newRetentionProject(t, clusters...)
	t.Run("a shorter period for logs", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		for _, whom := range []string{"clusters", "hosts", "dev"} {
			p.retains(t, whom, map[string]any{"logs": "7d"})
		}
		p.syncs(t, "mon")
		p.inForce(t).keep(t, clusters, map[string]kept{"clusters": {"logs": "7d"}, "hosts": {"logs": "7d"}})
	})
	t.Run("a period for audit", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.retains(t, "clusters", map[string]any{"audit": "90d"})
		p.retains(t, "prod", map[string]any{"audit": "2y"})
		p.syncs(t, "mon")
		p.inForce(t).keep(t, clusters, map[string]kept{"clusters": {"audit": "90d"}, "prod": {"audit": "2y"}})
	})
}

// refuses holds that the output names the file, and that one line of it has every part of the key.
func refuses(t *testing.T, out, file string, key ...string) {
	t.Helper()
	names(t, out, regexp.QuoteMeta(file))
	if !slices.ContainsFunc(strings.Split(out, "\n"), func(line string) bool {
		return !slices.ContainsFunc(key, func(part string) bool { return !regexp.MustCompile(`\b` + part + `\b`).MatchString(line) })
	}) {
		t.Errorf("no line names the key %s of %s in:\n%s", strings.Join(key, "."), file, out)
	}
}

// Scenario 4: a period that can't be is refused.
func TestRetentionAcceptanceRefusals(t *testing.T) {
	t.Parallel()
	project := newRetentionProject(t, "mon", "dev")
	for name, c := range map[string]struct {
		whom, signal string
		period       any
	}{
		"zero":                         {"clusters", "logs", 0},
		"zero for a cluster":           {"dev", "logs", 0},
		"half a day":                   {"clusters", "traces", "12h"},
		"half a day for the hosts":     {"hosts", "metrics", "12h"},
		"half a day for a cluster":     {"dev", "audit", "12h"},
		"no duration":                  {"clusters", "metrics", "1.5d"},
		"no duration for a cluster":    {"dev", "metrics", "1.5d"},
		"an unknown signal":            {"clusters", "profiles", "30d"},
		"an unknown one for a cluster": {"dev", "profiles", "30d"},
		"traces for the hosts":         {"hosts", "traces", "30d"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := project.copied(t)
			p.retains(t, c.whom, map[string]any{c.signal: c.period})
			file, key := "autark8s.yaml", []string{"retention", c.whom, c.signal}
			if c.whom == "dev" {
				file, key = topology("dev"), []string{"retention", c.signal}
			}
			out, err := p.check()
			if err == nil {
				t.Error("autark8s check accepts it")
			}
			refuses(t, out, file, key...)
			p.unchanged(t, func() {
				out, err := p.says(t, noTerminal(), "cluster", "sync", "dev", "--files-only")
				if err == nil {
					t.Error("the sync accepts it")
				}
				refuses(t, out, file, key...)
			})
		})
	}
}

// usualOutput is where a sync starts to say what it says today.
var usualOutput = regexp.MustCompile(`(?m)^(would |created |changed |removed |dns: |make these |\S+'s files match)`)

// informs holds that info lines come first, one of which names each of the tenants with the signal and both periods in days,
// and that none names a tenant of others.
func informs(t *testing.T, out, signal string, from, to int, tenants []string, others ...string) {
	t.Helper()
	info := out
	if usual := usualOutput.FindStringIndex(out); usual != nil {
		info = out[:usual[0]]
	}
	days := func(n int) string { return fmt.Sprintf(`\b(%dd|%dh|%d days)\b`, n, n*24, n) }
	about := func(tenant string) bool {
		line := regexp.MustCompile(`(?m)^.*\b` + tenant + `\b.*$`)
		change := regexp.MustCompile(`\b` + signal + `\b.*` + days(from) + `.*` + days(to))
		return slices.ContainsFunc(line.FindAllString(info, -1), change.MatchString)
	}
	names(t, info, `(?i)\bdelete`)
	for _, tenant := range tenants {
		if !about(tenant) {
			t.Errorf("no info line before the usual output says that the %s of %s go from %d to %d days:\n%s", signal, tenant, from, to, out)
		}
	}
	for _, other := range others {
		if regexp.MustCompile(`\b` + other + `\b`).MatchString(info) {
			t.Errorf("an info line names %s, whose period stays:\n%s", other, info)
		}
	}
}

// Scenario 5: a period that becomes shorter gets an info line, and stops nothing.
func TestRetentionAcceptanceAShorterPeriod(t *testing.T) {
	t.Parallel()
	const asks = "make these changes to prod? [y/N]"
	clusters := []string{"mon", "prod", "dev"}
	project := newRetentionProject(t, clusters...)
	project.retains(t, "dev", map[string]any{"logs": "60d"})
	project.syncs(t, "mon")
	dev := kept{"logs": "60d"}
	project.inForce(t).keep(t, clusters, map[string]kept{"dev": dev})

	t.Run("for a cluster, without a prompt", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.retains(t, "prod", map[string]any{"logs": "7d"})
		informs(t, p.syncs(t, "prod"), "logs", 30, 7, []string{"prod"}, "dev")
		p.inForce(t).keep(t, clusters, map[string]kept{"dev": dev, "prod": {"logs": "7d"}})
	})
	t.Run("for a cluster, at a terminal", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.retains(t, "prod", map[string]any{"logs": "7d"})
		all, before := p.agree(t, asks, "cluster", "sync", "prod")
		_, below, _ := strings.Cut(before, "\nprod: ")
		informs(t, below, "logs", 30, 7, []string{"prod"}, "dev")
		if n := strings.Count(all, "[y/N]"); n != 1 {
			t.Errorf("the sync asks %d questions, want its own alone:\n%s", n, all)
		}
		p.inForce(t).keep(t, clusters, map[string]kept{"dev": dev, "prod": {"logs": "7d"}})
	})
	t.Run("for the project", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.retains(t, "clusters", map[string]any{"logs": "7d"})
		informs(t, p.syncs(t, "prod"), "logs", 30, 7, []string{"mon", "prod"}, "dev")
		p.inForce(t).keep(t, clusters, map[string]kept{"clusters": {"logs": "7d"}, "dev": dev})
	})
	t.Run("of a cluster that is gone", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.retains(t, "prod", map[string]any{"logs": "90d"})
		p.syncs(t, "prod")
		p.inForce(t).keep(t, clusters, map[string]kept{"dev": dev, "prod": {"logs": "90d"}})
		p.removes(t, "prod")
		informs(t, p.syncs(t, "mon"), "logs", 90, 30, []string{"prod"}, "dev")
		p.inForce(t).keep(t, clusters, map[string]kept{"dev": dev})
	})
	for name, c := range map[string]struct{ from, to string }{
		"a longer period":              {"", "90d"},
		"the same one in another unit": {"2d", "48h"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := project.copied(t)
			if c.from != "" {
				p.retains(t, "prod", map[string]any{"logs": c.from})
				p.syncs(t, "prod")
			}
			p.retains(t, "prod", map[string]any{"logs": c.to})
			if out := p.syncs(t, "prod"); regexp.MustCompile(`(?i)\bdelete`).MatchString(out) {
				t.Errorf("the sync speaks of deleting:\n%s", out)
			}
			p.inForce(t).keep(t, clusters, map[string]kept{"dev": dev, "prod": {"logs": c.to}})
		})
	}
}

// Scenario 6: LGTM on a cluster that is not the ingest keeps its periods.
func TestRetentionAcceptanceLGTMThatIsNotTheIngest(t *testing.T) {
	t.Parallel()
	clusters := []string{"mon", "prod", "dev"}
	project := newRetentionProject(t, clusters...)
	project.retains(t, "prod", map[string]any{"logs": "90d"})
	project.syncs(t, "mon")
	for name, ingest := range map[string][]string{
		"the ingest is another cluster": {"--cluster", "prod"},
		"the ingest is outside":         {"--url", ingestOutside},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := project.copied(t)
			p.must(t, append([]string{"observability", "set", "--apply"}, ingest...)...)
			p.inForce(t).keep(t, clusters, map[string]kept{"prod": {"logs": "90d"}})
			p.retains(t, "prod", map[string]any{"logs": "60d"})
			p.syncs(t, "dev")
			p.inForce(t).keep(t, clusters, map[string]kept{"prod": {"logs": "60d"}})
		})
	}
}

// patched adds a patch of my own to the LGTM of mon: a merge patch of the release's values, or a JSON patch.
func (p ingestProject) patched(t *testing.T, file, release string, patch any) {
	t.Helper()
	entry := map[string]any{"path": file, "target": map[string]any{"kind": "HelmRelease", "name": release}}
	if values, isMerge := patch.(map[string]any); isMerge {
		patch = map[string]any{
			"apiVersion": "helm.toolkit.fluxcd.io/v2", "kind": "HelmRelease",
			"metadata": map[string]any{"name": release, "namespace": "lgtm"}, "spec": map[string]any{"values": values},
		}
	}
	writeFile(t, p.path(lgtmOfMon+file), toYAML(t, patch))
	p.edit(t, lgtmOfMon+"kustomization.yaml", func(k map[string]any) {
		list, _ := k["patches"].([]any)
		k["patches"] = append(list, entry)
	})
}

// Scenario 7: a person's own patch wins, and one that a stated period would switch off is named.
func TestRetentionAcceptanceAPatchOfMyOwn(t *testing.T) {
	t.Parallel()
	type values = map[string]any
	clusters := []string{"mon", "prod"}
	project := newRetentionProject(t, clusters...)
	keepsMine := func(t *testing.T, p ingestProject, do func()) {
		t.Helper()
		_, before := p.filesOfMon(t)
		do()
		if _, after := p.filesOfMon(t); !maps.Equal(before, after) {
			t.Error("a file of mine in the folder of LGTM is not as I wrote it")
		}
	}
	mimirOf := values{"compactor_blocks_retention_period": "90d"}
	lokiOf := values{"retention_period": "90d"}

	for name, c := range map[string]struct {
		mimir, loki any
	}{
		"a tenant's period, by a merge patch": {
			values{"runtimeConfig": values{"overrides": values{"prod": mimirOf}}},
			values{"loki": values{"runtimeConfig": values{"overrides": values{"prod": lokiOf}}}},
		},
		"a tenant's period, by a JSON patch": {
			[]any{values{"op": "add", "path": "/spec/values/runtimeConfig/overrides/prod", "value": mimirOf}},
			[]any{values{"op": "add", "path": "/spec/values/loki/runtimeConfig/overrides/prod", "value": lokiOf}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := project.copied(t)
			p.patched(t, "mimir-of-mine.yaml", "mimir", c.mimir)
			p.patched(t, "loki-of-mine.yaml", "loki", c.loki)
			p.retains(t, "prod", values{"metrics": "14d", "logs": "14d"})
			keepsMine(t, p, func() { p.syncs(t, "prod") })
			p.inForce(t).keep(t, clusters, map[string]kept{"prod": {"metrics": "90d", "logs": "90d"}})
		})
	}
	t.Run("the stores' default periods", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.patched(t, "mimir-of-mine.yaml", "mimir", values{"mimir": values{"structuredConfig": values{"limits": mimirOf}}})
		p.patched(t, "loki-of-mine.yaml", "loki", values{"loki": values{"limits_config": lokiOf}})
		p.patched(t, "tempo-of-mine.yaml", "tempo", values{"tempo": values{"retention": "2160h"}})
		p.retains(t, "clusters", values{"metrics": "60d", "logs": "60d", "traces": "60d"})
		keepsMine(t, p, func() { p.syncs(t, "mon") })
		p.inForce(t).keep(t, clusters, map[string]kept{"clusters": {"metrics": "90d", "logs": "90d", "traces": "90d"}})
		p.passesCheck(t)
	})

	const auditOfMine = "audit-of-mine.yaml"
	withAuditRules := func(t *testing.T) ingestProject {
		p := project.copied(t)
		p.patched(t, auditOfMine, "loki", values{"loki": values{"limits_config": values{"retention_stream": []any{
			values{"selector": `{log_type="audit"}`, "priority": 1, "period": "3y"},
			values{"selector": `{namespace="shop"}`, "priority": 1, "period": "60d"},
		}}}})
		p.syncs(t, "mon")
		return p
	}
	t.Run("Loki's audit rules, and another audit period for a cluster", func(t *testing.T) {
		p := withAuditRules(t)
		p.retains(t, "prod", values{"audit": "2y"})
		p.unchanged(t, func() {
			out, err := p.says(t, noTerminal(), "cluster", "sync", "prod", "--files-only")
			if err == nil {
				t.Errorf("the sync goes through:\n%s", out)
			}
			names(t, out, regexp.QuoteMeta(auditOfMine), `\bprod\b`, `(?i)\brules?\b`)
		})
	})
	t.Run("Loki's audit rules, and the clusters' audit period for a cluster", func(t *testing.T) {
		p := withAuditRules(t)
		p.retains(t, "clusters", values{"audit": "2y"})
		p.retains(t, "prod", values{"audit": "2y"})
		p.retains(t, "hosts", values{"audit": "2y"})
		keepsMine(t, p, func() { p.syncs(t, "prod") })
		s := p.inForce(t)
		s.keep(t, clusters, map[string]kept{"clusters": {"audit": "3y"}, "hosts": {"audit": "3y"}})
		if at(s["loki"], "loki", "runtimeConfig", "overrides", "prod", "retention_stream") != nil {
			t.Error("prod has rules of its own, so my rules do not hold for it")
		}
	})
	t.Run("Tempo's defaults, and a period for a cluster's traces", func(t *testing.T) {
		const file = "tempo-of-mine.yaml"
		p := project.copied(t)
		p.patched(t, file, "tempo", values{"tempo": values{"overrides": values{"defaults": values{"ingestion": values{"rate_limit_bytes": 30000000}}}}})
		p.retains(t, "prod", values{"traces": "3d"})
		keepsMine(t, p, func() {
			out := p.syncs(t, "prod")
			line := regexp.MustCompile(`(?m)^.*` + regexp.QuoteMeta(file) + `.*$`).FindString(out)
			if !regexp.MustCompile(`\bprod\b`).MatchString(line) {
				t.Errorf("the sync does not say that %s does not reach prod:\n%s", file, out)
			}
		})
		p.inForce(t).keep(t, clusters, map[string]kept{"prod": {"traces": "3d"}})
	})
}
