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
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/dns"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/tool"
	"github.com/a-h-i/autark8s/cli/internal/topology"
	"github.com/a-h-i/autark8s/cli/internal/update"
)

// TestLiveAzureTakeoverEndToEnd runs the real takeover path against Azure DNS: OpenTofu applies an apadua-shaped
// dns.tf, update writes dns-removed.tf, the next OpenTofu plan only forgets, and a sync then marks and carries the
// records over. The cluster sync command's file rendering and the bridge can't run in CI; they are the dev-platform
// proof.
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
	t.Cleanup(func() {
		cmd := exec.Command("tofu", "-chdir="+filepath.Join(root, "tofu", "clusters", "ci"), "apply", "-input=false", "-auto-approve", "-destroy")
		cmd.Env = os.Environ()
		_ = cmd.Run()
	})

	// update writes dns-removed.tf in place of dns.tf.
	if _, err := (update.DNSRemoved{}).Apply(update.Env{Root: root}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "tofu", "clusters", "ci", "dns.tf")); !os.IsNotExist(err) {
		t.Errorf("dns.tf stayed: %v", err)
	}

	// The next plan only forgets: nothing is destroyed.
	tofu("plan", "-input=false", "-out=plan")
	show := tofu("show", "-json", "plan")
	var shown struct {
		ResourceChanges []struct {
			Address string
			Change  struct{ Actions []string }
		}
	}
	if err := json.Unmarshal([]byte(show), &shown); err != nil {
		t.Fatal(err)
	}
	for _, c := range shown.ResourceChanges {
		if slices.Contains(c.Change.Actions, "delete") {
			t.Errorf("the plan deletes %s; it must only forget", c.Address)
		}
		if !slices.Contains(c.Change.Actions, "forget") {
			t.Errorf("the plan changes %s with %v, not a forget", c.Address, c.Change.Actions)
		}
	}
	tofu("apply", "-input=false", "plan")

	// A sync then marks and carries the records over.
	env, err := tool.For(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d := project.DNS{
		Providers: map[string]project.DNSProvider{"azure": {Driver: "azure", Settings: settings, Credentials: "dns/azure.sops.yaml"}},
		Zones:     map[string]project.DNSZone{parent: {Provider: "azure"}},
	}
	d.Infra.Zone, d.Infra.Provider = parent, "azure"
	c := topology.Cluster{Name: "ci", APIHostname: "k8s." + infra, Nodes: []topology.Node{{Name: "cp", Host: "h1", ControlPlane: true}}}
	c.DNS.Writers = map[string]string{"azure": principal}
	raw := rawDriver(t, env, "azure", settings, credentials)
	ctx := context.Background()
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
	var out bytes.Buffer
	if err := plan.Apply(ctx, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	sets := strings.Join(raw.sets(t, infra), "\n")
	for _, want := range []string{"_autark8s-a-k8s." + infra + " TXT heritage=autark8s,cluster=ci", "k8s." + infra + " A 192.0.2.10"} {
		if !strings.Contains(sets, want) {
			t.Errorf("%s lacks %q:\n%s", infra, want, sets)
		}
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
