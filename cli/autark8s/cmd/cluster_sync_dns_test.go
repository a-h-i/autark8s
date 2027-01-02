// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
	"github.com/a-h-i/autark8s/cli/internal/topology/topologytest"
)

const dnsProject = `observability: { ingest: { url: https://ingest.example.com/acme } }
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
	p.write(t, "topology/clusters/ci.yaml", topologytest.Cluster(t, "name: ci\nid: 7\napi_hostname: k8s.ci.infra.example.com\ntelemetry: { signals: [metrics, logs, audit] }\ncertificates: { issuers: [letsencrypt-dns01] }\n"+
		"dns: { app_zones: [dev.example.com] }\nnode_pools:\n  controlplane:\n    role: controlplane\n    nodes:\n      "+noDisk+"\n"))
	return p, fake
}

func TestSyncShowsTheClustersDNSAndMakesItOnApply(t *testing.T) {
	p, fake := newDNSProject(t)
	dnstest.Capabilities(t, "fake", "zones")
	out, err := p.sync(t, noTerminal(), "--verbose")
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

	out, err = p.sync(t, noTerminal(), "--verbose")
	if err != nil || strings.Contains(out, "dns: would") {
		t.Errorf("a second run would change DNS: %v\n%s", err, out)
	}
}

func TestARecordThatBecameAnAliasStaysWhenOnlyItsMarkerIsDeleted(t *testing.T) {
	const zone, old = "ci.infra.example.com", "old.ci.infra.example.com"
	p, fake := newDNSProject(t)
	dnstest.Capabilities(t, "fake", "zones")
	if out, err := p.sync(t, noTerminal(), "--apply"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	made := fake.Sets(t, zone)
	fake.Put(t, zone, &adiv1.RecordSet{Name: "_autark8s-a-" + old, Type: "TXT", Ttl: 300, Values: []string{"heritage=autark8s,cluster=ci"}})
	fake.Put(t, zone, &adiv1.RecordSet{Name: old, Type: "A", Ttl: 300})

	var atTheQuestion []string
	yes := &editing{func() { atTheQuestion = fake.Sets(t, zone) }, strings.NewReader("y\n")}
	out, err := p.sync(t, interact.AsTerminal(yes))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	list, _, asked := strings.Cut(out, "[y/N]")
	if !asked {
		t.Fatalf("no question:\n%s", out)
	}
	contains(t, list, " 1. DNS: delete the marker of "+old+" A at main. The record stays: it is an alias or the like, so delete it there if nothing uses it\n")
	if !slices.Contains(atTheQuestion, "_autark8s-a-"+old+" TXT heritage=autark8s,cluster=ci") {
		t.Errorf("the marker went before the yes: %q", atTheQuestion)
	}
	if got, want := fake.Sets(t, zone), append(made, old+" A "); !slices.Equal(got, want) {
		t.Errorf("the zone holds %q, want %q", got, want)
	}

	out, err = p.sync(t, noTerminal())
	if err != nil || strings.Contains(out, "DNS:") || strings.Contains(out, dryRunMessage) {
		t.Errorf("the next sync has something to change: %v\n%s", err, out)
	}
}

// newDomainZoneProject is the DNS project without the zone of its domain, with these keys in dns.infra and these zones.
func newDomainZoneProject(t *testing.T, infra, stated string) (syncProject, dnstest.Fake) {
	t.Helper()
	p, fake := newDNSProject(t)
	fake.RemoveZone(t, "infra.example.com")
	settings := strings.Replace(dnsProject, "zone: infra.example.com, provider: main", "zone: infra.example.com, provider: main"+infra, 1)
	p.write(t, "autark8s.yaml", strings.Replace(settings, "zones: { example.com:", "zones: { "+stated+"example.com:", 1))
	return p, fake
}

// dnsLines are the lines of sync's output that start with prefix, without it.
func dnsLines(out, prefix string) []string {
	var lines []string
	for l := range strings.Lines(out) {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(l), prefix); ok {
			lines = append(lines, rest)
		}
	}
	return lines
}

func TestSyncMakesTheZoneOfTheDomainBeforeTheClustersZone(t *testing.T) {
	clusterZoneOnly := []string{
		"make the zone infra.example.com at main",
		"delegate infra.example.com from example.com at main, to the name servers it is made with",
		"make the zone ci.infra.example.com at main",
		"write k8s.ci.infra.example.com A 203.0.113.6 in ci.infra.example.com",
		"delegate ci.infra.example.com from infra.example.com at main, to the name servers it is made with",
	}
	for name, c := range map[string]struct {
		stated, appZone string
		want            []string
	}{
		"the domain is no app zone": {"", "dev.example.com", append(slices.Clone(clusterZoneOnly),
			"make the zone dev.example.com at main",
			"delegate dev.example.com from example.com at main, to the name servers it is made with",
		)},
		"the domain is an app zone too":                        {"infra.example.com: { provider: main }, ", "infra.example.com", clusterZoneOnly},
		"the domain is an app zone that states its parent too": {"infra.example.com: { provider: main, parent: example.com }, ", "infra.example.com", clusterZoneOnly},
	} {
		t.Run(name, func(t *testing.T) {
			p, fake := newDomainZoneProject(t, ", parent: example.com", c.stated)
			dnstest.Capabilities(t, "fake", "zones")
			p.write(t, "topology/clusters/ci.yaml", strings.Replace(p.read(t, "topology/clusters/ci.yaml"), "app_zones: [dev.example.com]", "app_zones: ["+c.appZone+"]", 1))
			before := zones(t, fake)
			out, err := p.sync(t, noTerminal(), "--verbose")
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if got := dnsLines(out, "dns: would "); !slices.Equal(got, c.want) {
				t.Errorf("the dry run shows\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(c.want, "\n  "))
			}
			if !reflect.DeepEqual(zones(t, fake), before) {
				t.Error("the dry run changed DNS")
			}

			if out, err := p.sync(t, noTerminal(), "--apply"); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			after := zones(t, fake)
			if got := after["example.com"]; !slices.Contains(got, "infra.example.com NS ns1.fake.test,ns2.fake.test") {
				t.Errorf("example.com holds %v", got)
			}
			if got, want := after["infra.example.com"], []string{
				"_autark8s-ns-ci.infra.example.com TXT heritage=autark8s,cluster=ci",
				"_autark8s-zone.infra.example.com TXT heritage=autark8s",
				"ci.infra.example.com NS ns1.fake.test,ns2.fake.test",
			}; !slices.Equal(got, want) {
				t.Errorf("infra.example.com holds %v, want %v", got, want)
			}

			out, err = p.sync(t, noTerminal(), "--verbose")
			if err != nil || len(dnsLines(out, "dns: would ")) > 0 {
				t.Errorf("a second run would change DNS: %v\n%s", err, out)
			}
		})
	}
}

func TestSyncLeavesTheZoneOfTheDomainToTheAdopterWhenItCantMakeIt(t *testing.T) {
	const makeIt = "there is no zone infra.example.com at main: make it there and delegate it from its parent, "
	const orState = makeIt + "or set dns.infra.parent to a zone of dns.zones above it for sync to make it, then run sync again"
	for name, c := range map[string]struct{ infra, stated, appZones, capabilities, want string }{
		"no parent":                                 {"", "", "", "zones", orState},
		"a parent as an app zone only":              {"", "infra.example.com: { provider: main, parent: example.com }, ", "infra.example.com", "zones", orState},
		"a parent and a driver that can't make one": {", parent: example.com", "", "", "", makeIt + "then run sync again"},
	} {
		t.Run(name, func(t *testing.T) {
			p, fake := newDomainZoneProject(t, c.infra, c.stated)
			dnstest.Capabilities(t, "fake", c.capabilities)
			p.write(t, "topology/clusters/ci.yaml", strings.Replace(p.read(t, "topology/clusters/ci.yaml"), "app_zones: [dev.example.com]", "app_zones: ["+c.appZones+"]", 1))
			before := zones(t, fake)
			for _, args := range [][]string{nil, {"--apply"}} {
				out, err := p.sync(t, noTerminal(), args...)
				if err == nil || err.Error() != c.want {
					t.Errorf("%v: got  %v\nwant %s\n%s", args, err, c.want, out)
				}
			}
			if !reflect.DeepEqual(zones(t, fake), before) {
				t.Error("the refused sync changed DNS")
			}
		})
	}
}

// ownDNSTF is a dns.tf in a cluster root that manages the cluster's DNS zone and API record.
const ownDNSTF = `resource "azurerm_dns_zone" "ci" {
	name = "ci.infra.example.com"
}

resource "azurerm_dns_a_record" "api" {
	name      = "k8s"
	zone_name = azurerm_dns_zone.ci.name
}
`

// newOwnDNSTFProject is the DNS project with a dns.tf in ci's OpenTofu root and pre-existing unmarked zones and records.
func newOwnDNSTFProject(t *testing.T) (syncProject, dnstest.Fake) {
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
		},
	} {
		for _, set := range sets {
			fake.Put(t, zone, set)
		}
	}
	p.write(t, "tofu/clusters/ci/dns.tf", ownDNSTF)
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

// TestSyncRefusesDNSTFBesideInfraProvider verifies dry run and --apply refuse before decrypting, calling drivers, writing files, or running OpenTofu.
func TestSyncRefusesDNSTFBesideInfraProvider(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"dry run", nil},
		{"apply", []string{"--apply"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, fake := newOwnDNSTFProject(t)
			p.write(t, "autark8s.yaml", strings.Replace(dnsProject, "driver: fake", "driver: absent", 1))
			beforeFiles := p.files(t)
			beforeZones := zones(t, fake)
			beforeLog := len(fake.Read(t).Log)
			out, err := p.sync(t, noTerminal(), tc.args...)
			if err == nil {
				t.Fatalf("expected refusal, got success:\n%s", out)
			}
			contains(t, err.Error(),
				"tofu/clusters/ci/dns.tf",
				"dns.infra.provider",
				"https://autark8s.org/docs/v0.2/runbooks/move-a-cluster-off-dns-tf/",
				"autark8s cluster tofu ci -- state rm <address>",
				"delete tofu/clusters/ci/dns.tf",
				"unset dns.infra.provider",
			)
			if calls := p.allCalls(t); len(calls) != 0 {
				t.Errorf("ran external tools before refusing: %v", calls)
			}
			if got := fake.Read(t).Log; len(got) != beforeLog {
				t.Errorf("called DNS driver before refusing: %v", got[beforeLog:])
			}
			if p.files(t) != beforeFiles || p.read(t, "tofu/clusters/ci/dns.tf") != ownDNSTF || !reflect.DeepEqual(zones(t, fake), beforeZones) {
				t.Error("refused sync modified files, dns.tf, or DNS")
			}
		})
	}
}

// TestSyncRepoOnlyModesRefuseDNSTFBesideInfraProvider verifies --files-only and --check refuse without modifying files.
func TestSyncRepoOnlyModesRefuseDNSTFBesideInfraProvider(t *testing.T) {
	for _, mode := range []string{"--files-only", "--check"} {
		t.Run(mode, func(t *testing.T) {
			p, fake := newOwnDNSTFProject(t)
			p.write(t, "autark8s.yaml", strings.Replace(dnsProject, "driver: fake", "driver: absent", 1))
			beforeFiles := p.files(t)
			beforeLog := len(fake.Read(t).Log)
			out, err := p.sync(t, noTerminal(), mode)
			if err == nil {
				t.Fatalf("%s accepted dns.tf alongside dns.infra.provider:\n%s", mode, out)
			}
			contains(t, err.Error(),
				"tofu/clusters/ci/dns.tf",
				"dns.infra.provider",
				"https://autark8s.org/docs/v0.2/runbooks/move-a-cluster-off-dns-tf/",
				"autark8s cluster tofu ci -- state rm <address>",
				"delete tofu/clusters/ci/dns.tf",
				"unset dns.infra.provider",
			)
			if calls := p.allCalls(t); len(calls) != 0 {
				t.Errorf("%s ran external tools before refusing: %v", mode, calls)
			}
			if got := fake.Read(t).Log; len(got) != beforeLog {
				t.Errorf("%s called DNS driver before refusing: %v", mode, got[beforeLog:])
			}
			if p.files(t) != beforeFiles || p.read(t, "tofu/clusters/ci/dns.tf") != ownDNSTF {
				t.Errorf("%s modified project files or dns.tf", mode)
			}
		})
	}
}

// TestSyncAdoptsUnmarkedRecordWithoutV01OwnershipNote verifies unmarked record adoption and OpenTofu planning without v0.1 ownership notes.
func TestSyncAdoptsUnmarkedRecordWithoutV01OwnershipNote(t *testing.T) {
	p, fake := newDNSProject(t)
	dnstest.Capabilities(t, "fake", "zones")
	fake.AddZone(t, "ci.infra.example.com")
	const legacyTXT = "heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana"
	fake.Put(t, "ci.infra.example.com", &adiv1.RecordSet{Name: "k8s.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"203.0.113.6"}})
	fake.Put(t, "ci.infra.example.com", &adiv1.RecordSet{Name: "grafana.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}})
	fake.Put(t, "ci.infra.example.com", &adiv1.RecordSet{Name: "a-grafana.ci.infra.example.com", Type: "TXT", Ttl: 300, Values: []string{legacyTXT}})

	out, err := p.sync(t, noTerminal(), "--verbose")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out,
		"dns: the zone ci.infra.example.com exists and autark8s didn't make it: it writes its records there, and never deletes the zone",
		"dns: would mark k8s.ci.infra.example.com A 203.0.113.6 in ci.infra.example.com as the cluster ci's: it exists, unmarked",
		"THE PLAN",
	)
	if strings.Contains(out, "external-dns's ownership") {
		t.Errorf("printed v0.1 external-dns ownership note:\n%s", out)
	}
	if strings.Contains(out, "would write k8s.ci.infra.example.com") || strings.Contains(out, "would delete k8s.ci.infra.example.com") {
		t.Errorf("recreated or deleted matching unmarked API record:\n%s", out)
	}
	if !slices.Contains(p.calls(t), "tofu:plan") {
		t.Errorf("did not plan OpenTofu in the same run: %v", p.calls(t))
	}

	out, err = p.sync(t, noTerminal(), "--apply")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(out, "external-dns's ownership") {
		t.Errorf("apply printed v0.1 external-dns ownership note:\n%s", out)
	}
	got := fake.Sets(t, "ci.infra.example.com")
	if !slices.Contains(got, "_autark8s-a-k8s.ci.infra.example.com TXT heritage=autark8s,cluster=ci") ||
		!slices.Contains(got, "a-grafana.ci.infra.example.com TXT "+legacyTXT) {
		t.Errorf("ci.infra.example.com holds %v", got)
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
	const vars = "kubernetes/ci/cluster-vars.yaml"
	p.write(t, vars, p.read(t, vars)+"  CLUSTER_ISSUER: letsencrypt-dns01\n")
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

func TestSyncMakesNoDNSFromAFaultyVSwitch(t *testing.T) {
	const file = "topology/vswitches/main.yaml"
	for name, c := range map[string]struct{ vlan, subnet string }{
		"a VLAN in another form":         {"4e3", "192.0.2.0"},
		"a subnet that is not a network": {"4000", "192.0.2.3"},
	} {
		t.Run(name, func(t *testing.T) {
			p, fake := newDNSProject(t)
			dnstest.Capabilities(t, "fake", "zones")
			p.write(t, file, "name: main\nvlan: "+c.vlan+"\nsubnets:\n  - { ip: \""+c.subnet+"\", mask: 29, gateway: \"192.0.2.1\" }\nclusters:\n  ci: { addresses: [{ ip: \"192.0.2.4\", prefix: 32 }] }\n")
			out, err := p.sync(t, noTerminal(), "--apply")
			if err == nil || !strings.HasPrefix(err.Error(), file+": ") || len(p.allCalls(t)) > 0 {
				t.Errorf("got %v, ran %v, want a refusal that names %s and no tool\n%s", err, p.allCalls(t), file, out)
			}
			if fake.Read(t).Zones["ci.infra.example.com"] != nil {
				t.Error("the refused sync made a zone")
			}
		})
	}
}

func TestSyncRendersTheBridgeForAProviderWithItsWriterFile(t *testing.T) {
	p, _ := newDNSProject(t)
	dnstest.Capabilities(t, "fake", "zones")
	out, err := p.sync(t, noTerminal(), "--files-only")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "dns: no external-dns or DNS-01 solver for main: run `autark8s cluster dns writer add ci main`")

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
	p.write(t, "topology/clusters/ci.yaml", topologytest.Cluster(t, "name: ci\nid: 7\napi_hostname: k8s.ci.infra.example.com\ntelemetry: { signals: [metrics, logs, audit] }\ncertificates: { issuers: [letsencrypt-dns01] }\n"+
		"node_pools:\n  controlplane:\n    role: controlplane\n    nodes:\n      "+noDisk+"\n"))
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

func TestSyncDoesNotServeAZoneOfTheDomainItOnlyMakes(t *testing.T) {
	p, _ := newDomainZoneProject(t, ", parent: example.com", "")
	dnstest.Capabilities(t, "fake", "zones")
	p.write(t, "kubernetes/ci/controllers/dns-main.sops.yaml", "apiVersion: v1\nkind: Secret\n")
	p.write(t, "kubernetes/ci/configs/kustomization.yaml", "kind: Kustomization\nresources: []\n")
	if out, err := p.sync(t, noTerminal(), "--files-only"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	bridge := p.read(t, "kubernetes/ci/controllers/generated/bridge.yaml")
	contains(t, bridge, "- ci.infra.example.com\n", "- dev.example.com\n")
	if strings.Contains(bridge, "- infra.example.com\n") {
		t.Errorf("the cluster's bridge serves the zone of the domain:\n%s", bridge)
	}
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
const v01Settings = `observability: { ingest: { url: https://ingest.example.com/acme } }
repo: { url: "ssh://git@github.com/o/p" }
dns: { infra: { zone: infra.example.com } }
certificates: { issuers: { letsencrypt-dns01: { acme: { server: https://acme-v02.api.letsencrypt.org/directory, email: admin@example.com, challenge: dns01 } } } }
`

func TestSyncLeavesDNSTFAndItsStateAloneWhenTheProjectStatesNoProvider(t *testing.T) {
	p, fake := newOwnDNSTFProject(t)
	p.write(t, "autark8s.yaml", v01Settings)
	p.write(t, "topology/clusters/ci.yaml", topologytest.Cluster(t, "name: ci\nid: 7\napi_hostname: k8s.ci.infra.example.com\ntelemetry: { signals: [metrics, logs, audit] }\nnode_pools:\n  controlplane:\n    role: controlplane\n    nodes:\n      "+noDisk+"\n"))
	before := zones(t, fake)
	out, err := p.sync(t, noTerminal(), "--apply")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(out, "take ci off") || slices.Contains(p.calls(t), "tofu:state-rm") || p.read(t, "tofu/clusters/ci/dns.tf") != ownDNSTF {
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
	p, _ := newOwnDNSTFProject(t)
	p.write(t, "autark8s.yaml", strings.Replace(dnsProject, "infra: { zone: infra.example.com, provider: main }", "infra: { zone: infra.example.com }", 1))
	out, err := p.sync(t, noTerminal(), "--apply")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(out, "take ci off") || slices.Contains(p.calls(t), "tofu:state-rm") || p.read(t, "tofu/clusters/ci/dns.tf") != ownDNSTF {
		t.Errorf("the run took the cluster off dns.tf: ran %v\n%s", p.calls(t), out)
	}
	if !strings.Contains(out, "dns: no dns.infra.provider: tofu/clusters/ci/dns.tf makes k8s.ci.infra.example.com A 203.0.113.6\n") {
		t.Errorf("sync doesn't say dns.tf is left because no dns.infra.provider is stated:\n%s", out)
	}
	contains(t, out, "dns: done: mark dev.example.com NS", "waiting for OpenTofu's plan of ci\n")
	if !slices.Contains(p.calls(t), "tofu:plan") {
		t.Errorf("did not plan OpenTofu when keeping dns.tf without dns.infra.provider: %v", p.calls(t))
	}
}

func obsoleteRecord(t *testing.T, fake dnstest.Fake, name string) {
	t.Helper()
	const zone = "ci.infra.example.com"
	fake.Put(t, zone, &adiv1.RecordSet{Name: name + "." + zone, Type: "A", Ttl: 300, Values: []string{"198.51.100.7"}})
	fake.Put(t, zone, &adiv1.RecordSet{Name: "_autark8s-a-" + name + "." + zone, Type: "TXT", Ttl: 300, Values: []string{"heritage=autark8s,cluster=ci"}})
}

func TestTheMachinesHoldADeleteUntilTheNextSync(t *testing.T) {
	const zone = "ci.infra.example.com"
	p, fake := newDNSProject(t)
	dnstest.Capabilities(t, "fake", "zones")
	fake.AddZone(t, zone)
	obsoleteRecord(t, fake, "old")
	old := fake.Sets(t, zone)
	p.setNode(t, oneDisk)
	p.answer(t, "plan", "2")
	p.answer(t, "apply", "1")
	out, err := p.sync(t, noTerminal(), "--apply")
	if err == nil || !strings.Contains(err.Error(), "tofu apply") {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, " 3. FAILED   Machines\n", " 4. held     DNS: DELETE old.ci.infra.example.com A 198.51.100.7 from ci.infra.example.com at main, by 3\n", "Commit the files, and push them once the machines are made: Flux applies what is pushed.")
	want := []string{"_autark8s-a-api." + zone + " TXT heritage=autark8s,cluster=ci", "api." + zone + " A 203.0.113.6"}
	both := append(slices.Clone(want), old...)
	slices.Sort(both)
	if got := fake.Sets(t, zone); !slices.Equal(got, both) {
		t.Fatalf("after failed apply: %q, want %q", got, both)
	}
	p.answer(t, "apply", "0")
	out, err = p.sync(t, noTerminal(), "--apply")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "ci: 2 changes\n\n 1. Machines", " 2. DNS: DELETE old.ci.infra.example.com A 198.51.100.7 from ci.infra.example.com at main    after 1")
	if got := fake.Sets(t, zone); !slices.Equal(got, want) {
		t.Errorf("after retry: %q, want %q", got, want)
	}
}

func TestAFailedDeleteDoesNotHoldAnotherAfterCreatingFiles(t *testing.T) {
	const zone = "ci.infra.example.com"
	p, fake := newDNSProject(t)
	dnstest.Capabilities(t, "fake", "zones")
	fake.AddZone(t, zone)
	p.setNode(t, oneDisk)
	p.write(t, "topology/clusters/ci.yaml", p.read(t, "topology/clusters/ci.yaml")+"certificates: { issuers: [letsencrypt-dns01] }\n")
	p.write(t, "kubernetes/ci/controllers/dns-main.sops.yaml", "apiVersion: v1\nkind: Secret\n")
	p.write(t, "kubernetes/ci/configs/kustomization.yaml", "kind: Kustomization\nresources: []\n")
	obsoleteRecord(t, fake, "first")
	obsoleteRecord(t, fake, "second")
	state := fake.Read(t)
	state.Refuse = []string{"_autark8s-a-first." + zone + " TXT"}
	fake.Write(t, state)
	out, err := p.sync(t, noTerminal(), "--apply")
	if err == nil || !strings.Contains(err.Error(), "the fake refuses "+state.Refuse[0]) {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, p.read(t, "kubernetes/ci/controllers/adi-bridge-tsig.sops.yaml"), "ENC[stub]")
	contains(t, out, "created "+syncedFolder+"storage-classes.yaml", "ci: 3 of 4 changes done", " 3. FAILED   DNS: DELETE first."+zone+" A 198.51.100.7 from "+zone+" at main\n", " 4. done     DNS: DELETE second."+zone+" A 198.51.100.7 from "+zone+" at main\n")
	want := []string{"_autark8s-a-api." + zone + " TXT heritage=autark8s,cluster=ci", "_autark8s-a-first." + zone + " TXT heritage=autark8s,cluster=ci", "api." + zone + " A 203.0.113.6"}
	if got := fake.Sets(t, zone); !slices.Equal(got, want) {
		t.Errorf("after marker failure: %q, want %q", got, want)
	}
	out, err = p.sync(t, noTerminal())
	if err != nil {
		t.Fatal(err)
	}
	contains(t, out, "ci: 1 change\n\n 1. DNS: delete the marker of first."+zone+" A, which is gone, from "+zone+" at main\n")
}
