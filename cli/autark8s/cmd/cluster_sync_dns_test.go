// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
)

const dnsProject = `observability: { base_remote_url: https://ingest.example.com/acme }
repo: { url: "ssh://git@github.com/o/p" }
dns: { infra: { zone: infra.example.com, provider: main },
providers: { main: { driver: fake, credentials: dns/main.sops.yaml, image: registry.example.com/adi-driver-fake } },
zones: { example.com: { provider: main }, dev.example.com: { provider: main, parent: example.com } } }
`

// newDNSProject is the sync project with DNS at the fake driver, whose credentials sops gives.
func newDNSProject(t *testing.T) (syncProject, dnstest.Fake) {
	t.Helper()
	p := newSyncProject(t, noDisk)
	fake := dnstest.Install(t, "fake")
	fake.AddZone(t, "infra.example.com")
	fake.AddZone(t, "example.com")
	stubTool(t, "sops", "#!/bin/sh\necho sops >>"+p.answers+"/calls\n"+
		"case \"$*\" in *encrypt*) cat ;; *json*) printf '{\"token\":\""+dnstest.Credential+"\"}' ;; *) printf eA== ;; esac\n")
	p.write(t, "autark8s.yaml", dnsProject)
	p.write(t, "topology/hosts/h6.yaml", "address: 203.0.113.6\n"+p.read(t, "topology/hosts/h6.yaml"))
	p.write(t, "topology/clusters/ci.yaml", "name: ci\nid: 7\napi_hostname: k8s.ci.infra.example.com\n"+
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

func TestSyncRefusesAClusterWhoseRootStillMakesItsDNS(t *testing.T) {
	p, fake := newDNSProject(t)
	dnstest.Capabilities(t, "fake", "zones")
	p.write(t, "tofu/clusters/ci/dns.tf", "# made by cluster add --dns\n")
	for _, args := range [][]string{nil, {"--apply"}, {"--check"}} {
		out, err := p.sync(t, noTerminal(), args...)
		if err == nil || !strings.Contains(err.Error(), "tofu/clusters/ci/dns.tf makes ci's DNS") {
			t.Errorf("%v: got %v\n%s", args, err, out)
		}
	}
	if fake.Read(t).Zones["ci.infra.example.com"] != nil {
		t.Error("sync made the zone")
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
	contains(t, p.read(t, "kubernetes/ci/configs/generated/clusterissuer-patch.yaml"), "dnsZones:\n        - ci.infra.example.com\n")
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
