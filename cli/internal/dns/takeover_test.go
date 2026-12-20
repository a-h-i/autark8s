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
	if !strings.Contains(out, "removed terraform_data.zone from the state: id ") || !strings.Contains(out, "deleted tofu/clusters/ci/dns.tf") {
		t.Errorf("the apply:\n%s", out)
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

	if out := p.mustRun(t, "cluster", "sync", "ci"); !strings.Contains(out, "ci matches its topology") {
		t.Errorf("a second sync would change something:\n%s", out)
	}
}
