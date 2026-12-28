// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

const dnsProject = `observability: { ingest: { cluster: ci, url: https://ingest.example.com/acme } }
repo: { url: "ssh://git@github.com/o/p" }
dns: { infra: { zone: infra.example.com, provider: main },
providers: { main: { driver: fake, credentials: dns/main.sops.yaml, image: registry.example.com/adi-driver-fake } },
zones: { example.com: { provider: main }, dev.example.com: { provider: main, parent: example.com } } }
certificates: { issuers: { letsencrypt-dns01: { acme: { server: https://acme-v02.api.letsencrypt.org/directory, email: admin@example.com, challenge: dns01 } } } }
`

// newDNSProject is the sync project with DNS at the fake driver, whose credentials sops gives.
func newDNSProject(t *testing.T) (syncProject, dnstest.Fake) {
	t.Helper()
	p := newSyncProject(t, noDisk)
	fake := dnstest.Install(t, "fake")
	fake.AddZone(t, "infra.example.com")
	fake.AddZone(t, "example.com")
	stubTool(t, "sops", "#!/bin/sh\necho sops >>"+p.answers+"/calls\n"+
		"case \"$*\" in *encrypt*) sed '/^stringData:/,$ s/^\\( .*: \\).*/\\1ENC[stub]/' ;; *json*) printf '{\"token\":\""+dnstest.Credential+"\"}' ;; "+tooltest.TalosCA(t)+" *) printf eA== ;; esac\n")
	p.write(t, "autark8s.yaml", dnsProject)
	p.write(t, "topology/clusters/ci.yaml", "name: ci\nid: 7\napi_hostname: k8s.ci.infra.example.com\ntelemetry: { signals: [metrics, logs, audit] }\ncertificates: { issuers: [letsencrypt-dns01] }\n"+
		"dns: { app_zones: [dev.example.com] }\nnode_pools:\n  controlplane:\n    role: controlplane\n    nodes:\n      "+noDisk+"\n")
	return p, fake
}

func TestSyncShowsTheClustersDNSAndMakesItOnApply(t *testing.T) {
	p, fake := newDNSProject(t)
	dnstest.Capabilities(t, "fake", "zones")
	out, err := p.sync(t, noTerminal())
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out,
		"dns: would make the zone ci.infra.example.com at main",
		"dns: would write k8s.ci.infra.example.com A 203.0.113.6 in ci.infra.example.com",
		"dns: would make the zone dev.example.com at main",
		"THE PLAN", dryRunMessage)
	if fake.Read(t).Zones["ci.infra.example.com"] != nil {
		t.Fatal("the dry run made a zone")
	}

	out, err = p.sync(t, noTerminal(), "--apply")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "dns: made the zone ci.infra.example.com at main", "dns: done: write k8s.ci.infra.example.com A 203.0.113.6 in ci.infra.example.com")
	if got := fake.Sets(t, "example.com"); !slices.Contains(got, "dev.example.com NS ns1.fake.test,ns2.fake.test") {
		t.Errorf("example.com holds %v", got)
	}

	out, err = p.sync(t, noTerminal())
	if err != nil || strings.Contains(out, "dns: would") {
		t.Errorf("a second run would change DNS: %v\n%s", err, out)
	}
}

// takeoverDNSTF is a dns.tf whose zone and API record the state holds, and whose moved source it no longer does.
const takeoverDNSTF = `resource "azurerm_dns_zone" "ci" {
	name = "ci.infra.example.com"
}

resource "azurerm_dns_a_record" "api" {
	name      = "k8s"
	zone_name = azurerm_dns_zone.ci.name
}

moved {
	from = module.cluster.azurerm_dns_a_record.api
	to   = azurerm_dns_a_record.api
}
`

// takeoverState is the state dns.tf made, beside a VM's.
const takeoverState = `{"version":4,"resources":[
{"mode":"managed","type":"azurerm_dns_zone","name":"ci","instances":[{"attributes":{"id":"/zones/ci.infra.example.com"}}]},
{"mode":"managed","type":"azurerm_dns_a_record","name":"api","instances":[{"attributes":{"id":"/zones/ci.infra.example.com/A/k8s"}}]},
{"mode":"managed","type":"libvirt_domain","name":"cp","instances":[{"attributes":{"id":"u-1"}}]}]}`

// newTakeoverProject is the DNS project as v0.1's dns.tf and external-dns left it: the zones made and delegated, the API
// record and an app's record written, none marked, and dns.tf with its state.
func newTakeoverProject(t *testing.T) (syncProject, dnstest.Fake) {
	t.Helper()
	p, fake := newDNSProject(t)
	dnstest.Capabilities(t, "fake", "zones")
	for _, zone := range []string{"ci.infra.example.com", "dev.example.com"} {
		fake.AddZone(t, zone)
	}
	for zone, sets := range map[string][]*adiv1.RecordSet{
		"infra.example.com": {{Name: "ci.infra.example.com", Type: "NS", Ttl: 300, Values: []string{"ns1.fake.test", "ns2.fake.test"}}},
		"example.com":       {{Name: "dev.example.com", Type: "NS", Ttl: 300, Values: []string{"ns2.fake.test", "ns1.fake.test"}}},
		"ci.infra.example.com": {
			{Name: "k8s.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"203.0.113.6"}},
			{Name: "grafana.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}},
			{Name: "a-grafana.ci.infra.example.com", Type: "TXT", Ttl: 300, Values: []string{"heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana"}},
		},
	} {
		for _, set := range sets {
			fake.Put(t, zone, set)
		}
	}
	p.write(t, "tofu/clusters/ci/dns.tf", takeoverDNSTF)
	p.answer(t, "state.json", takeoverState)
	return p, fake
}

// zones is every zone's sets at the fake driver.
func zones(t *testing.T, fake dnstest.Fake) map[string][]string {
	t.Helper()
	all := map[string][]string{}
	for zone := range fake.Read(t).Zones {
		all[zone] = fake.Sets(t, zone)
	}
	return all
}

func TestSyncTakesAClusterOffDNSTF(t *testing.T) {
	p, fake := newTakeoverProject(t)
	before := zones(t, fake)

	out, err := p.sync(t, noTerminal())
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out,
		"dns: would mark k8s.ci.infra.example.com A 203.0.113.6 in ci.infra.example.com as the cluster ci's: it exists, unmarked",
		"dns: would mark ci.infra.example.com NS ns1.fake.test, ns2.fake.test in infra.example.com as the cluster ci's: it exists, unmarked",
		"dns: 1 TXT set in ci.infra.example.com holds external-dns's ownership of the cluster ci, such as a-grafana.ci.infra.example.com: ",
		"would take ci off tofu/clusters/ci/dns.tf",
		"  would remove azurerm_dns_zone.ci from the state: id /zones/ci.infra.example.com\n",
		"  would remove azurerm_dns_a_record.api from the state: id /zones/ci.infra.example.com/A/k8s\n",
		"  would delete tofu/clusters/ci/dns.tf\n",
		"OpenTofu's plan for ci comes with the sync after the takeover\n",
		dryRunMessage)
	if strings.Contains(out, "module.cluster") {
		t.Errorf("the dry run names an address the state doesn't hold:\n%s", out)
	}
	if calls := p.calls(t); slices.Contains(calls, "tofu:plan") || slices.Contains(calls, "tofu:apply") {
		t.Errorf("the takeover's dry run ran OpenTofu's plan: %v", calls)
	}
	if !reflect.DeepEqual(zones(t, fake), before) || slices.Contains(p.calls(t), "tofu:state-rm") || p.read(t, "tofu/clusters/ci/dns.tf") != takeoverDNSTF {
		t.Fatalf("the dry run changed something: ran %v", p.calls(t))
	}

	out, err = p.sync(t, noTerminal(), "--apply")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out,
		"removed azurerm_dns_zone.ci from the state: id /zones/ci.infra.example.com\n",
		"deleted tofu/clusters/ci/dns.tf: commit its removal\n",
		"run `autark8s cluster sync ci` again for OpenTofu's plan\n")
	if got := p.stubbed(t, "removed"); got != "azurerm_dns_zone.ci azurerm_dns_a_record.api\n" {
		t.Errorf("tofu state rm removed %q", got)
	}
	if _, err := os.Stat(filepath.Join(p.root, "tofu/clusters/ci/dns.tf")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dns.tf is still there: %v", err)
	}
	if calls := p.calls(t); slices.Contains(calls, "tofu:plan") || slices.Contains(calls, "tofu:apply") {
		t.Errorf("the takeover ran OpenTofu's plan: %v", calls)
	}
	wantSets := []string{
		"_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci",
		"a-grafana.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana",
		"grafana.ci.infra.example.com A 10.0.0.9",
		"k8s.ci.infra.example.com A 203.0.113.6",
	}
	if got := fake.Sets(t, "ci.infra.example.com"); !slices.Equal(got, wantSets) {
		t.Errorf("ci.infra.example.com holds %v", got)
	}
	if got := fake.Read(t).Zones["ci.infra.example.com"]; got == nil {
		t.Error("the zone is gone")
	}

	p.answer(t, "state.json", `{"version":4,"resources":[{"mode":"managed","type":"libvirt_domain","name":"cp","instances":[{"attributes":{"id":"u-1"}}]}]}`)
	after := zones(t, fake)
	out, err = p.sync(t, noTerminal())
	if err != nil || !strings.Contains(out, "ci matches its topology") || slices.Contains(p.calls(t), "tofu:state-pull") || !slices.Contains(p.calls(t), "tofu:plan") {
		t.Errorf("a second sync would change something: %v, ran %v\n%s", err, p.calls(t), out)
	}
	if !reflect.DeepEqual(zones(t, fake), after) {
		t.Error("a second sync changed the DNS")
	}
}

func TestSyncTakeoverStopsOnARecordThatDiffersWithTheStateAndDNSTFUntouched(t *testing.T) {
	p, fake := newTakeoverProject(t)
	fake.Put(t, "ci.infra.example.com", &adiv1.RecordSet{Name: "k8s.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"198.51.100.7"}})
	for _, args := range [][]string{nil, {"--apply"}} {
		out, err := p.sync(t, noTerminal(), args...)
		if err == nil || !strings.Contains(err.Error(), "it holds 198.51.100.7, and autark8s wants 203.0.113.6") {
			t.Fatalf("%v: got %v\n%s", args, err, out)
		}
		if calls := p.calls(t); slices.Contains(calls, "tofu:state-rm") || slices.Contains(calls, "tofu:apply") {
			t.Errorf("%v: ran %v", args, calls)
		}
	}
	if p.read(t, "tofu/clusters/ci/dns.tf") != takeoverDNSTF {
		t.Error("dns.tf changed")
	}
}

func TestSyncTakeoverStopsOnAMoveTheStateHasNotTaken(t *testing.T) {
	p, fake := newTakeoverProject(t)
	p.answer(t, "state.json", strings.Replace(takeoverState, `"mode":"managed","type":"azurerm_dns_a_record"`, `"module":"module.cluster","mode":"managed","type":"azurerm_dns_a_record"`, 1))
	before := zones(t, fake)
	out, err := p.sync(t, noTerminal(), "--apply")
	if err == nil {
		t.Fatalf("took over a state with an unapplied move:\n%s", out)
	}
	contains(t, err.Error(), "the state holds module.cluster.azurerm_dns_a_record.api, which it moves to azurerm_dns_a_record.api", "`autark8s cluster tofu ci -- apply`")
	if calls := p.calls(t); slices.Contains(calls, "tofu:state-rm") || slices.Contains(calls, "tofu:apply") {
		t.Errorf("ran %v", calls)
	}
	if !reflect.DeepEqual(zones(t, fake), before) || p.read(t, "tofu/clusters/ci/dns.tf") != takeoverDNSTF {
		t.Error("the refused takeover changed the DNS or dns.tf")
	}
}

func TestSyncFinishesATakeoverCutAfterAdoptionBeforeTheStateRemove(t *testing.T) {
	p, fake := newTakeoverProject(t)
	// As a run cut between adoption and the state rm leaves it.
	p.answer(t, "state-rm", "1")
	if out, err := p.sync(t, noTerminal(), "--apply"); err == nil {
		t.Fatalf("the cut run succeeded:\n%s", out)
	}
	if !slices.Contains(fake.Sets(t, "ci.infra.example.com"), "_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci") {
		t.Fatal("the cut run didn't adopt")
	}
	if p.read(t, "tofu/clusters/ci/dns.tf") != takeoverDNSTF {
		t.Fatal("the cut run changed dns.tf")
	}
	os.Remove(filepath.Join(p.answers, "state-rm"))
	os.Remove(filepath.Join(p.answers, "removed"))
	adopted := zones(t, fake)

	out, err := p.sync(t, noTerminal())
	if err != nil || strings.Contains(out, "dns: would") || !strings.Contains(out, "  would remove azurerm_dns_zone.ci from the state") {
		t.Fatalf("the dry run: %v\n%s", err, out)
	}
	if out, err := p.sync(t, noTerminal(), "--apply"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := p.stubbed(t, "removed"); got != "azurerm_dns_zone.ci azurerm_dns_a_record.api\n" {
		t.Errorf("tofu state rm removed %q", got)
	}
	if _, err := os.Stat(filepath.Join(p.root, "tofu/clusters/ci/dns.tf")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dns.tf is still there: %v", err)
	}
	if !reflect.DeepEqual(zones(t, fake), adopted) {
		t.Error("the run after the cut changed the DNS")
	}
}

func TestSyncFinishesATakeoverCutAfterTheStateRemove(t *testing.T) {
	p, _ := newTakeoverProject(t)
	if out, err := p.sync(t, noTerminal(), "--apply"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// As a run cut between the state rm and dns.tf's deletion leaves it.
	p.write(t, "tofu/clusters/ci/dns.tf", takeoverDNSTF)
	p.answer(t, "state.json", `{"version":4,"resources":[]}`)
	os.Remove(filepath.Join(p.answers, "removed"))

	out, err := p.sync(t, noTerminal())
	if err != nil || strings.Contains(out, "would remove") || !strings.Contains(out, "  would delete tofu/clusters/ci/dns.tf\n") {
		t.Fatalf("the dry run: %v\n%s", err, out)
	}
	if out, err := p.sync(t, noTerminal(), "--apply"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if slices.Contains(p.calls(t), "tofu:state-rm") {
		t.Errorf("ran tofu state rm with nothing to remove: %v", p.calls(t))
	}
	if _, err := os.Stat(filepath.Join(p.root, "tofu/clusters/ci/dns.tf")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dns.tf is still there: %v", err)
	}
}

func TestSyncTakeoverStopsOnAnotherFilesUseOfDNSTF(t *testing.T) {
	p, fake := newTakeoverProject(t)
	before := zones(t, fake)
	p.write(t, "tofu/clusters/ci/outputs.tf", "output \"api\" {\n  value = azurerm_dns_a_record.api.fqdn\n}\n")
	_, err := p.sync(t, noTerminal(), "--apply")
	if err == nil || !strings.Contains(err.Error(), "tofu/clusters/ci/outputs.tf:2 names azurerm_dns_a_record.api") {
		t.Fatalf("got %v", err)
	}
	if !reflect.DeepEqual(zones(t, fake), before) || slices.Contains(p.calls(t), "tofu:state-rm") {
		t.Errorf("the stopped run changed something: ran %v", p.calls(t))
	}
}

func TestSyncTakeoverSaysTheStateIsUnchangedWhenItsLockIsHeld(t *testing.T) {
	p, _ := newTakeoverProject(t)
	p.answer(t, "state-rm", "1")
	p.answer(t, "state-rm-out", "Error acquiring the state lock\n")
	_, err := p.sync(t, noTerminal(), "--apply")
	if err == nil || !strings.Contains(err.Error(), "the DNS is adopted and the state is unchanged: run sync again once the lock is released") {
		t.Fatalf("got %v", err)
	}
	if p.read(t, "tofu/clusters/ci/dns.tf") != takeoverDNSTF {
		t.Error("dns.tf changed")
	}
}

func TestSyncTakeoverSaysWhatToDoWhenItCantDeleteDNSTF(t *testing.T) {
	p, _ := newTakeoverProject(t)
	dir := filepath.Join(p.root, "tofu", "clusters", "ci")
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	_, err := p.sync(t, noTerminal(), "--apply")
	if err == nil || !strings.Contains(err.Error(), "the state no longer holds tofu/clusters/ci/dns.tf's resources: delete it, then run sync again") {
		t.Fatalf("got %v", err)
	}
}

func TestSyncCheckAcceptsDNSTFBesideStatedDNS(t *testing.T) {
	p, _ := newTakeoverProject(t)
	if out, err := p.sync(t, noTerminal(), "--files-only"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := p.sync(t, noTerminal(), "--check"); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestSyncKeepsARootThatMakesItsDNSWhenTheProjectStatesNone(t *testing.T) {
	p := newSyncProject(t, noDisk)
	p.write(t, "tofu/clusters/ci/dns.tf", "# made by cluster add --dns\n")
	if out, err := p.sync(t, noTerminal()); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestSyncCheckRefusesWhatTheDriverCantMakeWithoutDecrypting(t *testing.T) {
	p, _ := newDNSProject(t)
	out, err := p.sync(t, noTerminal(), "--check")
	if err == nil || !strings.Contains(err.Error(), "dns.zones.dev.example.com has a parent, so autark8s makes it, and the driver of main can't make zones") {
		t.Fatalf("got %v\n%s", err, out)
	}
	if calls := p.allCalls(t); slices.Contains(calls, "sops") {
		t.Errorf("--check decrypted: %v", calls)
	}
	dnstest.Capabilities(t, "fake", "zones")
	if out, err := p.sync(t, noTerminal(), "--check"); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestSyncRendersTheBridgeForAProviderWithItsWriterFile(t *testing.T) {
	p, _ := newDNSProject(t)
	dnstest.Capabilities(t, "fake", "zones")
	out, err := p.sync(t, noTerminal(), "--files-only")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "dns: no external-dns or DNS-01 solver for main: it has no kubernetes/ci/controllers/dns-main.sops.yaml")

	p.write(t, "kubernetes/ci/controllers/dns-main.sops.yaml", "apiVersion: v1\nkind: Secret\n")
	p.write(t, "kubernetes/ci/configs/kustomization.yaml", "kind: Kustomization\nresources: []\n")
	out, err = p.sync(t, noTerminal(), "--check")
	if err == nil {
		t.Fatalf("--check passed with the bridge unwritten\n%s", out)
	}
	contains(t, err.Error(), "would create kubernetes/ci/controllers/generated/external-dns-main/kustomization.yaml", "would create kubernetes/ci/configs/adi-bridge-tsig.sops.yaml")

	out, err = p.sync(t, noTerminal(), "--files-only")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, p.read(t, "kubernetes/ci/controllers/generated/bridge.yaml"), "driver: fake", "- ci.infra.example.com", "- dev.example.com")
	contains(t, p.read(t, "kubernetes/ci/controllers/generated/external-dns-main/helmrelease-patch.yaml"), "image: registry.example.com/adi-driver-fake:1.2.3")
	contains(t, p.read(t, "kubernetes/ci/controllers/kustomization.yaml"), "- dns-main.sops.yaml", "- adi-bridge-tsig.sops.yaml")
	contains(t, p.read(t, "kubernetes/ci/configs/kustomization.yaml"), "- generated", "- adi-bridge-tsig.sops.yaml")
	if out, err := p.sync(t, noTerminal(), "--check"); err != nil {
		t.Errorf("--check after writing: %v\n%s", err, out)
	}
}

func TestSyncRendersTheBridgeInASharedInfraZoneLimitedToTheClustersNames(t *testing.T) {
	p, _ := newDNSProject(t)
	p.write(t, "topology/clusters/ci.yaml", strings.Replace(p.read(t, "topology/clusters/ci.yaml"), "dns: { app_zones: [dev.example.com] }\n", "", 1))
	p.write(t, "kubernetes/ci/controllers/dns-main.sops.yaml", "apiVersion: v1\nkind: Secret\n")
	p.write(t, "kubernetes/ci/configs/kustomization.yaml", "kind: Kustomization\nresources: []\n")
	if out, err := p.sync(t, noTerminal(), "--files-only"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	bridge := p.read(t, "kubernetes/ci/controllers/generated/bridge.yaml")
	contains(t, bridge, "- infra.example.com")
	if strings.Contains(bridge, "ci.infra.example.com") {
		t.Errorf("the bridge serves the cluster's own zone:\n%s", bridge)
	}
	contains(t, p.read(t, "kubernetes/ci/controllers/generated/external-dns-main/helmrelease-patch.yaml"), "path: /spec/values/domainFilters\n  value:\n    - ci.infra.example.com\n")
	contains(t, p.read(t, "kubernetes/ci/configs/generated/clusterissuers.yaml"), "dnsZones:\n            - ci.infra.example.com\n")
}

func TestSyncServesTheInfraZoneOnceWhenTheClusterAlsoNamesItAsAnAppZone(t *testing.T) {
	p, _ := newDNSProject(t)
	p.write(t, "autark8s.yaml", strings.Replace(dnsProject, "zones: { example.com:", "zones: { infra.example.com: { provider: main }, example.com:", 1))
	p.write(t, "topology/clusters/ci.yaml", strings.Replace(p.read(t, "topology/clusters/ci.yaml"), "app_zones: [dev.example.com]", "app_zones: [infra.example.com]", 1))
	p.write(t, "kubernetes/ci/controllers/dns-main.sops.yaml", "apiVersion: v1\nkind: Secret\n")
	p.write(t, "kubernetes/ci/configs/kustomization.yaml", "kind: Kustomization\nresources: []\n")
	if out, err := p.sync(t, noTerminal(), "--files-only"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if bridge := p.read(t, "kubernetes/ci/controllers/generated/bridge.yaml"); strings.Count(bridge, "- infra.example.com\n") != 1 {
		t.Errorf("the bridge doesn't serve infra.example.com once:\n%s", bridge)
	}
}

// v01Settings states the two values a v0.1 project adds to take v0.2: the domain and the ACME address, with no provider.
const v01Settings = `observability: { ingest: { cluster: ci, url: https://ingest.example.com/acme } }
repo: { url: "ssh://git@github.com/o/p" }
dns: { infra: { zone: infra.example.com } }
certificates: { issuers: { letsencrypt-dns01: { acme: { server: https://acme-v02.api.letsencrypt.org/directory, email: admin@example.com, challenge: dns01 } } } }
`

func TestSyncLeavesDNSTFAndItsStateAloneWhenTheProjectStatesNoProvider(t *testing.T) {
	p, fake := newTakeoverProject(t)
	p.write(t, "autark8s.yaml", v01Settings)
	p.write(t, "topology/clusters/ci.yaml", "name: ci\nid: 7\napi_hostname: k8s.ci.infra.example.com\ntelemetry: { signals: [metrics, logs, audit] }\nnode_pools:\n  controlplane:\n    role: controlplane\n    nodes:\n      "+noDisk+"\n")
	before := zones(t, fake)
	out, err := p.sync(t, noTerminal(), "--apply")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(out, "take ci off") || slices.Contains(p.calls(t), "tofu:state-rm") || p.read(t, "tofu/clusters/ci/dns.tf") != takeoverDNSTF {
		t.Errorf("the run took the cluster off dns.tf: ran %v\n%s", p.calls(t), out)
	}
	if !reflect.DeepEqual(zones(t, fake), before) {
		t.Error("the run changed DNS")
	}
	if got := p.files(t); strings.Contains(got, "bridge.yaml") {
		t.Errorf("sync rendered a bridge:\n%s", got)
	}
	if strings.Contains(out, "yourself") || !strings.Contains(out, "dns: no dns.infra.provider: tofu/clusters/ci/dns.tf makes k8s.ci.infra.example.com A 203.0.113.6\n") {
		t.Errorf("sync tells the operator to make the API record that dns.tf makes:\n%s", out)
	}
}

func TestSyncLeavesDNSTFAndItsStateAloneWhenAnAppZoneIsAtAProviderButTheInfraZoneHasNone(t *testing.T) {
	p, _ := newTakeoverProject(t)
	p.write(t, "autark8s.yaml", strings.Replace(dnsProject, "infra: { zone: infra.example.com, provider: main }", "infra: { zone: infra.example.com }", 1))
	out, err := p.sync(t, noTerminal(), "--apply")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(out, "take ci off") || slices.Contains(p.calls(t), "tofu:state-rm") || p.read(t, "tofu/clusters/ci/dns.tf") != takeoverDNSTF {
		t.Errorf("the run took the cluster off dns.tf: ran %v\n%s", p.calls(t), out)
	}
	if !strings.Contains(out, "dns: no dns.infra.provider: tofu/clusters/ci/dns.tf makes k8s.ci.infra.example.com A 203.0.113.6\n") {
		t.Errorf("sync doesn't say dns.tf is left because no dns.infra.provider is stated:\n%s", out)
	}
}
