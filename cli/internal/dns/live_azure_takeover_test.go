// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

// TestLiveAzureTakeover takes a cluster off an adopter's own dns.tf at Azure DNS, with the autark8s command and the real
// OpenTofu: dns.tf makes the cluster's zone and an app zone, their delegations, the API record and a grant on each zone to
// the job's principal, and v0.1's external-dns has written two records. cluster sync marks what exists, notes v0.1's
// ownership records and leaves them as they are, removes dns.tf's resources from the state and deletes dns.tf; the zones
// keep their name servers and answer as before, and a second sync changes nothing.
func TestLiveAzureTakeover(t *testing.T) {
	if os.Getenv("AUTARK8S_DNS_LIVE_AZURE") != "1" {
		t.Skip("AUTARK8S_DNS_LIVE_AZURE=1 runs it against Azure")
	}
	subscription, group := need(t, "AZURE_SUBSCRIPTION_ID"), need(t, "ADI_AZURE_RESOURCE_GROUP")
	tenant, clientID, token := need(t, "AZURE_TENANT_ID"), need(t, "AZURE_CLIENT_ID"), need(t, "AZURE_FEDERATED_TOKEN_FILE")
	principal := need(t, "ADI_AZURE_PRINCIPAL_ID")
	settings := map[string]any{"subscription_id": subscription, "resource_group": group}
	credentials := map[string]string{"tenant_id": tenant, "client_id": clientID, "federated_token_file": token}
	for name, value := range map[string]string{
		"ARM_USE_OIDC": "true", "ARM_CLIENT_ID": clientID, "ARM_TENANT_ID": tenant, "ARM_SUBSCRIPTION_ID": subscription, "ARM_OIDC_TOKEN_FILE_PATH": token,
	} {
		t.Setenv(name, value)
	}
	parent := fmt.Sprintf("adi-live-%s-%s.invalid", time.Now().UTC().Format("20060102-150405"), strings.ToLower(rand.Text()[:12]))
	infra, app := "ci."+parent, "app."+parent

	env, err := tool.For(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	raw := rawDriver(t, env, "azure", settings, credentials)
	raw.ensure(t, parent)
	t.Cleanup(func() { raw.remove(t, principal, infra, app, parent) })
	// The grants dns.tf makes are foreign to the driver, which leaves them: the test deletes them, before the zones.
	grants := map[string]string{infra: uuid(t), app: uuid(t)}
	for zone, name := range grants {
		scope := fmt.Sprintf("/subscriptions/%s/resourceGroups/%s/providers/Microsoft.Network/dnsZones/%s", subscription, group, zone)
		t.Cleanup(func() { deleteRoleAssignment(t, scope, name, principal) })
	}

	dnsTF := fmt.Sprintf(`provider "azurerm" {
	features {}
}

locals {
	group = %[1]q
}

resource "azurerm_dns_zone" "ci" {
	name                = %[2]q
	resource_group_name = local.group
}

resource "azurerm_dns_ns_record" "ci" {
	name                = "ci"
	zone_name           = %[3]q
	resource_group_name = local.group
	ttl                 = 300
	records             = azurerm_dns_zone.ci.name_servers
}

resource "azurerm_dns_a_record" "api" {
	name                = "k8s"
	zone_name           = azurerm_dns_zone.ci.name
	resource_group_name = local.group
	ttl                 = 300
	records             = ["203.0.113.6"]
}

resource "azurerm_dns_zone" "app" {
	name                = %[4]q
	resource_group_name = local.group
}

resource "azurerm_dns_ns_record" "app" {
	name                = "app"
	zone_name           = %[3]q
	resource_group_name = local.group
	ttl                 = 300
	records             = azurerm_dns_zone.app.name_servers
}

resource "azurerm_role_assignment" "ci" {
	name                 = %[5]q
	scope                = azurerm_dns_zone.ci.id
	role_definition_name = "DNS Zone Contributor"
	principal_id         = %[7]q
}

resource "azurerm_role_assignment" "app" {
	name                 = %[6]q
	scope                = azurerm_dns_zone.app.id
	role_definition_name = "DNS Zone Contributor"
	principal_id         = %[7]q
}

moved {
	from = module.cluster.azurerm_dns_zone.ci
	to   = azurerm_dns_zone.ci
}
`, group, infra, parent, app, grants[infra], grants[app], principal)
	credentialsJSON, err := json.Marshal(credentials)
	if err != nil {
		t.Fatal(err)
	}
	p := newCommandProject(t,
		fmt.Sprintf("observability: { ingest: { url: https://ingest.example.com/acme } }\nrepo: { url: \"ssh://git@github.com/o/p\" }\n"+
			"dns: { infra: { zone: %[1]s, provider: azure },\n"+
			"providers: { azure: { driver: azure, credentials: dns/azure.sops.yaml, settings: { subscription_id: %[2]q, resource_group: %[3]q } } },\n"+
			"zones: { %[1]s: { provider: azure }, %[4]s: { provider: azure, parent: %[1]s } } }\n", parent, subscription, group, app),
		"k8s."+infra, fmt.Sprintf("dns: { app_zones: [%s], writers: { azure: %q } }\n", app, principal), string(credentialsJSON),
		map[string]string{
			"versions.tf": "terraform {\n  required_providers {\n    azurerm = { source = \"hashicorp/azurerm\" }\n  }\n}\n",
			"dns.tf":      dnsTF,
		})
	p.mustRun(t, "cluster", "tofu", "ci", "--", "init", "-input=false")
	p.mustRun(t, "cluster", "tofu", "ci", "--", "apply", "-auto-approve", "-input=false")
	// v0.1's external-dns wrote records, with their ownership TXT in two name forms, into the cluster's zone; on Azure it
	// keeps the TXT's quotes.
	raw.put(t, infra, &adiv1.RecordSet{Name: "grafana." + infra, Type: "A", Ttl: 300, Values: []string{"192.0.2.11"}})
	raw.put(t, infra, &adiv1.RecordSet{Name: "a-grafana." + infra, Type: "TXT", Ttl: 300, Values: []string{`"heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana"`}})
	raw.put(t, infra, &adiv1.RecordSet{Name: "web." + infra, Type: "A", Ttl: 300, Values: []string{"192.0.2.12"}})
	raw.put(t, infra, &adiv1.RecordSet{Name: "extdns-a.web." + infra, Type: "TXT", Ttl: 300, Values: []string{`"heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/apps/web"`}})
	note := "dns: 2 TXT sets in " + infra + " hold external-dns's ownership of the cluster ci, such as a-grafana." + infra + ": "
	nameServers := map[string][]string{infra: raw.zoneNameServers(t, infra), app: raw.zoneNameServers(t, app)}
	held := p.state(t)
	sets := map[string][]string{infra: raw.sets(t, infra), app: raw.sets(t, app), parent: raw.sets(t, parent)}

	out := p.mustRun(t, "cluster", "sync", "ci")
	t.Log(out)
	for _, want := range []string{
		"dns: would mark k8s." + infra + " A 203.0.113.6 in " + infra + " as the cluster ci's: it exists, unmarked",
		note,
		"  would remove azurerm_dns_zone.ci from the state: id /subscriptions/",
		"  would remove azurerm_role_assignment.app from the state: id /subscriptions/",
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
	if got := p.state(t); len(got) != 0 {
		t.Errorf("the state still holds %v", got)
	}
	if p.hasDNSTF(t) {
		t.Error("dns.tf is still there")
	}
	infraSets := raw.sets(t, infra)
	if !slices.Contains(infraSets, "_autark8s-a-k8s."+infra+" TXT heritage=autark8s,cluster=ci") {
		t.Errorf("%s lacks the API record's marker:\n%s", infra, strings.Join(infraSets, "\n"))
	}
	for _, line := range sets[infra] {
		if !slices.Contains(infraSets, line) {
			t.Errorf("the takeover changed or deleted %s", line)
		}
	}
	for _, line := range infraSets {
		if label, _, _ := strings.Cut(line, "."); strings.HasPrefix(label, "_") && strings.HasSuffix(label, "-owner") {
			t.Errorf("the takeover wrote an ownership record: %s", line)
		}
	}
	for zone, want := range nameServers {
		if got := raw.zoneNameServers(t, zone); !slices.Equal(got, want) {
			t.Errorf("%s's name servers changed: %q → %q", zone, want, got)
		}
	}
	if got := askZone(t, nameServers[infra], "k8s."+infra); !slices.Equal(got, []string{"203.0.113.6"}) {
		t.Errorf("%s's name servers answer k8s.%s with %v", infra, infra, got)
	}
	if parentSets := strings.Join(raw.sets(t, parent), "\n"); !strings.Contains(parentSets, infra+" NS ") || !strings.Contains(parentSets, app+" NS ") {
		t.Errorf("%s lacks a delegation:\n%s", parent, parentSets)
	}

	if out := p.mustRun(t, "cluster", "sync", "ci"); !strings.Contains(out, "No changes.") || !strings.Contains(out, "ci matches its topology") || !strings.Contains(out, note) {
		t.Errorf("a second sync would change something, or doesn't note v0.1's ownership records:\n%s", out)
	}
	if got := raw.sets(t, infra); !slices.Equal(got, infraSets) {
		t.Errorf("the second sync changed %s: %v, was %v", infra, got, infraSets)
	}
}

// uuid is a random UUID, version 4.
func uuid(t *testing.T) string {
	t.Helper()
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// deleteRoleAssignment deletes a role assignment OpenTofu made, by importing it into a root of its own and destroying it
// there. One that was never made is left.
func deleteRoleAssignment(t *testing.T, scope, name, principal string) {
	dir := t.TempDir()
	id := scope + "/providers/Microsoft.Authorization/roleAssignments/" + name
	writeLiveFile(t, dir, "main.tf", fmt.Sprintf(`provider "azurerm" {
	features {}
}

import {
	to = azurerm_role_assignment.grant
	id = %q
}

resource "azurerm_role_assignment" "grant" {
	name                 = %q
	scope                = %q
	role_definition_name = "DNS Zone Contributor"
	principal_id         = %q
}
`, id, name, scope, principal))
	tofu := func(args ...string) (string, error) {
		out, err := exec.Command("tofu", append([]string{"-chdir=" + dir}, args...)...).CombinedOutput()
		return string(out), err
	}
	if out, err := tofu("init", "-input=false"); err != nil {
		t.Errorf("deleting the role assignment %s: tofu init: %v\n%s", name, err, out)
		return
	}
	if out, err := tofu("apply", "-input=false", "-auto-approve"); err != nil {
		if strings.Contains(out, "non-existent remote object") {
			return
		}
		t.Errorf("deleting the role assignment %s: importing it: %v\n%s", name, err, out)
		return
	}
	if out, err := tofu("destroy", "-input=false", "-auto-approve"); err != nil {
		t.Errorf("deleting the role assignment %s: %v\n%s", name, err, out)
	}
}

// askZone asks a zone's own name servers, not the system's resolver, for a name's addresses.
func askZone(t *testing.T, nameServers []string, name string) []string {
	t.Helper()
	if len(nameServers) == 0 {
		t.Fatal("the zone has no name servers")
	}
	server := strings.TrimSuffix(nameServers[0], ".") + ":53"
	resolver := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, server)
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	addresses, err := resolver.LookupHost(ctx, name+".")
	if err != nil {
		t.Errorf("asking %s for %s: %v", server, name, err)
	}
	return addresses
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
