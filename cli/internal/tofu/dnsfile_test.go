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
)

// testdataFile reads a file of the testdata folder.
func testdataFile(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// dnsRoot is a project whose cluster ci's root holds files, by name.
func dnsRoot(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "tofu", "clusters", "ci")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestReadDNSFileOfV01ClusterAdd(t *testing.T) {
	root := dnsRoot(t, map[string]string{
		"dns.tf":  testdataFile(t, "route53-dns.tf"),
		"main.tf": "module \"cluster\" {\n  source = \"./m\"\n}\n",
	})
	f, ok, err := ReadDNSFile(root, "ci")
	if err != nil || !ok {
		t.Fatalf("%v, %t", err, ok)
	}
	if want := []string{"aws_route53_record.cluster"}; f.Rel != "tofu/clusters/ci/dns.tf" || !slices.Equal(f.Resources, want) || len(f.Moved) != 0 {
		t.Errorf("got %+v, want %v", f, want)
	}
}

func TestReadDNSFileOfAnAdoptersOwnRoot(t *testing.T) {
	f, ok, err := ReadDNSFile(dnsRoot(t, map[string]string{"dns.tf": testdataFile(t, "apadua-dns.tf")}), "ci")
	if err != nil || !ok {
		t.Fatalf("%v, %t", err, ok)
	}
	want := []string{
		"azurerm_dns_zone.ci", "azurerm_dns_ns_record.ci", "azurerm_dns_a_record.api", "azurerm_dns_zone.app",
		"azurerm_dns_ns_record.app", "azurerm_role_assignment.ci", "azurerm_role_assignment.app",
	}
	if !slices.Equal(f.Resources, want) {
		t.Errorf("resources %v\nwant %v", f.Resources, want)
	}
	if len(f.Moved) != 7 || f.Moved[0] != (Move{"tofu/clusters/ci/dns.tf:46", "module.cluster.azurerm_dns_zone.ci", "azurerm_dns_zone.ci"}) {
		t.Errorf("moved %+v", f.Moved)
	}
}

func TestReadDNSFileWithoutOne(t *testing.T) {
	if _, ok, err := ReadDNSFile(dnsRoot(t, nil), "ci"); err != nil || ok {
		t.Errorf("%v, %t", err, ok)
	}
}

func TestReadDNSFileStopsOnAnotherFilesUse(t *testing.T) {
	for name, c := range map[string]struct {
		dns, file, content, want string
	}{
		"an output": {
			"apadua-dns.tf", "outputs.tf", testdataFile(t, "apadua-outputs.tf"),
			"tofu/clusters/ci/outputs.tf:23 names azurerm_dns_a_record.api",
		},
		"a variable set in a hidden auto.tfvars": {
			"route53-dns.tf", ".own.auto.tfvars", "dns_zone_id = \"Z1\"\n",
			"tofu/clusters/ci/.own.auto.tfvars:1 names var.dns_zone_id",
		},
		"a variable set in a tfvars": {
			"route53-dns.tf", "terraform.tfvars", "dns_zone_id = \"Z1\"\n",
			"tofu/clusters/ci/terraform.tfvars:1 names var.dns_zone_id",
		},
		"a local": {
			"apadua-dns.tf", "main.tf", "resource \"x\" \"y\" {\n  name = local.api\n}\n",
			"tofu/clusters/ci/main.tf:2 names local.api",
		},
		"a resource on dns.tf's provider": {
			"apadua-dns.tf", "main.tf", "resource \"azurerm_resource_group\" \"x\" {\n  name = \"x\"\n}\n",
			"tofu/clusters/ci/main.tf:1 names provider azurerm",
		},
		"an aliased provider": {
			"apadua-dns.tf", "main.tf", "provider \"azurerm\" {\n  alias = \"own\"\n  features {}\n}\n\nmodule \"m\" {\n  source    = \"./m\"\n  providers = { azurerm = azurerm.dns }\n}\n",
			"tofu/clusters/ci/main.tf:8 names provider azurerm.dns",
		},
		"a data source": {
			"apadua-dns.tf", "main.tf", "resource \"x\" \"y\" {\n  zone = data.azurerm_dns_zone.parent.name\n}\n",
			"tofu/clusters/ci/main.tf:2 names data.azurerm_dns_zone.parent",
		},
		"a .tofu file": {
			"apadua-dns.tf", "main.tofu", "output \"api\" {\n  value = azurerm_dns_a_record.api.fqdn\n}\n",
			"tofu/clusters/ci/main.tofu:2 names azurerm_dns_a_record.api",
		},
		"an override file redeclaring a resource": {
			"apadua-dns.tf", "override.tf", "resource \"azurerm_dns_a_record\" \"api\" {\n  provider = azurerm.dns\n}\n",
			"tofu/clusters/ci/override.tf:1 redeclares azurerm_dns_a_record.api",
		},
		"a named override file redeclaring a local": {
			"apadua-dns.tf", "dns_override.tf", "locals {\n  api = \"other\"\n}\n",
			"tofu/clusters/ci/dns_override.tf:2 redeclares local.api",
		},
		"a .tofu override file redeclaring a provider": {
			"apadua-dns.tf", "override.tofu", "provider \"azurerm\" {\n  alias = \"dns\"\n}\n",
			"tofu/clusters/ci/override.tofu:1 redeclares provider azurerm.dns",
		},
		"an ephemeral block on dns.tf's provider": {
			"apadua-dns.tf", "main.tf", "ephemeral \"azurerm_key_vault_secret\" \"x\" {\n  name = \"x\"\n}\n",
			"tofu/clusters/ci/main.tf:1 names provider azurerm",
		},
		"a provider argument naming the default configuration": {
			"apadua-dns.tf", "main.tf", "resource \"x\" \"y\" {\n  provider = azurerm\n}\n",
			"tofu/clusters/ci/main.tf:2 names provider azurerm",
		},
		"a moved block": {
			"apadua-dns.tf", "main.tf", "moved {\n  from = azurerm_dns_a_record.api\n  to   = azurerm_dns_a_record.other\n}\n",
			"tofu/clusters/ci/main.tf:2 names azurerm_dns_a_record.api",
		},
		"an import block": {
			"apadua-dns.tf", "main.tf", "import {\n  to = azurerm_dns_a_record.api\n  id = \"x\"\n}\n",
			"tofu/clusters/ci/main.tf:2 names azurerm_dns_a_record.api",
		},
		"depends_on": {
			"apadua-dns.tf", "main.tf", "resource \"x\" \"y\" {\n  depends_on = [azurerm_dns_zone.ci]\n}\n",
			"tofu/clusters/ci/main.tf:2 names azurerm_dns_zone.ci",
		},
		"replace_triggered_by": {
			"apadua-dns.tf", "main.tf", "resource \"x\" \"y\" {\n  lifecycle {\n    replace_triggered_by = [azurerm_dns_zone.ci.id]\n  }\n}\n",
			"tofu/clusters/ci/main.tf:3 names azurerm_dns_zone.ci",
		},
		"a dynamic block": {
			"apadua-dns.tf", "main.tf", "resource \"x\" \"y\" {\n  dynamic \"z\" {\n    for_each = azurerm_dns_zone.ci.tags\n    content {\n      v = z.value\n    }\n  }\n}\n",
			"tofu/clusters/ci/main.tf:3 names azurerm_dns_zone.ci",
		},
		"a string template": {
			"apadua-dns.tf", "main.tf", "resource \"x\" \"y\" {\n  name = \"api-${azurerm_dns_a_record.api.fqdn}\"\n}\n",
			"tofu/clusters/ci/main.tf:2 names azurerm_dns_a_record.api",
		},
		"a splat": {
			"apadua-dns.tf", "main.tf", "resource \"x\" \"y\" {\n  ids = azurerm_dns_zone.ci[*].id\n}\n",
			"tofu/clusters/ci/main.tf:2 names azurerm_dns_zone.ci",
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := dnsRoot(t, map[string]string{"dns.tf": testdataFile(t, c.dns), c.file: c.content})
			_, _, err := ReadDNSFile(root, "ci")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestReadDNSFileSaysToMoveAProviderItsUsesNeed(t *testing.T) {
	root := dnsRoot(t, map[string]string{"dns.tf": testdataFile(t, "apadua-dns.tf"), "main.tf": "resource \"azurerm_resource_group\" \"x\" {}\n"})
	_, _, err := ReadDNSFile(root, "ci")
	if err == nil || !strings.Contains(err.Error(), "move its provider block, with what it reads from dns.tf, to another file") {
		t.Fatalf("got %v", err)
	}
}

func TestReadDNSFileIgnoresWhatOnlyLooksLikeAUse(t *testing.T) {
	for name, content := range map[string]string{
		"a comment":                            "# azurerm_dns_a_record.api\nresource \"x\" \"y\" {\n  name = \"x\" // azurerm_dns_zone.ci.id\n}\n",
		"a heredoc":                            "resource \"x\" \"y\" {\n  doc = <<EOT\nazurerm_dns_a_record.api\nEOT\n}\n",
		"a longer name":                        "output \"o\" {\n  value = azurerm_dns_zone.apps.id\n}\n",
		"a provider's name elsewhere":          "resource \"x\" \"y\" {\n  lifecycle {\n    ignore_changes = [azurerm]\n  }\n}\n",
		"an aliased provider's name elsewhere": "resource \"x\" \"y\" {\n  lifecycle {\n    ignore_changes = [azurerm.dns]\n  }\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := dnsRoot(t, map[string]string{"dns.tf": testdataFile(t, "apadua-dns.tf"), "main.tf": content})
			if _, ok, err := ReadDNSFile(root, "ci"); err != nil || !ok {
				t.Errorf("%v, %t", err, ok)
			}
		})
	}
}

func TestReadDNSFileRefusesFilesItDoesntRead(t *testing.T) {
	for _, file := range []string{"dns.tofu", "main.tf.json", "terraform.tfvars.json", "main.tofu.json"} {
		t.Run(file, func(t *testing.T) {
			root := dnsRoot(t, map[string]string{"dns.tf": testdataFile(t, "apadua-dns.tf"), file: "{}\n"})
			_, _, err := ReadDNSFile(root, "ci")
			if err == nil || !strings.Contains(err.Error(), "tofu/clusters/ci/"+file) || !strings.Contains(err.Error(), "doesn't read") {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestReadDNSFileReadsNoFileOpenTofuIgnores(t *testing.T) {
	const use = "resource \"x\" \"y\" {\n  name = azurerm_dns_a_record.api.fqdn\n}\n"
	root := dnsRoot(t, map[string]string{
		"dns.tf": testdataFile(t, "apadua-dns.tf"), ".hidden.tf": use, ".broken.tf": "module {\n", ".hidden.tf.json": "{}\n", "main.tf~": use, "#main.tf#": use,
	})
	if err := os.Symlink("ada@host.1234", filepath.Join(root, "tofu", "clusters", "ci", ".#main.tf")); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := ReadDNSFile(root, "ci"); err != nil || !ok {
		t.Errorf("%v, %t", err, ok)
	}
}

func TestReadDNSFileKeepsAnotherFilesOwnNames(t *testing.T) {
	root := dnsRoot(t, map[string]string{
		"dns.tf":  testdataFile(t, "route53-dns.tf"),
		"main.tf": "variable \"other\" {}\n\nprovider \"aws\" {\n  alias = \"own\"\n}\n\nresource \"aws_route53_record\" \"own\" {\n  provider = aws.own\n  zone_id  = var.other\n}\n",
	})
	if _, ok, err := ReadDNSFile(root, "ci"); err != nil || !ok {
		t.Errorf("%v, %t", err, ok)
	}
}

func TestReadDNSFileStopsOnABlockItCantMap(t *testing.T) {
	for name, c := range map[string]struct{ src, want string }{
		"a module":              {"module \"dns\" {\n  source = \"./dns\"\n}\n", "tofu/clusters/ci/dns.tf:1: sync can't take the module block off dns.tf"},
		"a terraform block":     {"\nterraform {\n  backend \"s3\" {}\n}\n", "tofu/clusters/ci/dns.tf:2: sync can't take the terraform block off dns.tf"},
		"an indexed moved from": {"moved {\n  from = module.cluster.azurerm_dns_a_record.api[0]\n  to   = azurerm_dns_a_record.api\n}\n", "names an instance"},
		"a move to another file's resource": {
			"resource \"aws_route53_record\" \"api\" {}\n\nmoved {\n  from = module.cluster.libvirt_domain.cp\n  to   = libvirt_domain.cp\n}\n",
			"tofu/clusters/ci/dns.tf:3: a moved block's to, libvirt_domain.cp, is not a resource dns.tf declares",
		},
		"a module's move": {
			"moved {\n  from = module.old\n  to   = module.new\n}\n",
			"tofu/clusters/ci/dns.tf:1: a moved block's to, module.new, is not a resource dns.tf declares",
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := ReadDNSFile(dnsRoot(t, map[string]string{"dns.tf": c.src}), "ci")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}
