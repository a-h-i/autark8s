// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	storePeriods    = "kubernetes/observability/apps/lgtm/generated/retention-patch.yaml"
	lokiPatch       = "kubernetes/observability/apps/lgtm/mine.yaml"
	noEffectYet     = "no cluster of this project runs LGTM: these periods have no effect yet\n"
	platformPeriods = "metrics 30 days (platform), logs 30 days (platform), audit 365 days (platform), traces 14 days (platform)\n"
)

// retentionProject runs `observability retention` on its files.
type retentionProject struct{ root string }

// newRetentionProject has the clusters ci, which states 14d for metrics and logs, observability, which runs LGTM, and production.
func newRetentionProject(t *testing.T) retentionProject {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(filepath.Join("..", "..", "..", "fixture-projects", "forgejo"))); err != nil {
		t.Fatal(err)
	}
	return retentionProject{root}
}

func (p retentionProject) run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return run(t, append([]string{"observability", "retention", "--project", p.root}, args...)...)
}

// says runs the command, which has to print each text.
func (p retentionProject) says(t *testing.T, args []string, texts ...string) string {
	t.Helper()
	out, err := p.run(t, args...)
	if err != nil {
		t.Fatalf("%q: %v\n%s", args, err, out)
	}
	for _, text := range texts {
		if !strings.Contains(out, text) {
			t.Errorf("%q does not say %q:\n%s", args, text, out)
		}
	}
	return out
}

func (p retentionProject) text(t *testing.T, file string) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(p.root, file))
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// refuses runs the command, which has to fail with the text and to leave the settings and the stores' periods.
func (p retentionProject) refuses(t *testing.T, text string, args ...string) {
	t.Helper()
	files := []string{"autark8s.yaml", "topology/clusters/ci.yaml", storePeriods}
	var before []string
	for _, file := range files {
		before = append(before, p.text(t, file))
	}
	if out, err := p.run(t, args...); err == nil || !strings.Contains(err.Error(), text) {
		t.Errorf("%q: refused with %v, want %q\n%s", args, err, text, out)
	}
	for i, file := range files {
		if p.text(t, file) != before[i] {
			t.Errorf("%q changed %s", args, file)
		}
	}
}

func TestTheRetentionListHasARowForEveryTenant(t *testing.T) {
	p := newRetentionProject(t)
	p.says(t, []string{"set", "clusters", "metrics=60d", "--apply"})
	p.says(t, []string{"set", "hosts", "logs=2y", "--apply"})
	const all = "clusters: metrics 60 days (project), logs 30 days (platform), audit 365 days (platform), traces 14 days (platform)\n"
	const want = all +
		"hosts: metrics 365 days (platform), logs 730 days (project), audit 365 days (platform)\n" +
		"ci: metrics 14 days (cluster), logs 14 days (cluster), audit 365 days (platform), traces 14 days (platform)\n" +
		"observability: metrics 60 days (project), logs 30 days (platform), audit 365 days (platform), traces 14 days (platform)\n" +
		"production: metrics 60 days (project), logs 30 days (platform), audit 365 days (platform), traces 14 days (platform)\n"
	if out := p.says(t, []string{"list"}); out != want {
		t.Errorf("the list is\n%s\nwant\n%s", out, want)
	}
	if out := p.says(t, []string{"list", "clusters"}); out != all {
		t.Errorf("the list of clusters is %q, want %q", out, all)
	}
}

func TestTheRetentionListShowsWhatTheProjectStatesBesideAPersonsPatch(t *testing.T) {
	p := newRetentionProject(t)
	p.patchesLoki(t, "values: { loki: { limits_config: { retention_period: 90d } } }")
	p.says(t, []string{"list", "production"}, "production: "+platformPeriods)
	p.says(t, []string{"list", "--help"}, "A patch of your own of Mimir, Loki or Tempo that sets a period wins over that, and is not shown.")
}

// patchesLoki gives the project a person's own patch of Loki's release with the spec.
func (p retentionProject) patchesLoki(t *testing.T, spec string) {
	t.Helper()
	file := filepath.Join(p.root, filepath.Dir(lokiPatch), "kustomization.yaml")
	writeFile(t, filepath.Join(p.root, lokiPatch), "apiVersion: helm.toolkit.fluxcd.io/v2\nkind: HelmRelease\nmetadata: { name: loki, namespace: lgtm }\nspec: { "+spec+" }\n")
	text := p.text(t, filepath.Join(filepath.Dir(lokiPatch), "kustomization.yaml"))
	if strings.Contains(text, "\npatches:") {
		text = strings.Replace(text, "\npatches:", "\npatches:\n  - path: mine.yaml", 1)
	} else {
		text += "patches:\n  - path: mine.yaml\n"
	}
	writeFile(t, file, text)
}

func TestAPeriodBesideAPersonsPatchIsRefusedBeforeItIsStated(t *testing.T) {
	p := newRetentionProject(t)
	p.patchesLoki(t, "valuesFrom: null")
	p.refuses(t, lokiPatch+" takes the ConfigMap loki-retention out", "set", "clusters", "logs=60d", "--apply")
}

func TestRetentionWhereNoClusterRunsLGTM(t *testing.T) {
	p := retentionProject{componentProject(t)}
	p.says(t, []string{"set", "ci", "logs=7d", "--apply"}, noEffectYet[:strings.Index(noEffectYet, ":")])
	out := p.says(t, []string{"list"}, "ci: metrics 30 days (platform), logs 7 days (cluster), ", noEffectYet)
	if n := strings.Count(out, "\n"); n != 4 {
		t.Errorf("the list has %d lines, want one for the clusters, the hosts, ci and LGTM:\n%s", n, out)
	}
	p.says(t, []string{"unset", "ci", "logs", "--apply"}, noEffectYet[:strings.Index(noEffectYet, ":")])
	p.says(t, []string{"list", "ci"}, "ci: "+platformPeriods)
}

func TestAPeriodThatIsStatedAlreadyOrNotStatedIsNamedAndLeft(t *testing.T) {
	p := newRetentionProject(t)
	before := p.text(t, "topology/clusters/ci.yaml")
	p.says(t, []string{"set", "ci", "logs=14d", "--apply"}, "ci: states this period for logs already\n", "nothing changed\n")
	p.says(t, []string{"unset", "ci", "traces", "--apply"}, "ci: states no period for traces\n", "nothing changed\n")
	p.says(t, []string{"unset", "hosts", "traces", "--apply"}, "hosts: states no period for traces\n", "nothing changed\n")
	if p.text(t, "topology/clusters/ci.yaml") != before {
		t.Error("the cluster's file changed")
	}
	p.says(t, []string{"set", "ci", "logs=14d", "metrics=7d", "--apply"},
		"ci: states this period for logs already\n", "ci: states metrics=14d logs=14d, and would state metrics=7d logs=14d\n")
	p.says(t, []string{"list", "ci"}, "ci: metrics 7 days (cluster), logs 14 days (cluster), ")
}

func TestAStatedPeriodThatTheStoresDoNotHaveIsWrittenByTheSameSet(t *testing.T) {
	p := newRetentionProject(t)
	behind := p.text(t, storePeriods)
	p.says(t, []string{"set", "production", "logs=7d", "--apply"}, "retention: logs of production: from 30 days to 7 days\n")
	inLine := p.text(t, storePeriods)
	writeFile(t, filepath.Join(p.root, storePeriods), behind)
	p.says(t, []string{"set", "production", "logs=7d", "--apply"},
		"retention: logs of production: from 30 days to 7 days\n", "production: states this period for logs already\n", "changed "+storePeriods+"\n")
	if p.text(t, storePeriods) != inLine || behind == inLine {
		t.Error("the stores' periods do not follow the setting")
	}
}

func TestATracePeriodInMillisecondsIsNamedWhenItBecomesShorter(t *testing.T) {
	p := newRetentionProject(t)
	p.says(t, []string{"set", "clusters", "traces=30d1ms", "--apply"})
	p.says(t, []string{"set", "clusters", "traces=7d"}, "retention: traces of production: from 720h0m0.001s to 7 days\n", dryRunMessage)
}

func TestAnArgumentThatIsNoPeriodIsRefused(t *testing.T) {
	p := newRetentionProject(t)
	p.refuses(t, "logs is no period: give <signal>=<period>", "set", "ci", "logs", "--apply")
	p.refuses(t, "logs has two periods", "set", "ci", "logs=7d", "logs=8d", "--apply")
	p.refuses(t, "a period is a Prometheus duration of 24h or more", "set", "ci", "logs=", "--apply")
}
