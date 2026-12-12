// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.
package project

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func goodTofuRoot() TofuRoot {
	return TofuRoot{
		Cluster: "a", Modules: "oci://registry.example.com/autark8s/tofu-modules",
		StateBucket: "example-tofu-state", StateRegion: "region-1", StateEndpoint: "https://s3.region-1.example.com",
	}
}

// tofuProject is a project with a project file and the clusters a and b.
func tofuProject(t *testing.T) string {
	root := projectWithClusters(t)
	if _, err := Init(root, Tools{Release: "v0.1.0"}); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestAddClusterTofuWritesTheRootOfACluster(t *testing.T) {
	root := tofuProject(t)
	paths, err := AddClusterTofu(root, goodTofuRoot())
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 4 {
		t.Fatalf("wrote %d files, want 4: %v", len(paths), paths)
	}
	read := func(name string) string {
		raw, err := os.ReadFile(filepath.Join(root, "tofu", "clusters", "a", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	for file, lines := range map[string][]string{
		"main.tf": {
			`source       = "oci://registry.example.com/autark8s/tofu-modules//cluster"`,
			`source   = "oci://registry.example.com/autark8s/tofu-modules//cluster-host"`,
		},
		"versions.tf": {
			`bucket                      = "example-tofu-state"`,
			`key                         = "a/terraform.tfstate"`,
			`endpoints                   = { s3 = "https://s3.region-1.example.com" }`,
		},
		"providers.tf": {`cluster      = "a"`},
	} {
		for _, line := range lines {
			if !strings.Contains(read(file), line+"\n") {
				t.Errorf("%s has no line %q", file, line)
			}
		}
	}
}

func TestAModuleInAFolderIsAPathAndInAPackageASubfolder(t *testing.T) {
	for modules, want := range map[string]string{
		"../../../modules":                                   "../../../modules/cluster",
		"../../../modules/":                                  "../../../modules/cluster",
		"oci://registry.example.com/modules":                 "oci://registry.example.com/modules//cluster",
		"oci://registry.example.com/modules//":               "oci://registry.example.com/modules//cluster",
		"oci://registry.example.com/modules?tag=v0.1.0":      "oci://registry.example.com/modules//cluster?tag=v0.1.0",
		"oci://registry.example.com/modules?digest=sha256:a": "oci://registry.example.com/modules//cluster?digest=sha256:a",
	} {
		if got := (TofuRoot{Modules: modules}).Module("cluster"); got != want {
			t.Errorf("%s: got %s, want %s", modules, got, want)
		}
	}
}

func TestAddClusterTofuRefusesWhatWouldNotWork(t *testing.T) {
	for name, change := range map[string]func(*TofuRoot){
		"a cluster the topology lacks":         func(r *TofuRoot) { r.Cluster = "c" },
		"no modules":                           func(r *TofuRoot) { r.Modules = "" },
		"modules that break the string":        func(r *TofuRoot) { r.Modules = `x"y` },
		"a bucket with a capital":              func(r *TofuRoot) { r.StateBucket = "Bucket" },
		"a DNS provider it has no file for":    func(r *TofuRoot) { r.DNS = "cloudflare" },
		"a zone ID without a DNS provider":     func(r *TofuRoot) { r.DNSZoneID = "Z0123456789EXAMPLE" },
		"a zone ID for Azure DNS":              func(r *TofuRoot) { r.DNS, r.DNSZoneID = "azure-dns", "Z0123456789EXAMPLE" },
		"a zone's name as a zone ID":           func(r *TofuRoot) { r.DNS, r.DNSZoneID = "route53", "infra.example.com" },
		"a zone name for Route 53":             func(r *TofuRoot) { r.DNS, r.DNSZone, r.DNSResourceGroup = "route53", "infra.example.com", "g" },
		"an Azure zone with no resource group": func(r *TofuRoot) { r.DNS, r.DNSZone = "azure-dns", "infra.example.com" },
		"a zone that is no DNS name":           func(r *TofuRoot) { r.DNS, r.DNSZone, r.DNSResourceGroup = "azure-dns", "infra", "g" },
		"an endpoint without https":            func(r *TofuRoot) { r.StateEndpoint = "http://s3.example.com" },
		"an endpoint that is no URL":           func(r *TofuRoot) { r.StateEndpoint = "s3.example.com" },
	} {
		root := tofuProject(t)
		r := goodTofuRoot()
		change(&r)
		if _, err := AddClusterTofu(root, r); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if _, err := os.Stat(filepath.Join(root, "tofu")); err == nil {
			t.Errorf("%s: wrote something", name)
		}
	}
}

func TestAddClusterTofuTakesTheStateFromTheProjectFileAndAFlagWins(t *testing.T) {
	root := tofuProject(t)
	state := "state:\n  bucket: project-bucket\n  region: region-9\n  endpoint: https://s3.project.example.com\n"
	if err := os.WriteFile(filepath.Join(root, File), []byte(state), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := AddClusterTofu(root, TofuRoot{Cluster: "a", Modules: "../m", StateRegion: "region-1"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(root, "tofu", "clusters", "a", "versions.tf"))
	for _, want := range []string{`= "project-bucket"`, `= "region-1"`, `"https://s3.project.example.com"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("versions.tf has no %s", want)
		}
	}
}

func TestAddClusterTofuNamesTheStateInAnErrorAboutItsLocation(t *testing.T) {
	r := goodTofuRoot()
	r.StateBucket = "Bucket"
	_, err := AddClusterTofu(tofuProject(t), r)
	if err == nil || !strings.HasPrefix(err.Error(), `state bucket "Bucket"`) {
		t.Fatalf("got %v", err)
	}
}

func TestAddClusterTofuNamesTheSettingThatIsMissing(t *testing.T) {
	root := tofuProject(t)
	r := goodTofuRoot()
	r.StateEndpoint = ""
	_, err := AddClusterTofu(root, r)
	if err == nil || !strings.Contains(err.Error(), "state.endpoint") || !strings.Contains(err.Error(), "--state-endpoint") {
		t.Fatalf("got %v", err)
	}
}

func TestAddClusterTofuWritesTheDNSFileOfTheProviderNamed(t *testing.T) {
	for dns, want := range map[string][2]string{
		"route53":   {`resource "aws_route53_record" "cluster"`, `source  = "hashicorp/aws"`},
		"azure-dns": {`resource "azurerm_dns_a_record" "cluster"`, `source  = "hashicorp/azurerm"`},
	} {
		root := tofuProject(t)
		r := goodTofuRoot()
		r.DNS = dns
		paths, err := AddClusterTofu(root, r)
		if err != nil || len(paths) != 5 {
			t.Fatalf("%s: %v, %d files", dns, err, len(paths))
		}
		for file, line := range map[string]string{"dns.tf": want[0], "versions.tf": want[1]} {
			raw, _ := os.ReadFile(filepath.Join(root, "tofu", "clusters", "a", file))
			if !strings.Contains(string(raw), line) {
				t.Errorf("%s: %s has no %s", dns, file, line)
			}
		}
	}
}

func TestAddClusterTofuWritesAZoneAsItsVariablesDefaultOnlyWhenGiven(t *testing.T) {
	for name, c := range map[string]struct {
		root  func(*TofuRoot)
		lines []string
	}{
		"route53": {func(r *TofuRoot) { r.DNS, r.DNSZoneID = "route53", "Z0123456789EXAMPLE" }, []string{`  default     = "Z0123456789EXAMPLE"`}},
		"azure-dns": {func(r *TofuRoot) {
			r.DNS, r.DNSZone, r.DNSResourceGroup = "azure-dns", "infra.example.com", "example-dns"
		}, []string{`  default     = "infra.example.com"`, `  default     = "example-dns"`}},
		"no zone": {func(r *TofuRoot) { r.DNS = "route53" }, nil},
	} {
		root := tofuProject(t)
		r := goodTofuRoot()
		c.root(&r)
		if _, err := AddClusterTofu(root, r); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		raw, _ := os.ReadFile(filepath.Join(root, "tofu", "clusters", "a", "dns.tf"))
		if got := strings.Count(string(raw), "  default "); got != len(c.lines) {
			t.Errorf("%s: %d defaults, want %d", name, got, len(c.lines))
		}
		for _, line := range c.lines {
			if !strings.Contains(string(raw), line+"\n") {
				t.Errorf("%s: dns.tf has no line %q", name, line)
			}
		}
	}
}

func TestAddClusterTofuWithoutDNSWritesNoDNSFileAndNoDNSProvider(t *testing.T) {
	root := tofuProject(t)
	if _, err := AddClusterTofu(root, goodTofuRoot()); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "tofu", "clusters", "a")
	if _, err := os.Stat(filepath.Join(dir, "dns.tf")); err == nil {
		t.Error("wrote dns.tf")
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, "versions.tf")); strings.Contains(string(raw), "hashicorp/") {
		t.Error("versions.tf pins a DNS provider")
	}
}

func TestAddClusterTofuWritesNothingWhenOneFileExists(t *testing.T) {
	root := tofuProject(t)
	existing := filepath.Join(root, "tofu", "clusters", "a", "outputs.tf")
	if err := writeNew(existing, []byte("mine\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := AddClusterTofu(root, goodTofuRoot()); !errors.Is(err, ErrExists) {
		t.Fatalf("got %v, want ErrExists", err)
	}
	entries, _ := os.ReadDir(filepath.Dir(existing))
	if got, _ := os.ReadFile(existing); len(entries) != 1 || string(got) != "mine\n" {
		t.Errorf("the folder changed: %d entries, outputs.tf %q", len(entries), got)
	}
}
