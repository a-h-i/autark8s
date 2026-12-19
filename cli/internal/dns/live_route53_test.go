// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// TestLiveRoute53 runs the takeover against Route 53: v0.1's cluster-add shape and external-dns left the API record and
// a route record in the parent zone, each with v0.1's ownership TXT owned by ci. A sync makes the child zone
// ci.<parent>, copies the records into it before its delegation, and writes their v0.2 ownership records.
func TestLiveRoute53(t *testing.T) {
	if os.Getenv("AUTARK8S_DNS_LIVE_ROUTE53") != "1" {
		t.Skip("AUTARK8S_DNS_LIVE_ROUTE53=1 runs it against Route 53")
	}
	settings := map[string]any{"region": need(t, "AWS_REGION")}
	credentials := map[string]string{"role_arn": need(t, "AWS_ROLE_ARN"), "web_identity_token_file": need(t, "AWS_WEB_IDENTITY_TOKEN_FILE")}
	env, err := tool.For(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parent := fmt.Sprintf("adi-live-%s-%s.test", time.Now().UTC().Format("20060102-150405"), strings.ToLower(rand.Text()[:12]))
	infra := "ci." + parent

	raw := rawDriver(t, env, "route53", settings, credentials)
	ctx := context.Background()
	raw.ensure(t, parent)
	t.Cleanup(func() { raw.delete(t, infra, parent) })
	for _, set := range []*adiv1.RecordSet{
		{Name: "k8s." + infra, Type: "A", Ttl: 300, Values: []string{"192.0.2.10"}},
		{Name: "a-k8s." + infra, Type: "TXT", Ttl: 300, Values: []string{"heritage=external-dns,external-dns/owner=ci"}},
		{Name: "grafana." + infra, Type: "A", Ttl: 300, Values: []string{"192.0.2.11"}},
		{Name: "a-grafana." + infra, Type: "TXT", Ttl: 300, Values: []string{"heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana"}},
	} {
		raw.put(t, parent, set)
	}

	d := project.DNS{
		Providers: map[string]project.DNSProvider{"route53": {Driver: "route53", Settings: settings, Credentials: "dns/route53.sops.yaml"}},
		Zones:     map[string]project.DNSZone{parent: {Provider: "route53"}},
	}
	d.Infra.Zone, d.Infra.Provider = parent, "route53"
	c := topology.Cluster{Name: "ci", APIHostname: "k8s." + infra, Nodes: []topology.Node{{Name: "cp", Host: "h1", ControlPlane: true}}}

	sync := func() dns.Plan {
		t.Helper()
		drivers, err := dns.OpenAll(ctx, env, d, c)
		if err != nil {
			t.Fatal(err)
		}
		drivers["route53"].Login(credentials)
		wanted, err := dns.Want(d, c, func(string) (string, error) { return "192.0.2.10", nil }, func(p, cap string) bool { return drivers[p].Has(cap) })
		if err != nil {
			t.Fatal(err)
		}
		plan, err := dns.NewPlan(ctx, wanted, drivers)
		if err != nil {
			t.Fatal(err)
		}
		return plan
	}
	var out bytes.Buffer
	if err := sync().Apply(ctx, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	t.Log(out.String())

	sets := strings.Join(raw.sets(t, infra), "\n")
	for _, want := range []string{
		"_autark8s-a-k8s." + infra + " TXT heritage=autark8s,cluster=ci",
		"_a-owner.grafana." + infra + " TXT heritage=external-dns,external-dns/owner=ci-route53,external-dns/resource=httproute/obs/grafana",
		"grafana." + infra + " A 192.0.2.11",
		"k8s." + infra + " A 192.0.2.10",
	} {
		if !strings.Contains(sets, want) {
			t.Errorf("%s lacks %q:\n%s", infra, want, sets)
		}
	}
	if parentSets := strings.Join(raw.sets(t, parent), "\n"); !strings.Contains(parentSets, infra+" NS ") {
		t.Errorf("%s holds no delegation of %s:\n%s", parent, infra, parentSets)
	}
	if plan := sync(); !plan.Empty() {
		var again bytes.Buffer
		plan.Print(&again)
		t.Errorf("a second sync would change:\n%s", again.String())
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
