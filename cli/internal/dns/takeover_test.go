// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns_test

import (
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
)

// fakeTakeoverDNSTF stands in for a dns.tf with OpenTofu's own resources: a zone, a record per name, and the moved block
// that once brought the zone out of the cluster's module.
const fakeTakeoverDNSTF = `locals {
	records = { "k8s.ci.infra.example.com A" = "203.0.113.6" }
}

resource "terraform_data" "zone" {
	input = "ci.infra.example.com"
}

resource "terraform_data" "record" {
	for_each = local.records
	input    = each.value
}

moved {
	from = module.cluster.terraform_data.zone
	to   = terraform_data.zone
}
`

// TestSyncTakesAClusterOffDNSTFWithOpenTofu runs the takeover with the autark8s command and the real OpenTofu, on the
// fake driver: the dry run changes nothing, the apply leaves the state with only what dns.tf didn't declare, and a
// second sync changes nothing.
func TestSyncTakesAClusterOffDNSTFWithOpenTofu(t *testing.T) {
	fake := dnstest.Install(t, "fake")
	dnstest.Capabilities(t, "fake", "zones")
	for _, zone := range []string{"infra.example.com", "ci.infra.example.com"} {
		fake.AddZone(t, zone)
	}
	fake.Put(t, "infra.example.com", &adiv1.RecordSet{Name: "ci.infra.example.com", Type: "NS", Ttl: 300, Values: []string{"ns1.fake.test", "ns2.fake.test"}})
	for _, set := range []*adiv1.RecordSet{
		{Name: "k8s.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"203.0.113.6"}},
		{Name: "grafana.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}},
		{Name: "a-grafana.ci.infra.example.com", Type: "TXT", Ttl: 300, Values: []string{"heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana"}},
	} {
		fake.Put(t, "ci.infra.example.com", set)
	}
	p := newCommandProject(t,
		"observability: { base_remote_url: https://ingest.example.com/acme }\nrepo: { url: \"ssh://git@github.com/o/p\" }\n"+
			"dns: { infra: { zone: infra.example.com, provider: main },\nproviders: { main: { driver: fake, credentials: dns/main.sops.yaml } } }\n",
		"k8s.ci.infra.example.com", "", `{"token":"`+dnstest.Credential+`"}`,
		map[string]string{"main.tf": "resource \"terraform_data\" \"vm\" {\n  input = \"cp-1\"\n}\n", "dns.tf": fakeTakeoverDNSTF})
	p.mustRun(t, "cluster", "tofu", "ci", "--", "apply", "-auto-approve", "-input=false")
	before := p.state(t)
	sets := fake.Read(t).Zones

	out := p.mustRun(t, "cluster", "sync", "ci")
	for _, want := range []*regexp.Regexp{
		regexp.MustCompile(`dns: would mark k8s\.ci\.infra\.example\.com A 203\.0\.113\.6 in ci\.infra\.example\.com as the cluster ci's`),
		regexp.MustCompile(`dns: would write _a-owner\.grafana\.ci\.infra\.example\.com TXT in ci\.infra\.example\.com`),
		regexp.MustCompile(`\n  would remove terraform_data\.zone from the state: id [0-9a-f-]{36}\n`),
		regexp.MustCompile(`\n  would remove terraform_data\.record\["k8s\.ci\.infra\.example\.com A"\] from the state: id [0-9a-f-]{36}\n`),
		regexp.MustCompile(`\n  would delete tofu/clusters/ci/dns\.tf\n`),
		regexp.MustCompile("\nOpenTofu's plan for ci comes with the sync after the takeover\n"),
	} {
		if !want.MatchString(out) {
			t.Errorf("the dry run lacks %s:\n%s", want, out)
		}
	}
	if strings.Contains(out, "module.cluster") {
		t.Errorf("the dry run names an address the state doesn't hold:\n%s", out)
	}
	if got := p.state(t); !slices.Equal(got, before) || !p.hasDNSTF(t) || !reflect.DeepEqual(fake.Read(t).Zones, sets) {
		t.Fatalf("the dry run changed something: the state holds %v", got)
	}

	out = p.mustRun(t, "cluster", "sync", "ci", "--apply")
	if !strings.Contains(out, "removed terraform_data.zone from the state: id ") || !strings.Contains(out, "deleted tofu/clusters/ci/dns.tf") ||
		!strings.Contains(out, "run `autark8s cluster sync ci` again for OpenTofu's plan") {
		t.Errorf("the apply:\n%s", out)
	}
	if strings.Contains(out, "No changes.") || strings.Contains(out, "Plan: ") {
		t.Errorf("the takeover ran OpenTofu's plan:\n%s", out)
	}
	if got := p.state(t); !slices.Equal(got, []string{"terraform_data.vm"}) {
		t.Errorf("the state holds %v", got)
	}
	if p.hasDNSTF(t) {
		t.Error("dns.tf is still there")
	}
	if got := strings.Join(fake.Sets(t, "ci.infra.example.com"), "\n"); !strings.Contains(got, "_autark8s-a-k8s.ci.infra.example.com TXT") ||
		!strings.Contains(got, "_a-owner.grafana.ci.infra.example.com TXT heritage=external-dns,external-dns/owner=ci-main") {
		t.Errorf("ci.infra.example.com holds:\n%s", got)
	}

	// The sync after the takeover plans OpenTofu as any sync does, and the plan is clean.
	if out := p.mustRun(t, "cluster", "sync", "ci"); !strings.Contains(out, "No changes.") || !strings.Contains(out, "ci matches its topology") || strings.Contains(out, "dns: would") {
		t.Errorf("a second sync would change something:\n%s", out)
	}
}

// newFakeTakeoverProject is a project on the fake driver whose cluster's root holds a VM, files, and the state they made.
func newFakeTakeoverProject(t *testing.T, files map[string]string) commandProject {
	t.Helper()
	fake := dnstest.Install(t, "fake")
	dnstest.Capabilities(t, "fake", "zones")
	for _, zone := range []string{"infra.example.com", "ci.infra.example.com"} {
		fake.AddZone(t, zone)
	}
	fake.Put(t, "infra.example.com", &adiv1.RecordSet{Name: "ci.infra.example.com", Type: "NS", Ttl: 300, Values: []string{"ns1.fake.test", "ns2.fake.test"}})
	fake.Put(t, "ci.infra.example.com", &adiv1.RecordSet{Name: "k8s.ci.infra.example.com", Type: "A", Ttl: 300, Values: []string{"203.0.113.6"}})
	root := map[string]string{"main.tf": "resource \"terraform_data\" \"vm\" {\n  input = \"cp-1\"\n}\n"}
	for name, content := range files {
		root[name] = content
	}
	p := newCommandProject(t,
		"observability: { base_remote_url: https://ingest.example.com/acme }\nrepo: { url: \"ssh://git@github.com/o/p\" }\n"+
			"dns: { infra: { zone: infra.example.com, provider: main },\nproviders: { main: { driver: fake, credentials: dns/main.sops.yaml } } }\n",
		"k8s.ci.infra.example.com", "", `{"token":"`+dnstest.Credential+`"}`, root)
	p.mustRun(t, "cluster", "tofu", "ci", "--", "init", "-input=false")
	p.mustRun(t, "cluster", "tofu", "ci", "--", "apply", "-auto-approve", "-input=false")
	return p
}

// TestSyncStopsOnAMoveTheStateHasNotTakenWithOpenTofu: a state that still holds a moved block's from stops the
// takeover before anything changes, and once the move is applied as the run says, the takeover goes through.
func TestSyncStopsOnAMoveTheStateHasNotTakenWithOpenTofu(t *testing.T) {
	p := newFakeTakeoverProject(t, map[string]string{
		"cluster.tf": "module \"cluster\" {\n  source = \"./m\"\n}\n",
		"m/main.tf":  "resource \"terraform_data\" \"zone\" {\n  input = \"ci.infra.example.com\"\n}\n",
	})
	// dns.tf takes the zone out of the module, and nothing has applied the move.
	writeLiveFile(t, p.root, "tofu/clusters/ci/m/main.tf", "")
	writeLiveFile(t, p.root, "tofu/clusters/ci/dns.tf", "resource \"terraform_data\" \"zone\" {\n  input = \"ci.infra.example.com\"\n}\n\n"+
		"moved {\n  from = module.cluster.terraform_data.zone\n  to   = terraform_data.zone\n}\n")
	before := p.state(t)

	for _, args := range [][]string{{"cluster", "sync", "ci"}, {"cluster", "sync", "ci", "--apply"}} {
		out, err := p.run(t, args...)
		if err == nil || !strings.Contains(out, "tofu/clusters/ci/dns.tf:5: the state holds module.cluster.terraform_data.zone, which it moves to terraform_data.zone") ||
			!strings.Contains(out, "`autark8s cluster tofu ci -- apply`") {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if strings.Contains(out, "would remove") {
			t.Errorf("%v shows a takeover it can't do:\n%s", args, out)
		}
	}
	if got := p.state(t); !slices.Equal(got, before) || !p.hasDNSTF(t) {
		t.Fatalf("the stopped run changed the state or dns.tf: %v", got)
	}

	p.mustRun(t, "cluster", "tofu", "ci", "--", "apply", "-auto-approve", "-input=false")
	out := p.mustRun(t, "cluster", "sync", "ci", "--apply")
	if !strings.Contains(out, "removed terraform_data.zone from the state: id ") {
		t.Errorf("the apply:\n%s", out)
	}
	if got := p.state(t); !slices.Equal(got, []string{"terraform_data.vm"}) || p.hasDNSTF(t) {
		t.Errorf("the state holds %v, dns.tf there: %t", got, p.hasDNSTF(t))
	}
}

// TestAPlanBetweenTheStateRemoveAndDNSTFsDeletionDestroysNothingWithOpenTofu: a run cut after the state rm leaves a
// root whose plan makes dns.tf's resources again and destroys nothing, and the next sync finishes it.
func TestAPlanBetweenTheStateRemoveAndDNSTFsDeletionDestroysNothingWithOpenTofu(t *testing.T) {
	p := newFakeTakeoverProject(t, map[string]string{"dns.tf": fakeTakeoverDNSTF})
	p.mustRun(t, "cluster", "tofu", "ci", "--", "state", "rm", "terraform_data.zone", "terraform_data.record")

	out := p.mustRun(t, "cluster", "tofu", "ci", "--", "plan", "-input=false", "-no-color")
	if !strings.Contains(out, "Plan: 2 to add, 0 to change, 0 to destroy.") {
		t.Fatalf("the plan at the cut:\n%s", out)
	}

	out = p.mustRun(t, "cluster", "sync", "ci", "--apply")
	if strings.Contains(out, "removed ") || !strings.Contains(out, "deleted tofu/clusters/ci/dns.tf") {
		t.Errorf("the run after the cut:\n%s", out)
	}
	if got := p.state(t); !slices.Equal(got, []string{"terraform_data.vm"}) || p.hasDNSTF(t) {
		t.Errorf("the state holds %v, dns.tf there: %t", got, p.hasDNSTF(t))
	}
}
