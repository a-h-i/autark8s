// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"strings"
	"testing"
)

const noEffectYet = "no cluster of this project runs LGTM: these periods have no effect yet\n"

func TestTheListHasARowForEveryTenantWithoutItsOwnPeriods(t *testing.T) {
	p := newTenantsProject(t, []string{"mon", "prod"})
	p.retains(t, "clusters", map[string]any{"metrics": "60d"})
	p.retains(t, "prod", map[string]any{"metrics": "7d"})
	const row = "clusters: metrics 60 days (project), logs 30 days (platform), audit 365 days (platform), traces 14 days (platform)\n"
	saysAll(t, p.mustRetention(t, "list"), row)
	if out := p.mustRetention(t, "list", "clusters"); out != row {
		t.Errorf("the list of clusters is %q, want %q", out, row)
	}
}

func TestTheListShowsWhatTheProjectStates(t *testing.T) {
	p := newTenantsProject(t, []string{"mon"})
	p.patched(t, "mine.yaml", "loki", map[string]any{"loki": map[string]any{"limits_config": map[string]any{"retention_period": "90d"}}})
	p.retains(t, "mon", map[string]any{"traces": "3d"})
	saysAll(t, p.mustRetention(t, "list", "mon"), "logs 30 days (platform)", "traces 3 days (cluster)")
	saysAll(t, p.must(t, "observability", "retention", "list", "--help"), "A patch of your own of Mimir, Loki or Tempo that sets a period wins over that, and is not shown.")
}

func TestTheListOfAProjectWithoutLGTM(t *testing.T) {
	p := newIngestProject(t, []string{"mon", "prod"})
	p.retains(t, "prod", map[string]any{"logs": "7d"})
	out := p.mustRetention(t, "list")
	saysAll(t, out, "prod: metrics 30 days (platform), logs 7 days (cluster), ", noEffectYet)
	if n := strings.Count(out, "\n"); n != 5 {
		t.Errorf("the list has %d lines, want one for each tenant, the clusters and LGTM:\n%s", n, out)
	}
}

func TestAPeriodThatIsStatedAlreadyOrNotStatedIsNamedAndLeft(t *testing.T) {
	p := newTenantsProject(t, []string{"mon", "prod"})
	p.mustRetention(t, "set", "prod", "logs=60d", "--apply")
	p.unchanged(t, func() {
		saysAll(t, p.mustRetention(t, "set", "prod", "logs=60d", "--apply"), "prod: states this period for logs already\n", "nothing changed\n")
		saysAll(t, p.mustRetention(t, "unset", "prod", "traces", "--apply"), "prod: states no period for traces\n", "nothing changed\n")
		saysAll(t, p.mustRetention(t, "unset", "hosts", "traces", "--apply"), "hosts: states no period for traces\n", "nothing changed\n")
	})
	out := p.mustRetention(t, "set", "prod", "logs=60d", "metrics=7d", "--apply")
	saysAll(t, out, "prod: states this period for logs already\n", "prod: states logs=60d, and would state metrics=7d logs=60d\n")
	p.statesPeriods(t, "prod", kept{"logs": "60d", "metrics": "7d"})
}

func TestAStatedPeriodThatWasNotSyncedIsWrittenByTheSameSet(t *testing.T) {
	p := newTenantsProject(t, []string{"mon", "prod"})
	p.retains(t, "prod", map[string]any{"logs": "7d"})
	out := p.mustRetention(t, "set", "prod", "logs=7d", "--apply")
	saysAll(t, out, "retention: logs of prod: from 30 days to 7 days\n", "prod: states this period for logs already\n")
	p.passesCheck(t)
}

func TestTakingTheLastPeriodOutSaysThatNoClusterRunsLGTM(t *testing.T) {
	p := newIngestProject(t, []string{"mon"})
	p.retains(t, "mon", map[string]any{"logs": "7d"})
	saysAll(t, p.mustRetention(t, "unset", "mon", "logs", "--apply"), "no cluster of this project runs LGTM")
}

func TestATracePeriodInMillisecondsIsNamedWhenItBecomesShorter(t *testing.T) {
	p := newTenantsProject(t, []string{"mon"})
	p.mustRetention(t, "set", "clusters", "traces=30d1ms", "--apply")
	saysAll(t, p.mustRetention(t, "set", "clusters", "traces=7d"), "retention: traces of mon: from 720h0m0.001s to 7 days\n")
}

func TestAnArgumentThatIsNoPeriodIsRefused(t *testing.T) {
	p := newIngestProject(t, []string{"mon"})
	p.refusesRetention(t, []string{"set", "mon", "logs"}, `logs is no period: give <signal>=<period>`)
	p.refusesRetention(t, []string{"set", "mon", "logs=7d", "logs=8d"}, `logs has two periods`)
	p.refusesRetention(t, []string{"set", "mon", "logs="}, `a period is a Prometheus duration of 24h or more`)
}
