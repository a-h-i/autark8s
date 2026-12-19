// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// testdataFile reads a file of the testdata folder.
func testdataFile(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestParseRemovedRoute53(t *testing.T) {
	got, err := ParseRemoved(testdataFile(t, "route53-dns.tf"), "dns.tf")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"aws_route53_record.cluster"}; !slices.Equal(got.Addresses, want) {
		t.Errorf("addresses %v, want %v", got.Addresses, want)
	}
	if !got.Declared.Variables["dns_zone_id"] || !got.Declared.Resources["aws_route53_record.cluster"] || !got.Declared.Data["sops_file.dns"] {
		t.Errorf("declared %+v", got.Declared)
	}
	if want := string(testdataFile(t, "route53-dns-removed.tf")); string(got.Render()) != want {
		t.Errorf("render:\n%s\nwant:\n%s", got.Render(), want)
	}
}

func TestParseRemovedApadua(t *testing.T) {
	got, err := ParseRemoved(testdataFile(t, "apadua-dns.tf"), "dns.tf")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Addresses) != 14 {
		t.Errorf("%d addresses, want 14: %v", len(got.Addresses), got.Addresses)
	}
	for _, address := range []string{"azurerm_dns_zone.ci", "azurerm_dns_a_record.api", "module.cluster.azurerm_dns_a_record.api", "azurerm_role_assignment.app"} {
		if !slices.Contains(got.Addresses, address) {
			t.Errorf("addresses lack %s: %v", address, got.Addresses)
		}
	}
	if !got.Declared.Locals["api"] || !got.Declared.Data["azurerm_dns_zone.parent"] {
		t.Errorf("declared %+v", got.Declared)
	}
	rendered := string(got.Render())
	if n := strings.Count(rendered, "removed {"); n != 14 {
		t.Errorf("%d removed blocks, want 14", n)
	}
	if !strings.Contains(rendered, "provider \"azurerm\" {\n  features {}\n}") {
		t.Errorf("the provider is not kept:\n%s", rendered)
	}
}

func TestParseRemovedRejectsUnmappableDeclarations(t *testing.T) {
	for name, src := range map[string]string{
		"a module":              "module \"dns\" {\n  source = \"./dns\"\n}\n",
		"an indexed moved from": "moved {\n  from = module.cluster.azurerm_dns_a_record.api[0]\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseRemoved([]byte(src), "dns.tf"); err == nil {
				t.Fatal("the declaration was accepted")
			}
		})
	}
}

func TestParseRemovedRefusesAProviderThatNamesALocal(t *testing.T) {
	src := "locals {\n  subscription_id = \"x\"\n}\n\nprovider \"azurerm\" {\n  subscription_id = local.subscription_id\n  features {}\n}\n"
	_, err := ParseRemoved([]byte(src), "dns.tf")
	if err == nil || !strings.Contains(err.Error(), "local.subscription_id") {
		t.Fatalf("got %v", err)
	}
}

func TestRemovedAddresses(t *testing.T) {
	got, err := RemovedAddresses(testdataFile(t, "route53-dns-removed.tf"), "dns-removed.tf")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"aws_route53_record.cluster"}; !slices.Equal(got, want) {
		t.Errorf("addresses %v, want %v", got, want)
	}
}

func TestDeclaredReferences(t *testing.T) {
	removed, err := ParseRemoved(testdataFile(t, "route53-dns.tf"), "dns.tf")
	if err != nil {
		t.Fatal(err)
	}
	traversal := func(src string) hcl.Traversal {
		t.Helper()
		file, diags := hclsyntax.ParseConfig([]byte("x = "+src), "x", hcl.InitialPos)
		if diags.HasErrors() {
			t.Fatalf("%s", diags.Error())
		}
		body, _ := file.Body.(*hclsyntax.Body)
		return hclsyntax.Variables(body.Attributes["x"].Expr)[0]
	}
	for _, tc := range []struct{ expr, want string }{
		{"var.dns_zone_id", "var.dns_zone_id"},
		{"aws_route53_record.cluster.name", "aws_route53_record.cluster"},
		{"data.sops_file.dns.data", "data.sops_file.dns"},
	} {
		if name, ok := removed.Declared.Name(traversal(tc.expr)); !ok || name != tc.want {
			t.Errorf("%s → %q, %t; want %q", tc.expr, name, ok, tc.want)
		}
	}
	if _, ok := removed.Declared.Name(traversal("var.other")); ok {
		t.Error("var.other matched")
	}
	if _, ok := removed.Declared.Name(traversal("local.api")); ok {
		t.Error("local.api matched a root with no locals")
	}
}

func TestDeclaredReferencesFindsTfvarsAndExpressions(t *testing.T) {
	removed, err := ParseRemoved(testdataFile(t, "route53-dns.tf"), "dns.tf")
	if err != nil {
		t.Fatal(err)
	}
	refs, err := removed.Declared.References([]byte("output \"api\" {\n  value = aws_route53_record.cluster.name\n}\n"), "outputs.tf")
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].Name != "aws_route53_record.cluster" || refs[0].Line != 2 || refs[0].File != "outputs.tf" {
		t.Errorf("refs %+v", refs)
	}
	refs, err = removed.Declared.References([]byte("dns_zone_id = \"Z1\"\n"), "terraform.tfvars")
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].Name != "var.dns_zone_id" || refs[0].Line != 1 {
		t.Errorf("refs %+v", refs)
	}
}
