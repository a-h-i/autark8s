// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"encoding/base64"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The acceptance tests of `autark8s observability slack`, as the maintainer approved its scenarios.
// They read what the commands say, what the ingest's cluster applies and where Alertmanager then sends.

const (
	slackAdd    = "autark8s observability slack add"
	slackRemove = "autark8s observability slack remove"
	fillsSlack  = `sops edit \S*alertmanager-slack\.sops\.yaml`
	ownOfProd   = lgtmOfMon + "alertmanager/prod.yaml"
)

func hookOf(tenant string) string { return "https://hooks.example/" + tenant }

// slack runs `autark8s observability slack` with args. It stops the test where there is no such command.
func (p ingestProject) slack(t *testing.T, in io.Reader, args ...string) (string, error) {
	t.Helper()
	out, err := p.says(t, in, append([]string{"observability", "slack"}, args...)...)
	// A command without the one named after it prints its help, and no error.
	if regexp.MustCompile(`unknown command|unknown flag|Available Commands:`).MatchString(out) {
		t.Fatalf("autark8s has no command `observability slack %s`: %s", strings.Join(args, " "), out)
	}
	return out, err
}

func (p ingestProject) mustSlack(t *testing.T, args ...string) string {
	t.Helper()
	out, err := p.slack(t, noTerminal(), args...)
	if err != nil {
		t.Fatalf("autark8s observability slack %s: %s", strings.Join(args, " "), out)
	}
	return out
}

// refusesSlack holds that the command is refused, that it names what the patterns say, and that no file changes.
func (p ingestProject) refusesSlack(t *testing.T, args []string, patterns ...string) {
	t.Helper()
	p.unchanged(t, func() {
		out, err := p.slack(t, noTerminal(), append(args, "--apply")...)
		if err == nil {
			t.Errorf("autark8s observability slack %s is not refused:\n%s", strings.Join(args, " "), out)
		}
		names(t, out, patterns...)
	})
}

// appliedSlack is the Slack secret mon applies: each name in it with its value as the file has it; nil where there is none.
func (p ingestProject) appliedSlack(t *testing.T) map[string]string {
	t.Helper()
	var places map[string]string
	for _, object := range decoded(t, builtLGTM(t, p.path("kubernetes"), "mon")) {
		metadata, _ := object["metadata"].(map[string]any)
		if object["kind"] != "Secret" || metadata["name"] != "alertmanager-slack" {
			continue
		}
		if places != nil {
			t.Fatal("mon applies the Slack secret twice")
		}
		places = map[string]string{}
		for _, block := range []string{"data", "stringData"} {
			values, _ := object[block].(map[string]any)
			for name, value := range values {
				places[name], _ = value.(string)
			}
		}
	}
	return places
}

// hasPlaces holds which tenants the applied Slack secret has a webhook for, and which have an empty place in it.
func (p ingestProject) hasPlaces(t *testing.T, filled, empty []string) {
	t.Helper()
	want := map[string]bool{}
	for _, tenant := range filled {
		want[tenant] = true
	}
	for _, tenant := range empty {
		want[tenant] = false
	}
	got := map[string]bool{}
	for tenant, value := range p.appliedSlack(t) {
		got[tenant] = value != ""
	}
	if !maps.Equal(got, want) {
		t.Errorf("the Slack secret of mon has these tenants, true where filled in: %v, want %v", got, want)
	}
}

// slackBlock is the block of the Slack secret that has the tenant, and how a value is written there.
func (p ingestProject) slackBlock(t *testing.T, tenant string) (key string, written func(string) string) {
	t.Helper()
	if values, _ := readYAML(t, p.path(slackOfMon))["data"].(map[string]any); values != nil {
		if _, ok := values[tenant]; ok {
			return `["data"]["` + tenant + `"]`, func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
		}
	}
	return `["stringData"]["` + tenant + `"]`, func(s string) string { return s }
}

// fillsSlackIn puts the tenant's webhook in its place, as a person does with `sops edit`.
func (p ingestProject) fillsSlackIn(t *testing.T, tenant string) {
	t.Helper()
	key, written := p.slackBlock(t, tenant)
	p.set(t, slackOfMon, key, written(hookOf(tenant)))
}

// keepsHook holds that the tenant's webhook is the one it was given.
func (p ingestProject) keepsHook(t *testing.T, tenants ...string) {
	t.Helper()
	for _, tenant := range tenants {
		key, written := p.slackBlock(t, tenant)
		if p.opened(t, slackOfMon, key) != written(hookOf(tenant)) {
			t.Errorf("the webhook of %s is another than before", tenant)
		}
	}
}

// onlySends holds that the alerts of these tenants go to their Slack webhooks, and those of every other tenant nowhere.
func (p ingestProject) onlySends(t *testing.T, senders ...string) {
	t.Helper()
	s := p.stackOf(t, "mon")
	for _, tenant := range senders {
		if _, ok := s.configs[tenant]; !ok {
			t.Errorf("%s has no Alertmanager config", tenant)
		}
	}
	for tenant := range s.configs {
		if slices.Contains(senders, tenant) {
			s.goes(t, tenant, slackMount+tenant)
		} else {
			s.goes(t, tenant)
		}
	}
}

// newSlackProject is newLGTMProject, whose tenants are mon, prod and hosts, with a webhook for each of senders.
func newSlackProject(t *testing.T, senders ...string) ingestProject {
	t.Helper()
	if _, err := exec.LookPath("amtool"); err != nil {
		t.Skip("amtool is not installed")
	}
	p := newLGTMProject(t)
	p.sendsToSlack(t, senders...)
	return p
}

// sendsToSlack gives the tenants their webhooks without the commands under test.
func (p ingestProject) sendsToSlack(t *testing.T, tenants ...string) {
	t.Helper()
	if len(tenants) == 0 {
		return
	}
	hooks := map[string]string{}
	for _, tenant := range tenants {
		hooks[tenant] = hookOf(tenant)
	}
	p.hasSlack(t, "mon", hooks)
	p.syncs(t, "mon")
}

// Scenario 1: a tenant gets Slack.
func TestSlackAcceptanceATenantGetsIt(t *testing.T) {
	if _, err := exec.LookPath("amtool"); err != nil {
		t.Skip("amtool is not installed")
	}
	project := newPasswordProject(t, "mon", "prod")
	project.hasIngest(t, map[string]any{"cluster": "mon"}, "prod")
	said := project.bringsUpLGTM(t, "mon")
	t.Run("the sync that brings LGTM names the command", func(t *testing.T) {
		names(t, said, `(?i)\balerts\b.*\b(any|no)where\b`, slackAdd)
	})
	for _, tenant := range []string{"prod", "hosts"} {
		t.Run(tenant, func(t *testing.T) {
			p := project.copied(t)
			admin := keyless(t)
			p.onlyChanges(t, func() {
				out := p.mustSlack(t, "add", tenant, "--apply")
				declaration(t, out, false, tenant)
				inOrder(t, out, fillsSlack, syncMon, `(?i)commit`, `(?i)push`)
			}, slackOfMon, lgtmOfMon+"kustomization.yaml")
			p.hasPlaces(t, nil, []string{tenant})
			p.onlySends(t)

			out, err := p.check()
			if failed := regexp.MustCompile(`checks failed: (.*)`).FindStringSubmatch(out); err == nil || failed == nil || failed[1] != "sops-encrypted" {
				t.Errorf("autark8s check fails on %q, want sops-encrypted alone:\n%s", failed, out)
			}
			names(t, out, `\b`+tenant+` is empty\b.*`+fillsSlack)

			admin()
			p.fillsSlackIn(t, tenant)
			p.onlySends(t)
			p.syncs(t, "mon")
			p.onlySends(t, tenant)
			p.passesCheck(t)
		})
	}
}

// Scenario 2: a second tenant gets Slack, and the first keeps its own.
func TestSlackAcceptanceASecondTenant(t *testing.T) {
	t.Parallel()
	project := newSlackProject(t, "prod")
	for how, in := range map[string]func() io.Reader{"a no": saysNo, "no terminal and no --apply": noTerminal} {
		t.Run(how, func(t *testing.T) {
			project.unchanged(t, func() {
				out, err := project.slack(t, in(), "add", "mon", "hosts")
				if err != nil {
					t.Error(out)
				}
				declaration(t, out, how == "a no", "mon")
				names(t, out, regexp.QuoteMeta(slackOfMon))
				names(t, out, `\bmon\b`, `\bhosts\b`)
			})
		})
	}
	t.Run("a yes", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		if out, err := p.slack(t, saysYes(), "add", "mon", "hosts"); err != nil {
			t.Fatal(out)
		}
		p.hasPlaces(t, []string{"prod"}, []string{"hosts", "mon"})
		p.keepsHook(t, "prod")
		p.onlySends(t, "prod")
	})
	t.Run("one that is there already", func(t *testing.T) {
		project.unchanged(t, func() {
			names(t, project.mustSlack(t, "add", "prod", "--apply"), `(?i)\bprod\b.*\balready\b|\balready\b.*\bprod\b`)
		})
	})
}

// withoutSlack are the projects where no tenant can get Slack, each with what says why.
var withoutSlack = map[string]struct {
	project func(*testing.T) ingestProject
	why     []string
}{
	"no ingest": {
		func(t *testing.T) ingestProject { return newPasswordProject(t, "mon", "prod") },
		[]string{`autark8s observability set`},
	},
	"an ingest outside the project": {
		func(t *testing.T) ingestProject {
			p := newPasswordProject(t, "mon", "prod")
			p.hasIngest(t, map[string]any{"url": "https://telemetry.example.com"})
			return p
		},
		[]string{`(?i)\boutside\b|https://telemetry\.example\.com`, `(?i)\balerts?\b`},
	},
	"LGTM does not run yet": {
		newWaitingProject,
		[]string{syncMon, monsLGTM},
	},
	"LGTM without a folder of mon's own": {
		func(t *testing.T) ingestProject {
			p := newLGTMProject(t)
			p.takesLineOut(t, appsOf("mon"))
			writeFile(t, p.path("kubernetes/mon/apps/mine/kustomization.yaml"), kustomizationHead+"resources:\n  - ../../../autark8s/apps/lgtm\n")
			p.edit(t, appsOf("mon"), func(k map[string]any) { appendTo(k, "resources", "mine") })
			if err := os.RemoveAll(p.path(lgtmOfMon)); err != nil {
				t.Fatal(err)
			}
			return p
		},
		[]string{`kubernetes/mon/apps/lgtm\b`},
	},
}

// Scenario 3: `slack add` refuses what would do nothing.
func TestSlackAcceptanceAddRefuses(t *testing.T) {
	t.Parallel()
	for name, c := range withoutSlack {
		t.Run(name, func(t *testing.T) {
			c.project(t).refusesSlack(t, []string{"add", "prod"}, c.why...)
		})
	}
	project := newSlackProject(t)
	t.Run("a config of its own", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		writeFile(t, p.path(ownOfProd), configOfMyOwn)
		p.syncs(t, "mon")
		p.refusesSlack(t, []string{"add", "prod"}, regexp.QuoteMeta(ownOfProd))
		p.refusesSlack(t, []string{"add", "hosts", "prod"}, regexp.QuoteMeta(ownOfProd))
	})
	t.Run("no tenant", func(t *testing.T) {
		tenants := []string{`\bprdo\b`, `\bmon\b`, `\bprod\b`, `\bhosts\b`}
		project.refusesBeforeAsking(t, []string{"observability", "slack", "add", "hosts", "prdo"}, tenants...)
		project.refusesSlack(t, []string{"add", "prdo"}, tenants...)
		project.refusesSlack(t, []string{"add", "prod", "prdo"}, tenants...)
	})
}

// Scenario 4: a Slack secret written by hand in v0.2 keeps working.
func TestSlackAcceptanceASecretWrittenByHand(t *testing.T) {
	t.Parallel()
	project := newSlackProject(t)
	for block, written := range map[string]func(string) string{
		"stringData": func(s string) string { return s },
		"data":       func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) },
	} {
		t.Run(block, func(t *testing.T) {
			t.Parallel()
			p := project.copied(t)
			writeFile(t, p.path(slackOfMon), "apiVersion: v1\nkind: Secret\nmetadata:\n  name: alertmanager-slack\n  namespace: lgtm\n"+
				block+":\n  mon: "+written(hookOf("mon"))+"\n  hosts: "+written(hookOf("hosts"))+"\n")
			encrypt := exec.Command("sops", "encrypt", "--in-place", slackOfMon)
			encrypt.Dir = p.root
			if out, err := encrypt.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			p.edit(t, lgtmOfMon+"kustomization.yaml", func(k map[string]any) { appendTo(k, "resources", filepath.Base(slackOfMon)) })
			p.syncs(t, "mon")
			p.onlySends(t, "hosts", "mon")

			p.unchanged(t, func() {
				out := p.mustSlack(t, "list")
				isSending(t, lineOf(t, out, "mon"))
				isSending(t, lineOf(t, out, "hosts"))
			})

			p.mustSlack(t, "add", "prod", "--apply")
			p.hasPlaces(t, []string{"hosts", "mon"}, []string{"prod"})
			p.onlySends(t, "hosts", "mon")
			p.fillsSlackIn(t, "prod")
			p.syncs(t, "mon")
			p.hasPlaces(t, []string{"hosts", "mon", "prod"}, nil)
			p.keepsHook(t, "hosts", "mon", "prod")
			p.onlySends(t, "hosts", "mon", "prod")
			p.passesCheck(t)
		})
	}
}

// Scenario 5: a tenant leaves Slack without losing its Alertmanager.
func TestSlackAcceptanceATenantLeaves(t *testing.T) {
	never := newSlackProject(t)
	project := never.copied(t)
	project.sendsToSlack(t, "prod", "hosts")

	t.Run("one, then the last", func(t *testing.T) {
		p := never.copied(t)
		p.unchanged(t, func() {
			p.sendsToSlack(t, "prod", "hosts")
			p.onlyChanges(t, func() {
				out, _ := p.agree(t, "[y/N]", "observability", "slack", "remove", "prod")
				declaration(t, out, true, "prod")
				inOrder(t, out, `\[y/N\]`, syncMon, "commit and push")
				const warning = "warning: if you push before that sync, prod has no Alertmanager until you push the sync"
				if !strings.HasSuffix(strings.TrimSuffix(out, "\n"), "\n"+warning) {
					t.Errorf("missing final warning: %s", out)
				}
			}, slackOfMon)
			p.onlySends(t, "prod", "hosts")
			p.isBehind(t, regexp.QuoteMeta(derivedOfMon))
			p.syncs(t, "mon")
			p.hasPlaces(t, []string{"hosts"}, nil)
			p.keepsHook(t, "hosts")
			p.knows(t, "mon", "prod")
			p.onlySends(t, "hosts")
			p.passesCheck(t)

			keyless(t)
			p.onlyChanges(t, func() { p.mustSlack(t, "remove", "hosts", "--apply") }, slackOfMon, lgtmOfMon+"kustomization.yaml")
			p.onlySends(t, "hosts")
			p.syncs(t, "mon")
			if places := p.appliedSlack(t); places != nil {
				t.Errorf("mon still applies a Slack secret, with %v", slices.Sorted(maps.Keys(places)))
			}
			p.knows(t, "mon", "prod")
			p.onlySends(t)
			p.passesCheck(t)
		})
	})
	t.Run("all at once", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.mustSlack(t, "remove", "prod", "hosts", "--apply")
		p.syncs(t, "mon")
		if p.appliedSlack(t) != nil || p.there(slackOfMon) {
			t.Error("the project still has a Slack secret")
		}
		p.onlySends(t)
	})
	t.Run("one without a place", func(t *testing.T) {
		project.unchanged(t, func() {
			names(t, project.mustSlack(t, "remove", "mon", "--apply"), `(?i)\bmon\b.*\b(no|not|none)\b`)
		})
	})
	t.Run("a cluster that has left", func(t *testing.T) {
		t.Parallel()
		p := project.copied(t)
		p.removes(t, "prod")
		p.syncs(t, "mon")
		p.hasPlaces(t, []string{"hosts", "prod"}, nil)
		p.mustSlack(t, "remove", "prod", "--apply")
		p.hasPlaces(t, []string{"hosts"}, nil)
		p.onlySends(t, "hosts")
	})
	for name, config := range map[string]string{
		"a config of its own":                        configOfMyOwn,
		"a config of its own that reads the webhook": strings.ReplaceAll(slackConfigOfCI, "ci", "prod"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := project.copied(t)
			writeFile(t, p.path(ownOfProd), config)
			p.syncs(t, "mon")
			p.refusesSlack(t, []string{"remove", "prod"}, regexp.QuoteMeta(ownOfProd))
			p.refusesSlack(t, []string{"remove", "hosts", "prod"}, regexp.QuoteMeta(ownOfProd))
		})
	}
}

// Scenario 6: without an admin's key a later change is refused whole.
func TestSlackAcceptanceWithoutAnAdminsKey(t *testing.T) {
	p := newSlackProject(t, "prod", "hosts")
	keyless(t)
	p.refusesSlack(t, []string{"add", "mon"}, `(?i)\badmin\b`)
	p.refusesSlack(t, []string{"remove", "prod"}, `(?i)\badmin\b`)
}

// lineOf is the one line of a list that starts with the tenant, without its name.
func lineOf(t *testing.T, out, tenant string) string {
	t.Helper()
	found := regexp.MustCompile(`(?m)^\s*`+regexp.QuoteMeta(tenant)+`\b(.*)$`).FindAllStringSubmatch(out, -1)
	if len(found) != 1 {
		t.Fatalf("%d lines start with %s, want one:\n%s", len(found), tenant, out)
	}
	return found[0][1]
}

const sendsNothing = `(?i)\b(no|not|nowhere|nothing|none|never|until|empty)\b`

func isSending(t *testing.T, line string) {
	t.Helper()
	names(t, line, `(?i)\bslack\b`)
	namesNot(t, line, sendsNothing)
}

// Scenario 7: `slack list` shows who sends to Slack, without a key.
func TestSlackAcceptanceList(t *testing.T) {
	p := newSlackProject(t)
	p.hasSlack(t, "mon", map[string]string{"mon": hookOf("mon"), "prod": "", "gone": hookOf("gone")})
	partners := lgtmOfMon + "alertmanager/partner.yaml"
	writeFile(t, p.path(partners), configOfMyOwn)
	p.syncs(t, "mon")
	admin := keyless(t)

	p.unchanged(t, func() {
		out := p.mustSlack(t, "list")
		isSending(t, lineOf(t, out, "mon"))
		prod, hosts := lineOf(t, out, "prod"), lineOf(t, out, "hosts")
		names(t, prod, sendsNothing, `(?i)\b(empty|fill)`)
		names(t, hosts, sendsNothing)
		namesNot(t, hosts, `(?i)\b(empty|fill)`)
		names(t, lineOf(t, out, "partner"), regexp.QuoteMeta(partners))
		names(t, lineOf(t, out, "gone"), `(?i)\bno tenant\b|\bnot a tenant\b`, slackRemove)
		namesNot(t, out, `hooks\.example`, `ENC\[`)

		one := p.mustSlack(t, "list", "prod")
		if got := lineOf(t, one, "prod"); got != prod {
			t.Errorf("the line of prod alone is %q, want %q", got, prod)
		}
		namesNot(t, one, `(?m)^\s*(mon|hosts|partner|gone)\b`)
	})
	admin()

	for name, c := range withoutSlack {
		t.Run(name, func(t *testing.T) {
			p := c.project(t)
			p.unchanged(t, func() { names(t, p.mustSlack(t, "list"), c.why...) })
		})
	}
}
