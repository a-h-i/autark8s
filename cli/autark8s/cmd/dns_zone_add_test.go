// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
)

func TestDNSZoneAddWithAParentSaysWhatStopsTheDriverCheck(t *testing.T) {
	root := zoneProject(t, "zones", "main")
	writeFile(t, filepath.Join(root, "autark8s.yaml"), strings.ReplaceAll(projectFile(t, root), "driver: fake", "driver: absent"))
	_, err := run(t, "--project", root, "dns", "zone", "add", "apps.example.com", "--parent", "example.com", "--apply")
	if err == nil {
		t.Fatal("accepted")
	}
	contains(t, err.Error(), "autark8s-dns-absent is not installed")
	if strings.Contains(err.Error(), "--parent") {
		t.Errorf("the parent is blamed: %v", err)
	}
}

func TestDNSInfraSetChecksAGivenParentAtTheNewProvider(t *testing.T) {
	root := zoneProject(t, "zones", "main", "other")
	writeFile(t, filepath.Join(root, "autark8s.yaml"), strings.Replace(projectFile(t, root), "other: { driver: fake", "other: { driver: plain", 1))
	dnstest.Install(t, "fake", "plain")
	dnstest.Capabilities(t, "plain")
	if out, err := run(t, "--project", root, "dns", "infra", "set", "--parent", "example.com", "--apply"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	refusedDNS(t, root, []string{"infra", "set", "--provider", "other", "--parent", "example.com"}, "other can't make zones", "omit --parent")
	if out, err := run(t, "--project", root, "dns", "infra", "set", "--provider", "other", "--apply"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestDNSZoneAddWithoutApplyOrATerminalWritesNothing(t *testing.T) {
	root := zoneProject(t, "zones", "main")
	before := projectTree(t, root)
	out, err := run(t, "--project", root, "dns", "zone", "add", "apps.example.com", "--parent", "example.com")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "would add dns.zones.apps.example.com")
	if !maps.Equal(before, projectTree(t, root)) {
		t.Error("a dry run changed the project")
	}
}

func TestDNSCommandsRefuseAFlagThatIsGivenEmpty(t *testing.T) {
	root := zoneProject(t, "zones", "main")
	refusedDNS(t, root, []string{"zone", "add", "apps.example.com", "--parent", ""}, "--parent is empty: give a value, or leave the flag out")
	refusedDNS(t, root, []string{"infra", "set", "--provider", "main", "--zone", ""}, "--zone is empty: give a value, or leave the flag out to keep what is set")
}
