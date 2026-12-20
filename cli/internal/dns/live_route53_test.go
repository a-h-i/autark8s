// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// TestLiveRoute53 takes a cluster off the dns.tf v0.1's cluster add wrote, at Route 53, with the autark8s command and the
// real OpenTofu: the cluster's zone, made beforehand and delegated, holds dns.tf's API record and a record v0.1's
// external-dns wrote. cluster sync marks what exists, notes the record's ownership record and leaves it, removes the
// API record from the state and deletes dns.tf; the zone keeps its name servers and answers as before, and a second sync
// changes nothing.
func TestLiveRoute53(t *testing.T) {
	if os.Getenv("AUTARK8S_DNS_LIVE_ROUTE53") != "1" {
		t.Skip("AUTARK8S_DNS_LIVE_ROUTE53=1 runs it against Route 53")
	}
	region := need(t, "AWS_REGION")
	settings := map[string]any{"region": region}
	credentials := map[string]string{"role_arn": need(t, "AWS_ROLE_ARN"), "web_identity_token_file": need(t, "AWS_WEB_IDENTITY_TOKEN_FILE")}
	env, err := tool.For(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parent := fmt.Sprintf("adi-live-%s-%s.test", time.Now().UTC().Format("20060102-150405"), strings.ToLower(rand.Text()[:12]))
	infra := "ci." + parent

	raw := rawDriver(t, env, "route53", settings, credentials)
	raw.ensure(t, parent)
	t.Cleanup(func() { raw.delete(t, infra, parent) })
	raw.ensure(t, infra)
	nameServers := raw.zoneNameServers(t, infra)
	raw.put(t, parent, &adiv1.RecordSet{Name: infra, Type: "NS", Ttl: 300, Values: nameServers})
	raw.put(t, infra, &adiv1.RecordSet{Name: "grafana." + infra, Type: "A", Ttl: 300, Values: []string{"192.0.2.11"}})
	raw.put(t, infra, &adiv1.RecordSet{Name: "a-grafana." + infra, Type: "TXT", Ttl: 300, Values: []string{"heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana"}})

	dnsTF := fmt.Sprintf(`# This file is the root's DNS: replace it to use another DNS provider.

data "aws_route53_zone" "cluster" {
	name = %[1]q
}

provider "aws" {
	region = %[2]q
}

locals {
	records = [{ name = "k8s.%[1]s", type = "A", ttl = 300, value = "203.0.113.6" }]
}

resource "aws_route53_record" "cluster" {
	for_each = { for r in local.records : "${r.name} ${r.type}" => r... }

	zone_id = data.aws_route53_zone.cluster.zone_id
	name    = each.value[0].name
	type    = each.value[0].type
	ttl     = each.value[0].ttl
	records = sort([for r in each.value : r.value])
}
`, infra, region)
	credentialsJSON, err := json.Marshal(credentials)
	if err != nil {
		t.Fatal(err)
	}
	p := newCommandProject(t,
		fmt.Sprintf("observability: { base_remote_url: https://ingest.example.com/acme }\nrepo: { url: \"ssh://git@github.com/o/p\" }\n"+
			"dns: { infra: { zone: %[1]s, provider: route53 },\n"+
			"providers: { route53: { driver: route53, credentials: dns/route53.sops.yaml, settings: { region: %[2]q } } },\n"+
			"zones: { %[1]s: { provider: route53 } } }\n", parent, region),
		"k8s."+infra, "", string(credentialsJSON),
		map[string]string{
			"versions.tf": "terraform {\n  required_providers {\n    aws = { source = \"hashicorp/aws\" }\n  }\n}\n",
			"dns.tf":      dnsTF,
		})
	p.mustRun(t, "cluster", "tofu", "ci", "--", "init", "-input=false")
	p.mustRun(t, "cluster", "tofu", "ci", "--", "apply", "-auto-approve", "-input=false")
	held := p.state(t)
	sets := map[string][]string{infra: raw.sets(t, infra), parent: raw.sets(t, parent)}

	out := p.mustRun(t, "cluster", "sync", "ci")
	t.Log(out)
	for _, want := range []string{
		"dns: would mark k8s." + infra + " A 203.0.113.6 in " + infra + " as the cluster ci's: it exists, unmarked",
		"dns: would mark " + infra + " NS ",
		"dns: 1 TXT set in " + infra + " holds external-dns's ownership of the cluster ci, such as a-grafana." + infra + ": ",
		"  would remove aws_route53_record.cluster[\"k8s." + infra + " A\"] from the state: id ",
		"  would delete tofu/clusters/ci/dns.tf\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the dry run lacks %q", want)
		}
	}
	if got := p.state(t); !slices.Equal(got, held) || !p.hasDNSTF(t) {
		t.Fatalf("the dry run changed the state or dns.tf: %v", got)
	}
	for zone, want := range sets {
		if got := raw.sets(t, zone); !slices.Equal(got, want) {
			t.Fatalf("the dry run changed %s: %v, was %v", zone, got, want)
		}
	}

	out = p.mustRun(t, "cluster", "sync", "ci", "--apply")
	t.Log(out)
	if strings.Contains(out, "No changes.") || strings.Contains(out, "Plan: ") || !strings.Contains(out, "run `autark8s cluster sync ci` again for OpenTofu's plan") {
		t.Errorf("the takeover ran OpenTofu's plan, or doesn't say to run sync again for it:\n%s", out)
	}
	if got := p.state(t); slices.ContainsFunc(got, func(a string) bool { return strings.HasPrefix(a, "aws_route53_record.") }) {
		t.Errorf("the state still holds %v", got)
	}
	if p.hasDNSTF(t) {
		t.Error("dns.tf is still there")
	}
	infraSets := strings.Join(raw.sets(t, infra), "\n")
	for _, want := range []string{
		"_autark8s-a-k8s." + infra + " TXT heritage=autark8s,cluster=ci",
		"a-grafana." + infra + " TXT heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana",
		"k8s." + infra + " A 203.0.113.6",
	} {
		if !strings.Contains(infraSets, want) {
			t.Errorf("%s lacks %q:\n%s", infra, want, infraSets)
		}
	}
	if got := raw.zoneNameServers(t, infra); !slices.Equal(got, nameServers) {
		t.Errorf("%s's name servers changed: %q → %q", infra, nameServers, got)
	}
	if got := askZone(t, nameServers, "k8s."+infra); !slices.Equal(got, []string{"203.0.113.6"}) {
		t.Errorf("%s's name servers answer k8s.%s with %v", infra, infra, got)
	}

	if out := p.mustRun(t, "cluster", "sync", "ci"); !strings.Contains(out, "No changes.") || !strings.Contains(out, "ci matches its topology") {
		t.Errorf("a second sync would change something:\n%s", out)
	}
	if strings.Contains(infraSets, "-owner.") {
		t.Errorf("the takeover wrote an ownership record:\n%s", infraSets)
	}
}

// delete removes the zones, children first.
func (r raw) delete(t *testing.T, zones ...string) {
	ctx := context.WithoutCancel(context.Background())
	for _, zone := range zones {
		if _, err := r.client.ZoneDelete(ctx, &adiv1.ZoneDeleteRequest{Provider: r.account, Zone: zone}); err != nil {
			t.Errorf("deleting %s: %v", zone, err)
		}
	}
}
