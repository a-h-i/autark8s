// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package dns_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

// TestLiveAzureTakeoverEndToEnd runs the takeover end to end against Azure DNS. OpenTofu applies an apadua-shaped
// dns.tf (child zone, delegation, API record, grant), update writes dns-removed.tf, the next plan only forgets, and a
// sync then marks and carries the records over before the forget. The cluster sync command's file rendering and the
// bridge can't run in CI; they are the dev-platform proof.
func TestLiveAzureTakeoverEndToEnd(t *testing.T) {
	if os.Getenv("AUTARK8S_DNS_LIVE_AZURE") != "1" {
		t.Skip("AUTARK8S_DNS_LIVE_AZURE=1 runs it against Azure")
	}
	subscription, group := need(t, "AZURE_SUBSCRIPTION_ID"), need(t, "ADI_AZURE_RESOURCE_GROUP")
	settings := map[string]any{"subscription_id": subscription, "resource_group": group}
	credentials := map[string]string{
		"tenant_id": need(t, "AZURE_TENANT_ID"), "client_id": need(t, "AZURE_CLIENT_ID"), "federated_token_file": need(t, "AZURE_FEDERATED_TOKEN_FILE"),
	}
	principal := need(t, "ADI_AZURE_PRINCIPAL_ID")
	parent := fmt.Sprintf("adi-live-%s-%s.invalid", time.Now().UTC().Format("20060102-150405"), strings.ToLower(rand.Text()[:12]))
	infra := "ci." + parent

	env, err := tool.For(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	raw := rawDriver(t, env, "azure", settings, credentials)
	ctx := context.Background()

	// The parent zone, and its removal, before anything else is made.
	if _, err := raw.client.ZoneEnsure(ctx, &adiv1.ZoneEnsureRequest{Provider: raw.account, Zone: parent}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.remove(t, principal, infra, parent) })

	// The v0.1 root: dns.tf makes the child zone, its delegation, the API record and the grant.
	root := t.TempDir()
	writeLiveFile(t, root, "tofu/clusters/ci/versions.tf", "terraform {\n  required_providers {\n    azurerm = { source = \"hashicorp/azurerm\" }\n  }\n}\n")
	writeLiveFile(t, root, "tofu/clusters/ci/dns.tf", fmt.Sprintf(
		"provider \"azurerm\" {\n  features {}\n}\n\n"+
			"resource \"azurerm_dns_zone\" \"ci\" {\n  name                = %q\n  resource_group_name = %q\n}\n\n"+
			"resource \"azurerm_dns_ns_record\" \"ci\" {\n  name                = \"ci\"\n  zone_name           = %q\n  resource_group_name = %q\n  ttl                 = 300\n  records             = azurerm_dns_zone.ci.name_servers\n}\n\n"+
			"resource \"azurerm_dns_a_record\" \"api\" {\n  name                = \"k8s\"\n  zone_name           = azurerm_dns_zone.ci.name\n  resource_group_name = %q\n  ttl                 = 300\n  records             = [\"192.0.2.10\"]\n}\n\n"+
			"resource \"azurerm_role_assignment\" \"ci\" {\n  scope                = azurerm_dns_zone.ci.id\n  role_definition_name = \"DNS Zone Contributor\"\n  principal_id         = %q\n}\n",
		infra, group, parent, group, group, principal))
	tofu := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("tofu", append([]string{"-chdir=" + filepath.Join(root, "tofu", "clusters", "ci")}, args...)...)
		cmd.Env = append(os.Environ(),
			"ARM_USE_OIDC=true",
			"ARM_CLIENT_ID="+need(t, "AZURE_CLIENT_ID"),
			"ARM_TENANT_ID="+need(t, "AZURE_TENANT_ID"),
			"ARM_SUBSCRIPTION_ID="+subscription,
			"ARM_OIDC_TOKEN_FILE_PATH="+need(t, "AZURE_FEDERATED_TOKEN_FILE"),
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("tofu %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	tofu("init", "-input=false")
	tofu("apply", "-input=false", "-auto-approve")
	nameServers := func() []string {
		zone, err := raw.client.ZoneGet(ctx, &adiv1.ZoneGetRequest{Provider: raw.account, Zone: infra})
		if err != nil || zone.GetZone() == nil {
			t.Fatalf("zone %s: %v", infra, err)
		}
		return zone.GetZone().GetNameServers()
	}
	before := nameServers()

	// v0.1's external-dns wrote a record into the parent.
	if _, err := raw.client.RecordsApply(ctx, &adiv1.RecordsApplyRequest{Provider: raw.account, Zone: parent, Changes: []*adiv1.Change{
		{Change: &adiv1.Change_Create{Create: &adiv1.RecordSet{Name: "grafana." + infra, Type: "A", Ttl: 300, Values: []string{"10.0.0.9"}}}},
		{Change: &adiv1.Change_Create{Create: &adiv1.RecordSet{Name: "a-grafana." + infra, Type: "TXT", Ttl: 300, Values: []string{"heritage=external-dns,external-dns/owner=ci,external-dns/resource=httproute/obs/grafana"}}}},
	}}); err != nil {
		t.Fatal(err)
	}

	// autark8s update writes dns-removed.tf in place of dns.tf.
	if _, err := (update.DNSRemoved{}).Apply(update.Env{Root: root}); err != nil {
		t.Fatal(err)
	}

	// The plan only forgets: nothing is destroyed.
	tofu("plan", "-input=false", "-out=plan")
	var shown struct {
		ResourceChanges []struct {
			Address string
			Change  struct{ Actions []string }
		}
	}
	if err := json.Unmarshal([]byte(tofu("show", "-json", "plan")), &shown); err != nil {
		t.Fatal(err)
	}
	if len(shown.ResourceChanges) == 0 {
		t.Error("the plan forgets nothing")
	}
	for _, c := range shown.ResourceChanges {
		if slices.Contains(c.Change.Actions, "delete") {
			t.Errorf("the plan deletes %s; it must only forget", c.Address)
		}
		if !slices.Contains(c.Change.Actions, "forget") {
			t.Errorf("the plan changes %s with %v, not a forget", c.Address, c.Change.Actions)
		}
	}

	// cluster sync: the DNS takeover (mark, copy, delegate) before the forget, then the forget.
	d := project.DNS{
		Providers: map[string]project.DNSProvider{"azure": {Driver: "azure", Settings: settings, Credentials: "dns/azure.sops.yaml"}},
		Zones:     map[string]project.DNSZone{parent: {Provider: "azure"}},
	}
	d.Infra.Zone, d.Infra.Provider = parent, "azure"
	c := topology.Cluster{Name: "ci", APIHostname: "k8s." + infra, Nodes: []topology.Node{{Name: "cp", Host: "h1", ControlPlane: true}}}
	c.DNS.Writers = map[string]string{"azure": principal}
	sync := func() (dns.Plan, error) {
		drivers, err := dns.OpenAll(ctx, env, d, c)
		if err != nil {
			return dns.Plan{}, err
		}
		drivers["azure"].Login(credentials)
		wanted, err := dns.Want(d, c, func(string) (string, error) { return "192.0.2.10", nil }, func(p, cap string) bool { return drivers[p].Has(cap) })
		if err != nil {
			return dns.Plan{}, err
		}
		return dns.NewPlan(ctx, wanted, drivers)
	}
	var out bytes.Buffer
	plan, err := sync()
	if err != nil {
		t.Fatal(err)
	}
	plan.Print(&out)
	if plan.Empty() {
		t.Error("the dry run is empty")
	}
	if err := plan.Apply(ctx, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	tofu("apply", "-input=false", "plan")
	if again, err := sync(); err != nil || !again.Empty() {
		t.Errorf("a second sync changes something: %v", err)
	}
	t.Log(out.String())

	if got := nameServers(); !slices.Equal(got, before) {
		t.Errorf("name servers %v, were %v", got, before)
	}
	if list, err := raw.client.WriterGrantList(ctx, &adiv1.WriterGrantListRequest{Provider: raw.account, Zone: infra}); err != nil || !slices.ContainsFunc(list.GetGrants(), func(g *adiv1.Grant) bool { return g.GetPrincipal() == principal }) {
		t.Errorf("grants %v, %v: want %s", list.GetGrants(), err, principal)
	}
	if !slices.ContainsFunc(raw.sets(t, parent), func(s string) bool { return strings.HasPrefix(s, infra+" NS ") }) {
		t.Errorf("no delegation of %s in %s", infra, raw.sets(t, parent))
	}
	if _, err := net.LookupHost("k8s." + infra); err != nil {
		t.Errorf("k8s.%s does not resolve: %v", infra, err)
	}
}

// writeLiveFile writes a file in the project at root.
func writeLiveFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
