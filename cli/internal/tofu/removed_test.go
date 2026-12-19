// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tofu

import (
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

const route53DNS = `# This file is the root's DNS: replace it to use another DNS provider.

variable "dns_zone_id" {
  description = "The ID of the Route 53 hosted zone that holds the cluster's API name; it must exist."
  type        = string
  default     = "Z1234567890"
}

data "sops_file" "dns" {
  source_file = "${path.module}/dns.sops.yaml"
}

provider "aws" {
  region     = "us-east-1"
  access_key = data.sops_file.dns.data["access_key_id"]
  secret_key = data.sops_file.dns.data["secret_access_key"]
}

resource "aws_route53_record" "cluster" {
  for_each = { for r in module.cluster.dns_records : "${r.name} ${r.type}" => r... }

  zone_id = var.dns_zone_id
  name    = each.value[0].name
  type    = each.value[0].type
  ttl     = each.value[0].ttl
  records = sort([for r in each.value : r.value])
}
`

func TestParseRemovedRoute53(t *testing.T) {
	got, err := ParseRemoved([]byte(route53DNS), "dns.tf")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"aws_route53_record.cluster"}; !slices.Equal(got.Addresses, want) {
		t.Errorf("addresses %v, want %v", got.Addresses, want)
	}
	if !got.Declared.Variables["dns_zone_id"] || !got.Declared.Resources["aws_route53_record.cluster"] || !got.Declared.Data["sops_file.dns"] {
		t.Errorf("declared %+v", got.Declared)
	}
	want := `# dns.tf's provider and its sops_file stay, so OpenTofu can read what the removed blocks forget.
data "sops_file" "dns" {
  source_file = "${path.module}/dns.sops.yaml"
}
provider "aws" {
  region     = "us-east-1"
  access_key = data.sops_file.dns.data["access_key_id"]
  secret_key = data.sops_file.dns.data["secret_access_key"]
}

removed {
  from = aws_route53_record.cluster

  lifecycle {
    destroy = false
  }
}
`
	if string(got.Render()) != want {
		t.Errorf("render:\n%s\nwant:\n%s", got.Render(), want)
	}
}

func TestParseRemovedApadua(t *testing.T) {
	src := `locals {
  api = "api"
}

data "azurerm_dns_zone" "parent" {
  name = "infra.example.com"
}

provider "azurerm" {
  features {}
}

resource "azurerm_dns_zone" "ci" {
  name = "ci.infra.example.com"
}

resource "azurerm_dns_ns_record" "ci" {
  name = "ci"
}

resource "azurerm_dns_a_record" "api" {
  name = "api"
}

resource "azurerm_dns_zone" "app" {
  name = "dev.example.com"
}

resource "azurerm_dns_ns_record" "app" {
  name = "dev"
}

resource "azurerm_role_assignment" "ci" {
  scope = azurerm_dns_zone.ci.id
}

resource "azurerm_role_assignment" "app" {
  scope = azurerm_dns_zone.app.id
}

moved {
  from = module.cluster.azurerm_dns_zone.ci
  to   = azurerm_dns_zone.ci
}
moved {
  from = module.cluster.azurerm_dns_ns_record.ci
  to   = azurerm_dns_ns_record.ci
}
moved {
  from = module.cluster.azurerm_dns_a_record.api
  to   = azurerm_dns_a_record.api
}
moved {
  from = module.cluster.azurerm_dns_zone.app
  to   = azurerm_dns_zone.app
}
moved {
  from = module.cluster.azurerm_dns_ns_record.app
  to   = azurerm_dns_ns_record.app
}
moved {
  from = module.cluster.azurerm_role_assignment.ci
  to   = azurerm_role_assignment.ci
}
moved {
  from = module.cluster.azurerm_role_assignment.app
  to   = azurerm_role_assignment.app
}
`
	got, err := ParseRemoved([]byte(src), "dns.tf")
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

func TestDeclaredReferences(t *testing.T) {
	removed, err := ParseRemoved([]byte(route53DNS), "dns.tf")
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
	removed, err := ParseRemoved([]byte(route53DNS), "dns.tf")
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
