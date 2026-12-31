// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
)

// zoneProject is a project with these providers of the fake driver, the first serving its domain, with these capabilities.
func zoneProject(t *testing.T, capabilities string, providers ...string) string {
	t.Helper()
	root := infraProject(t, providers[0], providers...)
	writeFile(t, filepath.Join(root, "autark8s.yaml"), strings.ReplaceAll(projectFile(t, root), "driver: rfc2136", "driver: fake"))
	// Without it, the driver is found on this process's PATH.
	if err := os.Remove(filepath.Join(root, "mise.toml")); err != nil {
		t.Fatal(err)
	}
	dnstest.Install(t, "fake")
	dnstest.Capabilities(t, "fake", capabilities)
	return root
}

// readerFunc is a reader that is a function.
type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// answerYes runs the command in a terminal, checks at its question that shown is printed and the project is unchanged, and answers yes.
func answerYes(t *testing.T, root string, shown []string, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	before := projectTree(t, root)
	asked := false
	in := readerFunc(func(p []byte) (int, error) {
		if asked {
			return 0, io.EOF
		}
		asked = true
		contains(t, out.String(), shown...)
		if !maps.Equal(before, projectTree(t, root)) {
			t.Error("the project changed before the question was answered")
		}
		return copy(p, "y\n"), nil
	})
	cmd := NewWith("test", func(string) release.Verifier { return fakeVerifier{} })
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(interact.AsTerminal(in))
	cmd.SetArgs(append([]string{"--project", root}, args...))
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !asked {
		t.Error("nothing was asked")
	}
	return out.String()
}

// statedDNS is dns of the project file, as the project's own rules read it.
func statedDNS(t *testing.T, root string) (parent string, zones map[string]project.DNSZone) {
	t.Helper()
	var file struct {
		DNS project.DNS `yaml:"dns"`
	}
	if err := yaml.Unmarshal([]byte(projectFile(t, root)), &file); err != nil {
		t.Fatal(err)
	}
	return file.DNS.Infra.Parent, file.DNS.Zones
}

func TestScenarioAZoneBelowAParentTheProjectLacks(t *testing.T) {
	root := zoneProject(t, "zones", "main")
	shown := []string{"would add dns.zones.example.com (provider: main)", "would add dns.zones.apps.example.com (provider: main, parent: example.com)", "example.com is not in autark8s.yaml", "assumed to exist there"}
	answerYes(t, root, shown, "dns", "zone", "add", "apps.example.com", "--provider", "main", "--parent", "example.com")
	want := map[string]project.DNSZone{"example.com": {Provider: "main"}, "apps.example.com": {Provider: "main", Parent: "example.com"}}
	if _, zones := statedDNS(t, root); !maps.Equal(zones, want) {
		t.Errorf("the project states %v", zones)
	}
}

func TestScenarioTheProjectsOnlyProvider(t *testing.T) {
	root := zoneProject(t, "zones", "main")
	out, err := run(t, "--project", root, "dns", "zone", "add", "example.com", "--apply")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, "info: using provider main (only provider)")
	if _, zones := statedDNS(t, root); zones["example.com"].Provider != "main" {
		t.Errorf("the project states %v", zones)
	}
}

func TestScenarioAZoneAtAProviderTheProjectDoesNotHave(t *testing.T) {
	root := zoneProject(t, "zones", "main")
	refusedDNS(t, root, []string{"zone", "add", "example.com", "--provider", "gcp"}, `"gcp"`, "autark8s dns provider add gcp --driver <driver>")
}

func TestScenarioAZoneThatIsStatedOtherwise(t *testing.T) {
	root := zoneProject(t, "zones", "main", "other")
	if out, err := run(t, "--project", root, "dns", "zone", "add", "apps.example.com", "--provider", "main", "--apply"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	refusedDNS(t, root, []string{"zone", "add", "apps.example.com", "--provider", "other"}, "apps.example.com", "provider: main")
}

func TestScenarioAParentForAProviderThatCannotMakeZones(t *testing.T) {
	root := zoneProject(t, "", "main")
	refusedDNS(t, root, []string{"zone", "add", "apps.example.com", "--provider", "main", "--parent", "example.com"}, "main can't make zones", "omit --parent")
	refusedDNS(t, root, []string{"infra", "set", "--parent", "example.com"}, "main can't make zones", "omit --parent")
}

func TestScenarioAParentForTheDomain(t *testing.T) {
	root := zoneProject(t, "zones", "main")
	shown := []string{"would add dns.zones.example.com (provider: main)", "would set dns.infra.parent to example.com", "assumed to exist there"}
	answerYes(t, root, shown, "dns", "infra", "set", "--parent", "example.com")
	parent, zones := statedDNS(t, root)
	if want := map[string]project.DNSZone{"example.com": {Provider: "main"}}; parent != "example.com" || !maps.Equal(zones, want) {
		t.Errorf("the project states parent %q and %v", parent, zones)
	}
}

// refusedDNS runs a dns command with --apply, and checks that it is refused, naming each of named, with the project as it was.
func refusedDNS(t *testing.T, root string, args []string, named ...string) {
	t.Helper()
	before := projectTree(t, root)
	out, err := run(t, append(append([]string{"--project", root, "dns"}, args...), "--apply")...)
	if err == nil {
		t.Fatalf("accepted:\n%s", out)
	}
	contains(t, err.Error(), named...)
	if !maps.Equal(before, projectTree(t, root)) {
		t.Error("a refused run changed the project")
	}
}
