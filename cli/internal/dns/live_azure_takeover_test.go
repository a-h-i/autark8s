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

// TestLiveAzureTakeover runs the takeover of a zone and records v0.1's dns.tf and external-dns made, against Azure DNS:
// a child zone that exists unmarked, its API record and a seeded external-dns record, each with v0.1's ownership TXT. A
// sync marks the API record, writes the v0.2 ownership record for the seeded record, and leaves the zone as it was.
func TestLiveAzureTakeover(t *testing.T) {
	if os.Getenv("AUTARK8S_DNS_LIVE_AZURE") != "1" {
		t.Skip("AUTARK8S_DNS_LIVE_AZURE=1 runs it against Azure")
	}
	settings := map[string]any{"subscription_id": need(t, "AZURE_SUBSCRIPTION_ID"), "resource_group": need(t, "ADI_AZURE_RESOURCE_GROUP")}
	credentials := map[string]string{
		"tenant_id": need(t, "AZURE_TENANT_ID"), "client_id": need(t, "AZURE_CLIENT_ID"), "federated_token_file": need(t, "AZURE_FEDERATED_TOKEN_FILE"),
	}
	principal := need(t, "ADI_AZURE_PRINCIPAL_ID")
	env, err := tool.For(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parent := fmt.Sprintf("adi-live-%s-%s.invalid", time.Now().UTC().Format("20060102-150405"), strings.ToLower(rand.Text()[:12]))
	infra := "ci." + parent

	raw := rawDriver(t, env, "azure", settings, credentials)
	ctx := context.Background()
	raw.ensure(t, parent)
	t.Cleanup(func() { raw.remove(t, principal, infra, parent) })
	// The zone and its records as dns.tf and v0.1's external-dns left them: the child zone exists, unmarked, and holds the
	// API record and a route record, each with v0.1's ownership TXT owned by ci.
	raw.ensure(t, infra)
	for _, set := range []*adiv1.RecordSet{
		{Name: "k8s." + infra, Type: "A", Ttl: 300, Values: []string{"192.0.2.10"}},
		{Name: "a-k8s." + infra, Type: "TXT", Ttl: 300, Values: []string{"heritage=external-dns,external-dns/owner=ci"}},
		{Name: "grafana." + infra, Type: "A", Ttl: 300, Values: []string{"192.0.2.11"}},
		{Name: "a-grafana." + infra, Type: "TXT", Ttl: 300, Values: []string{"heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana"}},
	} {
		raw.put(t, infra, set)
	}

	d := project.DNS{
		Providers: map[string]project.DNSProvider{"azure": {Driver: "azure", Settings: settings, Credentials: "dns/azure.sops.yaml"}},
		Zones:     map[string]project.DNSZone{parent: {Provider: "azure"}},
	}
	d.Infra.Zone, d.Infra.Provider = parent, "azure"
	c := topology.Cluster{Name: "ci", APIHostname: "k8s." + infra, Nodes: []topology.Node{{Name: "cp", Host: "h1", ControlPlane: true}}}
	c.DNS.Writers = map[string]string{"azure": principal}
	before := raw.zoneNameServers(t, infra)

	sync := func() dns.Plan {
		t.Helper()
		drivers, err := dns.OpenAll(ctx, env, d, c)
		if err != nil {
			t.Fatal(err)
		}
		drivers["azure"].Login(credentials)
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
		"_a-owner.grafana." + infra + " TXT heritage=external-dns,external-dns/owner=ci-azure,external-dns/resource=httproute/obs/grafana",
		"a-grafana." + infra + " TXT heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana",
		"grafana." + infra + " A 192.0.2.11",
	} {
		if !strings.Contains(sets, want) {
			t.Errorf("%s lacks %q:\n%s", infra, want, sets)
		}
	}
	if after := raw.zoneNameServers(t, infra); !equalStrings(after, before) {
		t.Errorf("the zone's name servers changed: %q → %q", before, after)
	}
	if plan := sync(); !plan.Empty() {
		var again bytes.Buffer
		plan.Print(&again)
		t.Errorf("a second sync would change:\n%s", again.String())
	}
}

// ensure makes a zone with the driver, or uses the one that exists.
func (r raw) ensure(t *testing.T, zone string) {
	t.Helper()
	if _, err := r.client.ZoneEnsure(context.Background(), &adiv1.ZoneEnsureRequest{Provider: r.account, Zone: zone}); err != nil {
		t.Fatal(err)
	}
}

// put writes a set in a zone with the driver.
func (r raw) put(t *testing.T, zone string, set *adiv1.RecordSet) {
	t.Helper()
	_, err := r.client.RecordsApply(context.Background(), &adiv1.RecordsApplyRequest{Provider: r.account, Zone: zone,
		Changes: []*adiv1.Change{{Change: &adiv1.Change_Create{Create: set}}}})
	if err != nil {
		t.Fatal(err)
	}
}

// zoneNameServers is a zone's name servers.
func (r raw) zoneNameServers(t *testing.T, zone string) []string {
	t.Helper()
	found, err := r.client.ZoneGet(context.Background(), &adiv1.ZoneGetRequest{Provider: r.account, Zone: zone})
	if err != nil {
		t.Fatal(err)
	}
	return found.GetZone().GetNameServers()
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
