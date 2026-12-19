// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package update_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/update"
)

const route53DNS = `variable "dns_zone_id" {
  type    = string
  default = "Z1234567890"
}

data "sops_file" "dns" {
  source_file = "${path.module}/dns.sops.yaml"
}

provider "aws" {
  region = "us-east-1"
}

resource "aws_route53_record" "cluster" {
  zone_id = var.dns_zone_id
  name    = "api.ci.example.com"
  type    = "A"
}
`

// writeCluster writes a file in a cluster's OpenTofu root and returns its path.
func writeCluster(t *testing.T, root, cluster, name, content string) {
	t.Helper()
	path := filepath.Join(root, "tofu", "clusters", cluster, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDNSRemovedWritesDNSRemovedAndDeletesDNS(t *testing.T) {
	root := t.TempDir()
	writeCluster(t, root, "ci", "dns.tf", route53DNS)
	changed, err := update.DNSRemoved{}.Apply(update.Env{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 2 || !contains(changed, "tofu/clusters/ci/dns.tf") || !contains(changed, "tofu/clusters/ci/dns-removed.tf") {
		t.Errorf("changed %v", changed)
	}
	if _, err := os.Stat(filepath.Join(root, "tofu/clusters/ci/dns.tf")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dns.tf still there: %v", err)
	}
	removed, err := os.ReadFile(filepath.Join(root, "tofu/clusters/ci/dns-removed.tf"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(removed), "removed {"); n != 1 {
		t.Errorf("%d removed blocks, want 1:\n%s", n, removed)
	}
	if !strings.Contains(string(removed), "from = aws_route53_record.cluster") || !strings.Contains(string(removed), "provider \"aws\"") {
		t.Errorf("dns-removed.tf:\n%s", removed)
	}
}

func TestDNSRemovedMovesEveryCluster(t *testing.T) {
	root := t.TempDir()
	for _, cluster := range []string{"ci", "obs"} {
		writeCluster(t, root, cluster, "dns.tf", route53DNS)
	}
	changed, err := update.DNSRemoved{}.Apply(update.Env{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 4 {
		t.Errorf("changed %v, want both roots' dns.tf and dns-removed.tf", changed)
	}
	for _, cluster := range []string{"ci", "obs"} {
		if _, err := os.Stat(filepath.Join(root, "tofu/clusters", cluster, "dns-removed.tf")); err != nil {
			t.Errorf("%s has no dns-removed.tf: %v", cluster, err)
		}
		if _, err := os.Stat(filepath.Join(root, "tofu/clusters", cluster, "dns.tf")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s still has dns.tf", cluster)
		}
	}
}

func TestDNSRemovedStopsOnAFileThatNamesWhatDNSTFDeclared(t *testing.T) {
	root := t.TempDir()
	writeCluster(t, root, "ci", "dns.tf", route53DNS)
	writeCluster(t, root, "ci", "outputs.tf", "output \"api\" {\n  value = aws_route53_record.cluster.name\n}\n")
	changed, err := update.DNSRemoved{}.Apply(update.Env{Root: root})
	var stop *update.Stop
	if !errors.As(err, &stop) {
		t.Fatalf("err %v, want a stop", err)
	}
	if len(stop.Files) != 1 || !strings.Contains(stop.Files[0].File, "outputs.tf") || !strings.Contains(stop.Files[0].Why, "aws_route53_record.cluster") || !strings.Contains(stop.Files[0].Why, "line 2") {
		t.Errorf("stop files %+v", stop.Files)
	}
	if _, err := os.Stat(filepath.Join(root, "tofu/clusters/ci/dns.tf")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dns.tf still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "tofu/clusters/ci/dns-removed.tf")); err != nil {
		t.Errorf("dns-removed.tf not written: %v", err)
	}
	if len(changed) != 2 {
		t.Errorf("changed %v", changed)
	}
}

func TestDNSRemovedStopsOnATfvarsThatSetsAVariable(t *testing.T) {
	root := t.TempDir()
	writeCluster(t, root, "ci", "dns.tf", route53DNS)
	writeCluster(t, root, "ci", "terraform.tfvars", "dns_zone_id = \"Z1\"\n")
	_, err := update.DNSRemoved{}.Apply(update.Env{Root: root})
	var stop *update.Stop
	if !errors.As(err, &stop) {
		t.Fatalf("err %v, want a stop", err)
	}
	if len(stop.Files) != 1 || !strings.Contains(stop.Files[0].File, "terraform.tfvars") || !strings.Contains(stop.Files[0].Why, "var.dns_zone_id") {
		t.Errorf("stop files %+v", stop.Files)
	}
}

func TestDNSRemovedLeavesARootWithoutDNS(t *testing.T) {
	root := t.TempDir()
	writeCluster(t, root, "ci", "main.tf", "# no dns\n")
	changed, err := update.DNSRemoved{}.Apply(update.Env{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 0 {
		t.Errorf("changed %v, want none", changed)
	}
	if _, err := os.Stat(filepath.Join(root, "tofu/clusters/ci/dns-removed.tf")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dns-removed.tf written for a root with no dns.tf: %v", err)
	}
}

func contains(files []string, want string) bool {
	for _, f := range files {
		if f == want {
			return true
		}
	}
	return false
}
