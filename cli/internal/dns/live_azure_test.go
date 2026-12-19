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
	"slices"
	"strings"
	"testing"
	"time"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk/client"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"google.golang.org/protobuf/types/known/structpb"
)

// TestLiveAzure runs what cluster sync does for DNS against Azure DNS, under a parent zone it makes and deletes.
func TestLiveAzure(t *testing.T) {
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
	infra, app := "ci."+parent, "apps."+parent
	d := project.DNS{
		Providers: map[string]project.DNSProvider{"azure": {Driver: "azure", Settings: settings, Credentials: "dns/azure.sops.yaml"}},
		Zones:     map[string]project.DNSZone{parent: {Provider: "azure"}, app: {Provider: "azure", Parent: parent}},
	}
	d.Infra.Zone, d.Infra.Provider = parent, "azure"
	c := topology.Cluster{Name: "ci", APIHostname: "k8s." + infra, Nodes: []topology.Node{{Name: "cp", Host: "h1", ControlPlane: true}}}
	c.DNS.AppZones = []string{app}
	c.DNS.Writers = map[string]string{"azure": principal}

	raw := rawDriver(t, env, "azure", settings, credentials)
	ctx := context.Background()
	if _, err := raw.client.ZoneEnsure(ctx, &adiv1.ZoneEnsureRequest{Provider: raw.account, Zone: parent}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.remove(t, principal, infra, app, parent) })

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
	if plan := sync(); !plan.Empty() {
		var again bytes.Buffer
		plan.Print(&again)
		t.Errorf("a second sync would change:\n%s", again.String())
	}

	parentSets := raw.sets(t, parent)
	for _, zone := range []string{infra, app} {
		if !slices.ContainsFunc(parentSets, func(s string) bool { return strings.HasPrefix(s, zone+" NS ") }) {
			t.Errorf("%s holds no delegation of %s: %v", parent, zone, parentSets)
		}
		list, err := raw.client.WriterGrantList(ctx, &adiv1.WriterGrantListRequest{Provider: raw.account, Zone: zone})
		if err != nil || !slices.ContainsFunc(list.GetGrants(), func(g *adiv1.Grant) bool { return g.GetPrincipal() == principal }) {
			t.Errorf("%s grants %v, %v: want %s", zone, list.GetGrants(), err, principal)
		}
	}
	if sets := raw.sets(t, infra); !slices.Contains(sets, "k8s."+infra+" A 192.0.2.10") {
		t.Errorf("%s holds %v", infra, sets)
	}
}

func need(t *testing.T, name string) string {
	t.Helper()
	v := os.Getenv(name)
	if v == "" {
		t.Fatalf("%s is not set", name)
	}
	return v
}

// raw is the Azure driver called directly, for what sync never does: making the parent and removing what the test made.
type raw struct {
	client  adiv1.DriverClient
	account *adiv1.Provider
}

func rawDriver(t *testing.T, env tool.Env, name string, settings map[string]any, credentials map[string]string) raw {
	t.Helper()
	path := env.Path(dns.Executable(name))
	if path == dns.Executable(name) {
		t.Fatalf("%s is not on PATH", dns.Executable(name))
	}
	s, err := structpb.NewStruct(settings)
	if err != nil {
		t.Fatal(err)
	}
	return raw{client: adiv1.NewDriverClient(client.Exec(path)), account: &adiv1.Provider{Settings: s, Credentials: credentials}}
}

// sets lists a zone's record sets as "name TYPE value,value".
func (r raw) sets(t *testing.T, zone string) []string {
	t.Helper()
	list, err := r.client.RecordsList(context.Background(), &adiv1.RecordsListRequest{Provider: r.account, Zone: zone})
	if err != nil {
		t.Fatal(err)
	}
	var sets []string
	for _, s := range list.GetRecords() {
		sets = append(sets, fmt.Sprintf("%s %s %s", s.GetName(), s.GetType(), strings.Join(s.GetValues(), ",")))
	}
	return sets
}

// remove revokes the grants and deletes the zones, children first, and reports what it could not.
func (r raw) remove(t *testing.T, principal string, zones ...string) {
	ctx := context.WithoutCancel(context.Background())
	for _, zone := range zones {
		if zone != zones[len(zones)-1] {
			if _, err := r.client.WriterRevoke(ctx, &adiv1.WriterRevokeRequest{Provider: r.account, Zone: zone, Principal: principal}); err != nil {
				t.Errorf("revoking %s on %s: %v", principal, zone, err)
			}
		}
		if _, err := r.client.ZoneDelete(ctx, &adiv1.ZoneDeleteRequest{Provider: r.account, Zone: zone}); err != nil {
			t.Errorf("deleting %s: %v", zone, err)
		}
	}
}
