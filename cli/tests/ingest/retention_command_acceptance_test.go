// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The acceptance tests of `autark8s observability retention`, as the maintainer approved its scenarios.
// They read the periods in force, what the project states and what the commands say.
// Whoever builds the iteration does not change this file.

// retention runs `autark8s observability retention` with args. It stops the test where there is no such command.
func (p ingestProject) retention(t *testing.T, in io.Reader, args ...string) (string, error) {
	t.Helper()
	out, err := p.says(t, in, append([]string{"observability", "retention"}, args...)...)
	// A command without the one named after it prints its help, and no error.
	if regexp.MustCompile(`unknown command|unknown flag|Available Commands:`).MatchString(out) {
		t.Fatalf("autark8s has no command `observability retention %s`: %s", strings.Join(args, " "), out)
	}
	return out, err
}

func (p ingestProject) mustRetention(t *testing.T, args ...string) string {
	t.Helper()
	out, err := p.retention(t, noTerminal(), args...)
	if err != nil {
		t.Fatalf("autark8s observability retention %s: %s", strings.Join(args, " "), out)
	}
	return out
}

// refusesRetention holds that the command is refused, that it names what the patterns say, and that no file changes.
func (p ingestProject) refusesRetention(t *testing.T, args []string, patterns ...string) {
	t.Helper()
	p.unchanged(t, func() {
		out, err := p.retention(t, noTerminal(), append(slices.Clone(args), "--apply")...)
		if err == nil {
			t.Errorf("autark8s observability retention %s is not refused:\n%s", strings.Join(args, " "), out)
		}
		names(t, out, patterns...)
	})
}

// settingOf is the file that states the periods of the scope, and where in it.
func settingOf(scope string) (file string, path []string) {
	if scope == "clusters" || scope == "hosts" {
		return "autark8s.yaml", []string{"observability", "retention", scope}
	}
	return topology(scope), []string{"telemetry", "retention"}
}

// statesPeriods holds the periods the project's files state for the scope, each as it is written.
func (p ingestProject) statesPeriods(t *testing.T, scope string, want kept) {
	t.Helper()
	file, path := settingOf(scope)
	stated, _ := at(readYAML(t, p.path(file)), path...).(map[string]any)
	got := kept{}
	for signal, period := range stated {
		got[signal] = fmt.Sprint(period)
	}
	if !maps.Equal(got, want) {
		t.Errorf("%s states the periods %v for %s, want %v", file, got, scope, want)
	}
}

func (p ingestProject) changesItsSetting(t *testing.T, scope string, do func()) {
	t.Helper()
	file, _ := settingOf(scope)
	p.onlyChanges(t, do, file)
}

// Scenario 1: a period is in force for whom I set it.
func TestRetentionCommandAcceptanceAPeriodIsInForce(t *testing.T) {
	t.Parallel()
	clusters := []string{"mon", "prod", "dev"}
	project := newRetentionProject(t, clusters...)
	for name, c := range map[string]struct {
		scope   string
		pairs   []string
		periods kept
	}{
		"the clusters": {"clusters", []string{"metrics=60d", "traces=4w"}, kept{"metrics": "60d", "traces": "4w"}},
		"the hosts":    {"hosts", []string{"logs=2y"}, kept{"logs": "2y"}},
		"one cluster":  {"dev", []string{"logs=48h"}, kept{"logs": "48h"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := project.copied(t)
			const comment = "# Ask ada before you change this project."
			writeFile(t, p.path("autark8s.yaml"), comment+"\n"+p.text(t, "autark8s.yaml"))
			lines := strings.Split(strings.TrimSpace(p.text(t, "autark8s.yaml")), "\n")
			beside := p.besideTelemetry(t, "dev")

			p.changesItsSetting(t, c.scope, func() {
				p.mustRetention(t, append(append([]string{"set", c.scope}, c.pairs...), "--apply")...)
			})
			p.statesPeriods(t, c.scope, c.periods)
			p.syncs(t, "mon")
			p.inForce(t).keep(t, clusters, map[string]kept{c.scope: c.periods})
			p.passesCheck(t)

			left := strings.Split(p.text(t, "autark8s.yaml"), "\n")
			for _, line := range lines {
				i := slices.Index(left, line)
				if i < 0 {
					t.Fatalf("autark8s.yaml lost the line %q, or has it elsewhere:\n%s", line, p.text(t, "autark8s.yaml"))
				}
				left = left[i+1:]
			}
			if after := p.besideTelemetry(t, "dev"); toYAML(t, after) != toYAML(t, beside) {
				t.Error("the topology file of dev states something else beside its telemetry")
			}
			p.lists(t, "dev", "metrics", "logs", "audit")
		})
	}
	t.Run("one signal after another", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.mustRetention(t, "set", "dev", "logs=60d", "traces=30d", "--apply")
		p.mustRetention(t, "set", "dev", "logs=90d", "--apply")
		p.statesPeriods(t, "dev", kept{"logs": "90d", "traces": "30d"})
		p.syncs(t, "mon")
		p.inForce(t).keep(t, clusters, map[string]kept{"dev": {"logs": "90d", "traces": "30d"}})
	})
	t.Run("the period the cluster has anyway", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.mustRetention(t, "set", "prod", "logs=30d", "--apply")
		p.statesPeriods(t, "prod", kept{"logs": "30d"})
		p.mustRetention(t, "set", "clusters", "logs=60d", "--apply")
		p.syncs(t, "mon")
		p.inForce(t).keep(t, clusters, map[string]kept{"clusters": {"logs": "60d"}, "prod": {"logs": "30d"}})
	})
	t.Run("an LGTM that is not the ingest", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.must(t, "observability", "set", "--cluster", "prod", "--apply")
		out := p.mustRetention(t, "set", "dev", "logs=60d", "--apply")
		names(t, out, "autark8s cluster sync prod")
		p.syncs(t, "prod")
		p.inForce(t).keep(t, clusters, map[string]kept{"dev": {"logs": "60d"}})
	})
}

// Scenario 2: a period I take out falls back to the next one.
func TestRetentionCommandAcceptanceUnsetFallsBack(t *testing.T) {
	t.Parallel()
	clusters := []string{"mon", "prod", "dev"}
	p := newRetentionProject(t, clusters...)
	p.retains(t, "clusters", map[string]any{"logs": "60d"})
	p.retains(t, "hosts", map[string]any{"logs": "2y"})
	p.retains(t, "prod", map[string]any{"logs": "90d", "traces": "30d"})
	p.syncs(t, "mon")

	p.changesItsSetting(t, "prod", func() { p.mustRetention(t, "unset", "prod", "logs", "--apply") })
	p.statesPeriods(t, "prod", kept{"traces": "30d"})
	p.syncs(t, "mon")
	p.inForce(t).keep(t, clusters, map[string]kept{"clusters": {"logs": "60d"}, "hosts": {"logs": "2y"}, "prod": {"traces": "30d"}})

	p.changesItsSetting(t, "clusters", func() { p.mustRetention(t, "unset", "clusters", "logs", "--apply") })
	p.syncs(t, "mon")
	p.inForce(t).keep(t, clusters, map[string]kept{"hosts": {"logs": "2y"}, "prod": {"traces": "30d"}})

	p.mustRetention(t, "unset", "hosts", "logs", "--apply")
	p.mustRetention(t, "unset", "prod", "traces", "--apply")
	for _, scope := range []string{"clusters", "hosts", "prod"} {
		p.statesPeriods(t, scope, kept{})
	}
	p.syncs(t, "mon")
	p.inForce(t).keep(t, clusters, nil)
	p.passesCheck(t)
}

// Scenario 3: a period that becomes shorter gets its line, and is not refused.
func TestRetentionCommandAcceptanceAShorterPeriod(t *testing.T) {
	t.Parallel()
	clusters := []string{"mon", "prod", "dev"}
	project := newRetentionProject(t, clusters...)
	project.retains(t, "dev", map[string]any{"logs": "60d"})
	project.syncs(t, "mon")
	dev := kept{"logs": "60d"}
	for name, c := range map[string]struct {
		args          []string
		from, to      int
		tenants, kept []string
		after         map[string]kept
	}{
		"set for the clusters": {
			[]string{"set", "clusters", "logs=7d"}, 30, 7, []string{"mon", "prod"}, []string{"dev", "hosts"},
			map[string]kept{"clusters": {"logs": "7d"}, "dev": dev},
		},
		"set for one cluster": {
			[]string{"set", "prod", "logs=7d"}, 30, 7, []string{"prod"}, []string{"dev", "hosts"},
			map[string]kept{"prod": {"logs": "7d"}, "dev": dev},
		},
		"unset": {
			[]string{"unset", "dev", "logs"}, 60, 30, []string{"dev"}, []string{"prod", "hosts"}, nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Run("without a terminal", func(t *testing.T) {
				project.unchanged(t, func() {
					namesNot(t, project.mustRetention(t, c.args...), `(?i)delete`)
				})
			})
			t.Run("with --apply", func(t *testing.T) {
				t.Parallel()
				p := project.copied(t)
				out := p.mustRetention(t, append(slices.Clone(c.args), "--apply")...)
				declaration(t, out, false, "logs")
				namesNot(t, out, `(?i)delete`)
				inOrder(t, out, syncMon, `(?i)commit`, `(?i)push`)
				informs(t, p.syncs(t, "mon"), "logs", c.from, c.to, c.tenants, c.kept...)
				p.inForce(t).keep(t, clusters, c.after)
			})
			t.Run("at a terminal", func(t *testing.T) {
				t.Parallel()
				p := project.copied(t)
				all, err := p.retention(t, saysYes(), c.args...)
				if err != nil {
					t.Fatal(all)
				}
				declaration(t, all, true, "logs")
				namesNot(t, all, `(?i)delete`)
				inOrder(t, all, `\[y/N\]`, syncMon, `(?i)commit`, `(?i)push`)
				all, plan := p.agree(t, question, "cluster", "sync", "mon")
				_, before, _ := strings.Cut(plan, "\nmon: ")
				informs(t, before, "logs", c.from, c.to, c.tenants, c.kept...)
				if n := strings.Count(all, "[y/N]"); n != 1 {
					t.Errorf("the command asks %d questions, want one:\n%s", n, all)
				}
				p.inForce(t).keep(t, clusters, c.after)
			})
		})
	}
}

func TestRetentionCommandAcceptanceShorterFallback(t *testing.T) {
	t.Parallel()
	p := newRetentionProject(t, "mon", "prod")
	p.retains(t, "clusters", map[string]any{"logs": "7d"})
	p.retains(t, "prod", map[string]any{"logs": "30d"})
	p.syncs(t, "mon")
	p.changesItsSetting(t, "prod", func() {
		out := p.mustRetention(t, "unset", "prod", "logs", "--apply")
		namesNot(t, out, `(?i)delete`)
	})
	p.unchanged(t, func() {
		out := p.must(t, "cluster", "sync", "mon", "--verbose")
		wouldWrite(t, out, strings.TrimSuffix(derivedOfMon, "/"))
	})
	informs(t, p.syncs(t, "mon"), "logs", 30, 7, []string{"prod"}, "hosts")
	p.inForce(t).keep(t, []string{"mon", "prod"}, map[string]kept{"clusters": {"logs": "7d"}})
}

// Scenario 4: nothing is written without a yes.
func TestRetentionCommandAcceptanceNothingWithoutAYes(t *testing.T) {
	t.Parallel()
	project := newRetentionProject(t, "mon", "prod")
	project.retains(t, "clusters", map[string]any{"logs": "60d"})
	project.retains(t, "prod", map[string]any{"logs": "90d"})
	project.syncs(t, "mon")
	for _, c := range []struct {
		scope string
		args  []string
	}{
		{"clusters", []string{"set", "clusters", "metrics=60d"}},
		{"prod", []string{"set", "prod", "metrics=60d"}},
		{"clusters", []string{"unset", "clusters", "logs"}},
		{"prod", []string{"unset", "prod", "logs"}},
	} {
		for how, in := range map[string]func() io.Reader{"a no": saysNo, "no terminal and no --apply": noTerminal} {
			t.Run(strings.Join(c.args, " ")+", "+how, func(t *testing.T) {
				project.unchanged(t, func() {
					out, err := project.retention(t, in(), c.args...)
					if err != nil {
						t.Error(out)
					}
					file, _ := settingOf(c.scope)
					declaration(t, out, how == "a no", c.scope)
					names(t, out, regexp.QuoteMeta(file))
					namesNot(t, out, regexp.QuoteMeta(derivedOfMon))
				})
			})
		}
	}
}

// Scenario 5: what can't be is refused whole.
func TestRetentionCommandAcceptanceRefusals(t *testing.T) {
	t.Parallel()
	project := newRetentionProject(t, "mon", "dev")
	scopes := []string{`\bprdo\b`, `\bclusters\b`, `\bhosts\b`, `\bmon\b`, `\bdev\b`}
	signals := []string{`\bprofiles\b`, `\bmetrics\b`, `\blogs\b`, `\btraces\b`, `\baudit\b`}
	for name, c := range map[string]struct {
		args  []string
		names []string
	}{
		"half a day for the clusters":       {[]string{"set", "clusters", "logs=12h"}, []string{`\b12h\b`, `\b24h\b`}},
		"half a day for the hosts":          {[]string{"set", "hosts", "logs=12h"}, []string{`\b12h\b`, `\b24h\b`}},
		"half a day for a cluster":          {[]string{"set", "dev", "logs=12h"}, []string{`\b12h\b`, `\b24h\b`}},
		"no duration":                       {[]string{"set", "clusters", "logs=forever"}, []string{`\bforever\b`, `(?i)\bduration\b`}},
		"no duration for a cluster":         {[]string{"set", "dev", "logs=1.5d"}, []string{`1\.5d\b`, `(?i)\bduration\b`}},
		"one of two":                        {[]string{"set", "dev", "metrics=60d", "logs=12h"}, []string{`\blogs\b`, `\b12h\b`}},
		"traces for the hosts":              {[]string{"set", "hosts", "traces=30d"}, []string{`\bhosts\b`, `\btraces\b`}},
		"an unknown scope":                  {[]string{"set", "prdo", "logs=60d"}, scopes},
		"an unknown scope to unset":         {[]string{"unset", "prdo", "logs"}, scopes},
		"an unknown signal":                 {[]string{"set", "clusters", "profiles=60d"}, signals},
		"an unknown signal for a cluster":   {[]string{"set", "dev", "profiles=60d"}, signals},
		"an unknown signal to unset":        {[]string{"unset", "clusters", "profiles"}, signals},
		"an unknown one to unset elsewhere": {[]string{"unset", "dev", "profiles"}, signals},
	} {
		t.Run(name, func(t *testing.T) { project.refusesRetention(t, c.args, c.names...) })
	}
	t.Run("a period that a sync refuses beside a patch of mine", func(t *testing.T) {
		type values = map[string]any
		const file = "audit-of-mine.yaml"
		p := project.copied(t)
		p.patched(t, file, "loki", values{"loki": values{"limits_config": values{"retention_stream": []any{
			values{"selector": `{log_type="audit"}`, "priority": 1, "period": "3y"},
		}}}})
		p.syncs(t, "mon")
		p.refusesBeforeAsking(t, []string{"observability", "retention", "set", "dev", "audit=2y"}, regexp.QuoteMeta(file), `\bdev\b`)
		p.refusesRetention(t, []string{"set", "dev", "audit=2y"}, regexp.QuoteMeta(file), `\bdev\b`)
	})
	t.Run("a cluster named clusters", func(t *testing.T) {
		project.unchanged(t, func() {
			out, err := project.says(t, noTerminal(), ingestClusterArgs("clusters")...)
			if err == nil {
				t.Errorf("a cluster gets the name clusters:\n%s", out)
			}
			names(t, out, `"clusters" is a reserved name`)
		})
	})
}

var (
	signalName   = regexp.MustCompile(`\b(metrics|logs|traces|audit)\b`)
	listedPeriod = regexp.MustCompile(`\b(\d+) ?([ywdh])(ears?|eeks?|ays?|ours?)?\b`)
	statedBy     = regexp.MustCompile(`\b(cluster|project|platform)\b`)
)

// listedOf is what a list says of the tenant: for each signal its period in days, and who states it. The tenant's lines are the one
// that starts with its name and the indented ones below.
func listedOf(t *testing.T, out, tenant string) map[string]string {
	t.Helper()
	found := regexp.MustCompile(`(?m)^`+regexp.QuoteMeta(tenant)+`\b.*(\n[ \t]+.*)*`).FindAllString(out, -1)
	if len(found) == 0 {
		t.Fatalf("no line starts with %s:\n%s", tenant, out)
	}
	got := map[string]string{}
	for _, lines := range found {
		lines = strings.TrimPrefix(lines, tenant)
		starts := signalName.FindAllStringIndex(lines, -1)
		for i, start := range starts {
			end := len(lines)
			if i+1 < len(starts) {
				end = starts[i+1][0]
			}
			signal, says := lines[start[0]:start[1]], lines[start[1]:end]
			period := listedPeriod.FindStringSubmatch(says)
			if period == nil {
				continue
			}
			if _, twice := got[signal]; twice {
				t.Errorf("the list has two periods for the %s of %s:\n%s", signal, tenant, out)
			}
			got[signal] = inDays(t, period[1]+period[2]) + strings.Join(statedBy.FindAllString(says, -1), " and ")
		}
	}
	return got
}

func inDays(t *testing.T, period string) string {
	t.Helper()
	return fmt.Sprintf("%v days, by the ", duration(t, period).Hours()/24)
}

// Scenario 6: the list shows every tenant's periods, and who states each.
func TestRetentionCommandAcceptanceList(t *testing.T) {
	t.Parallel()
	p := newRetentionProject(t, "mon", "prod", "dev")
	p.retains(t, "clusters", map[string]any{"metrics": "60d"})
	p.retains(t, "hosts", map[string]any{"logs": "90d"})
	p.retains(t, "prod", map[string]any{"logs": "7d", "audit": "1y"})
	p.syncs(t, "mon")
	want := map[string]map[string][2]string{
		"mon":   {"metrics": {"60d", "project"}, "logs": {"30d", "platform"}, "traces": {"14d", "platform"}, "audit": {"1y", "platform"}},
		"prod":  {"metrics": {"60d", "project"}, "logs": {"7d", "cluster"}, "traces": {"14d", "platform"}, "audit": {"1y", "cluster"}},
		"dev":   {"metrics": {"60d", "project"}, "logs": {"30d", "platform"}, "traces": {"14d", "platform"}, "audit": {"1y", "platform"}},
		"hosts": {"metrics": {"1y", "platform"}, "logs": {"90d", "project"}, "audit": {"1y", "platform"}},
	}
	holds := func(t *testing.T, out, tenant string) {
		t.Helper()
		all := map[string]string{}
		for signal, w := range want[tenant] {
			all[signal] = inDays(t, w[0]) + w[1]
		}
		if got := listedOf(t, out, tenant); !maps.Equal(got, all) {
			t.Errorf("the list says of %s %v, want %v:\n%s", tenant, got, all, out)
		}
	}
	p.unchanged(t, func() {
		out := p.mustRetention(t, "list")
		for tenant := range want {
			holds(t, out, tenant)
		}
		for _, tenant := range []string{"prod", "hosts"} {
			one := p.mustRetention(t, "list", tenant)
			holds(t, one, tenant)
			for other := range want {
				if other != tenant {
					namesNot(t, one, `(?m)^`+other+`\b`)
				}
			}
		}
		if out, err := p.retention(t, noTerminal(), "list", "prdo"); err == nil {
			t.Errorf("the list takes a scope there is none of:\n%s", out)
		} else {
			names(t, out, `\bprdo\b`, `\bhosts\b`, `\bmon\b`, `\bprod\b`, `\bdev\b`)
		}
	})
}

// Scenario 7: where no cluster runs LGTM the period is stated, and the command says it has no effect yet.
func TestRetentionCommandAcceptanceNoLGTM(t *testing.T) {
	t.Parallel()
	for name, project := range map[string]func(*testing.T) ingestProject{
		"no ingest": func(t *testing.T) ingestProject { return newPasswordProject(t, "mon", "prod") },
		"an ingest outside the project": func(t *testing.T) ingestProject {
			p := newPasswordProject(t, "mon", "prod")
			p.hasIngest(t, map[string]any{"url": ingestOutside})
			return p
		},
		"LGTM does not run yet": newWaitingProject,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			start := project(t)
			for _, scope := range []string{"clusters", "prod"} {
				t.Run(scope, func(t *testing.T) {
					t.Parallel()
					p := start.copied(t)
					file, _ := settingOf(scope)
					before := projectTree(t, p.root)
					out := p.mustRetention(t, "set", scope, "logs=7d", "--apply")
					after := projectTree(t, p.root)
					names(t, out, `(?i)\bLGTM\b.*\bno effect\b|\bno effect\b.*\bLGTM\b`)
					namesNot(t, out, `(?i)\bdelete`)
					p.statesPeriods(t, scope, kept{"logs": "7d"})
					delete(before, p.path(file))
					delete(after, p.path(file))
					if !maps.Equal(before, after) {
						t.Errorf("the command changes another file than %s", file)
					}
				})
			}
		})
	}
}
