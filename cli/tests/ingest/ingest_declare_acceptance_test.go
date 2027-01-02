// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"io"
	"regexp"
	"strings"
	"testing"
)

func syncList(t *testing.T, out string, clusters ...string) {
	t.Helper()
	matches := regexp.MustCompile(`autark8s cluster sync (\S+)`).FindAllStringSubmatch(out, -1)
	if len(matches) != len(clusters) {
		t.Errorf("want syncs of %v once each:\n%s", clusters, out)
		return
	}
	for i, cluster := range clusters {
		if strings.Trim(matches[i][1], "`.,") != cluster {
			t.Errorf("sync %d should name %s:\n%s", i+1, cluster, out)
		}
	}
}

func TestObservabilityAcceptanceOnePush(t *testing.T) {
	p := newPasswordProject(t, "prod", "ci", "mon", "dev")
	p.statesNoSignals(t, "ci")
	p.hasGateway(t, "mon")
	p.hasCredential(t, "prod", "prod", ciByHand)
	p.onlyChanges(t, func() {
		out, before := p.agree(t, "[y/N]", "observability", "set", "--cluster", "mon")
		declaration(t, out, true, "mon")
		names(t, before, regexp.QuoteMeta("https://mon."+ingestZone), regexp.QuoteMeta(p.credential("prod")))
		namesNot(t, out, ciByHand, regexp.QuoteMeta(ingestList), regexp.QuoteMeta(theStoresKey))
		names(t, out, regexp.QuoteMeta("ci states no signals and sends nothing: autark8s cluster signal add ci <signal>"))
		syncList(t, out, "mon", "dev", "prod")
		inOrder(t, out, `\[y/N\]`,
			`1\. autark8s cluster sync mon`,
			`2\. autark8s cluster sync dev`,
			`3\. autark8s cluster sync prod`,
			`4\. Commit and push\.`,
			`5\. Once Flux has applied it: autark8s host configure host-1\s*$`)
	}, "autark8s.yaml")
	p.states(t, map[string]any{"cluster": "mon"})
	out := p.syncs(t, "mon")
	names(t, out, theStoresKey, syncMon)
	p.fillsIn(t, "mon")
	p.syncs(t, "mon")
	devOut := p.syncs(t, "dev")
	p.syncs(t, "prod")
	p.sendsTo(t, "https://mon."+ingestZone)
	p.runs(t, "prod", remoteAlloy)
	p.runs(t, "dev", remoteAlloy)
	p.runs(t, "ci", noAlloy)
	p.hasLines(t, "mon", 1, 1)
	dev, hosts := p.passwordOf(t, "dev"), p.hostsPassword(t)
	isMade(t, "dev", dev, devOut)
	names(t, devOut, regexp.QuoteMeta(p.credential("dev")))
	isMade(t, "hosts", hosts, out)
	p.accepts(t, map[string]string{"prod": ciByHand, "dev": dev, "hosts": hosts})
	stubPlaybook(t)
	p.keepsSecrets(t, func() { p.must(t, "host", "configure", "host-1", "--apply") })
}

func TestObservabilityAcceptanceOnlyHostsSend(t *testing.T) {
	project := newPasswordProject(t, "mon")
	project.statesNoSignals(t, "mon")
	project.hasGateway(t, "mon")
	project.hasIngest(t, map[string]any{"cluster": "mon"}, "mon")
	project.fillsIn(t, "mon")
	for _, file := range []string{hostsPasswordFile, ingestList} {
		if project.there(file) {
			project.deletes(t, file)
		}
	}
	project.edit(t, "autark8s.yaml", func(c map[string]any) { delete(c, "observability") })
	t.Run("first password", func(t *testing.T) {
		p := project.copied(t)
		p.onlyChanges(t, func() {
			out := p.must(t, "observability", "set", "--cluster", "mon", "--apply")
			syncList(t, out, "mon")
		}, "autark8s.yaml")
		out := p.syncs(t, "mon")
		names(t, out, regexp.QuoteMeta(hostsPasswordFile), regexp.QuoteMeta(ingestList), `(?i)push`, "host configure")
		p.hasLines(t, "mon", 1, 1)
		password := p.hostsPassword(t)
		isMade(t, "hosts", password, out)
		p.accepts(t, map[string]string{"hosts": password})
		p.unchanged(t, func() { p.syncs(t, "mon") })
	})
	t.Run("only the list is missing", func(t *testing.T) {
		p := project.copied(t)
		p.hostsHavePassword(t, hostsByHand)
		p.hasIngest(t, map[string]any{"cluster": "mon"})
		before := p.text(t, hostsPasswordFile)
		admin := keyless(t)
		p.syncs(t, "mon")
		if before != p.text(t, hostsPasswordFile) {
			t.Fatal("replaced unreadable password")
		}
		admin()
		p.syncs(t, "mon")
		if before != p.text(t, hostsPasswordFile) {
			t.Error("replaced password on retry")
		}
		p.accepts(t, map[string]string{"hosts": hostsByHand})
		p.hasLines(t, "mon", 1, 1)
	})
}

func TestObservabilityAcceptanceHostsWithoutCluster(t *testing.T) {
	p := newPasswordProject(t)
	p.hostsHavePassword(t, hostsByHand)
	const url = "https://logs.example.net"
	p.onlyChanges(t, func() {
		out, before := p.agree(t, "[y/N]", "observability", "set", "--url", url)
		declaration(t, out, true, regexp.QuoteMeta(url))
		names(t, before, regexp.QuoteMeta(url), regexp.QuoteMeta(hostsPasswordFile))
		namesNot(t, out, hostsByHand, "cluster (sync|add)")
		inOrder(t, out, `\[y/N\]`, `(?i)commit`, `(?i)push`, "autark8s host configure host-1")
	}, "autark8s.yaml")
	p.states(t, map[string]any{"url": url})
	p.onlyChanges(t, func() {
		out := p.must(t, "observability", "unset", "--apply")
		namesNot(t, out, "cluster (sync|add)")
		names(t, out, "host configure host-1")
	}, "autark8s.yaml")
	p.states(t, nil)
}

func TestObservabilityAcceptanceStopAllSending(t *testing.T) {
	stubPlaybook(t)
	p := newIngestProject(t, []string{"prod", "dev"}, "prod", "dev")
	p.hostsHavePassword(t, hostsByHand)
	p.hasIngest(t, map[string]any{"url": ingestOutside}, "prod", "dev")
	p.must(t, "host", "configure", "host-1", "--apply")
	p.keepsSecrets(t, func() {
		for _, cluster := range []string{"dev", "prod"} {
			p.runs(t, cluster, remoteAlloy)
		}
		for _, in := range []io.Reader{saysNo(), noTerminal()} {
			p.unchanged(t, func() {
				out, err := p.says(t, in, "observability", "unset")
				if err != nil {
					t.Fatal(out)
				}
				names(t, out, "All sending will stop")
			})
		}
		p.onlyChanges(t, func() {
			out, before := p.agree(t, "[y/N]", "observability", "unset")
			declaration(t, out, true, "ingest")
			names(t, before, "All sending will stop")
			syncList(t, out, "dev", "prod")
			inOrder(t, out, `\[y/N\]`, "cluster sync dev", "cluster sync prod", `(?i)commit`, `(?i)push`, "host configure host-1")
		}, "autark8s.yaml")
		p.states(t, nil)
		for _, cluster := range []string{"dev", "prod"} {
			names(t, p.syncs(t, cluster), `(?i)(remov|drop|stopp?|los).*alloy|alloy.*(remov|drop|stopp?|los)`)
			p.runs(t, cluster, noAlloy)
		}
		p.sendsTo(t, "")
		p.must(t, "host", "configure", "host-1", "--apply")
	})
}

func TestObservabilityAcceptanceNoSignals(t *testing.T) {
	t.Parallel()
	p := newPasswordProject(t, "mon", "ci")
	for _, cluster := range []string{"mon", "ci"} {
		p.statesNoSignals(t, cluster)
	}
	syncList(t, p.must(t, "observability", "set", "--cluster", "mon", "--apply"), "mon")
	p.syncs(t, "mon")
	p.sendsTo(t, "https://mon."+ingestZone)
	syncList(t, p.must(t, "observability", "unset", "--apply"), "mon")
	p.syncs(t, "mon")
	p.sendsTo(t, "")
	for _, args := range [][]string{{"set", "--url", ingestOutside, "--apply"}, {"unset", "--apply"}} {
		out := p.must(t, append([]string{"observability"}, args...)...)
		match := regexp.MustCompile(`autark8s cluster sync (ci|mon)\b`).FindStringSubmatch(out)
		if match == nil {
			t.Errorf("no existing cluster named: %s", out)
			continue
		}
		syncList(t, out, match[1])
		p.syncs(t, match[1])
		if args[0] == "set" {
			p.sendsTo(t, ingestOutside)
		}
	}
	p.sendsTo(t, "")
}

func TestObservabilityAcceptanceDNSWaitsForSync(t *testing.T) {
	t.Parallel()
	project := newSendingProject(t)
	project.edit(t, "autark8s.yaml", func(c map[string]any) {
		dns := c["dns"].(map[string]any)
		dns["providers"] = map[string]any{"public": map[string]any{"driver": "absent", "credentials": "dns/public.sops.yaml"}}
		dns["infra"].(map[string]any)["provider"] = "public"
	})
	for _, args := range [][]string{{"set", "--url", ingestOutside, "--apply"}, {"unset", "--apply"}} {
		t.Run(args[0], func(t *testing.T) {
			p := project.copied(t)
			p.onlyChanges(t, func() {
				out, err := p.says(t, noTerminal(), append([]string{"observability"}, args...)...)
				if err != nil {
					t.Errorf("declaration failed: %s", out)
				}
			}, "autark8s.yaml")
			out, err := p.says(t, noTerminal(), "cluster", "sync", "ci", "--files-only")
			if err == nil || !strings.Contains(out, "autark8s-dns-absent") {
				t.Errorf("sync did not report the missing driver: %s", out)
			}
		})
	}
}
