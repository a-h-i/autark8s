// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/topology/topologytest"
)

// infraProject is a project as init makes it, with these providers under dns, and infraProvider serving its domain unless empty.
func infraProject(t *testing.T, infraProvider string, providers ...string) string {
	t.Helper()
	root := t.TempDir()
	if _, err := run(t, "init", root); err != nil {
		t.Fatal(err)
	}
	if len(providers) == 0 {
		return root
	}
	block := "  providers:\n"
	for _, name := range providers {
		block += "    " + name + ": { driver: rfc2136, credentials: dns/" + name + ".sops.yaml }\n"
	}
	stated := "    zone: infra.example.com\n"
	if infraProvider != "" {
		stated += "    provider: " + infraProvider + "\n"
	}
	before := projectFile(t, root)
	after := strings.Replace(before, "    zone: infra.example.com\n", stated+block, 1)
	if after == before {
		t.Fatalf("the starter states no dns.infra.zone:\n%s", before)
	}
	writeFile(t, filepath.Join(root, "autark8s.yaml"), after)
	return root
}

// demoCluster gives the project the cluster demo, with extra lines in its topology file.
func demoCluster(t *testing.T, root, extra string) {
	t.Helper()
	writeFile(t, filepath.Join(root, "topology", "clusters", "demo.yaml"), topologytest.Cluster(t, "name: demo\n"+extra))
}

// setInfra runs `dns infra set` on the project in a terminal that answers yes.
func setInfra(t *testing.T, root string, args ...string) string {
	t.Helper()
	out, err := runIn(t, interact.AsTerminal(strings.NewReader("y\n")), append([]string{"--project", root, "dns", "infra", "set"}, args...)...)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return out
}

// refusedInfra runs `dns infra set --apply`, and checks that it is refused, naming each of named, with the project as it was.
func refusedInfra(t *testing.T, root string, args []string, named ...string) {
	t.Helper()
	before := projectTree(t, root)
	out, err := run(t, append([]string{"--project", root, "dns", "infra", "set", "--apply"}, args...)...)
	if err == nil {
		t.Fatalf("accepted:\n%s", out)
	}
	contains(t, err.Error(), named...)
	if !maps.Equal(before, projectTree(t, root)) {
		t.Error("a refused run changed the project")
	}
}

// statedInfra is dns.infra of the project file.
func statedInfra(t *testing.T, root string) (zone, provider string) {
	t.Helper()
	var file struct {
		DNS struct {
			Infra struct {
				Zone     string `yaml:"zone"`
				Provider string `yaml:"provider"`
			} `yaml:"infra"`
		} `yaml:"dns"`
	}
	if err := yaml.Unmarshal([]byte(projectFile(t, root)), &file); err != nil {
		t.Fatal(err)
	}
	return file.DNS.Infra.Zone, file.DNS.Infra.Provider
}

func TestScenarioTheDomainOfANewProject(t *testing.T) {
	root := clusterProject(t)
	setInfra(t, root, "--zone", "infra.example.org")
	if zone, _ := statedInfra(t, root); zone != "infra.example.org" {
		t.Fatalf("the project states %q", zone)
	}
	args := append([]string{"--project", root}, clusterArgs("ci", "--modules", "../m", "--tag", "v0.0.1")...)
	for i, arg := range args {
		args[i] = strings.Replace(arg, "k8s.ci.infra.example.com", "k8s.ci.infra.example.org", 1)
	}
	if out, err := run(t, args...); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := run(t, "--project", root, "cluster", "sync", "ci", "--files-only"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	vars, err := os.ReadFile(filepath.Join(root, "kubernetes", "ci", "cluster-vars.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	contains(t, string(vars), "DNS_DOMAIN: infra.example.org")
}

func TestScenarioAProviderForTheDomainThatIsAlreadySet(t *testing.T) {
	root := infraProject(t, "", "main")
	demoCluster(t, root, "")
	out := setInfra(t, root, "--provider", "main")
	if zone, provider := statedInfra(t, root); zone != "infra.example.com" || provider != "main" {
		t.Errorf("the project states %q at %q", zone, provider)
	}
	contains(t, out, "autark8s cluster sync demo")
}

func TestScenarioAProviderTheProjectDoesNotHave(t *testing.T) {
	root := infraProject(t, "", "main")
	refusedInfra(t, root, []string{"--provider", "mian"}, `"mian"`, "main")
}

func TestScenarioADomainThatAClustersAPINameIsNotUnder(t *testing.T) {
	root := infraProject(t, "")
	demoCluster(t, root, "")
	refusedInfra(t, root, []string{"--zone", "example.org"}, "demo", "k8s.demo.infra.example.com")
}

func TestScenarioTheDomainAndTheProviderTogether(t *testing.T) {
	root := infraProject(t, "", "main")
	setInfra(t, root, "--zone", "infra.example.org", "--provider", "main")
	if zone, provider := statedInfra(t, root); zone != "infra.example.org" || provider != "main" {
		t.Errorf("the project states %q at %q", zone, provider)
	}
}

func TestScenarioAProviderChangeThatLeavesAClustersWriterBehind(t *testing.T) {
	root := infraProject(t, "main", "main", "other")
	demoCluster(t, root, "dns: { writers: { main: writer@example.com } }\n")
	refusedInfra(t, root, []string{"--provider", "other"}, "demo", "dns.writers.main")
}
