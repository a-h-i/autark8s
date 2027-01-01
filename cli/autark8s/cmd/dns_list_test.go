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

	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
	"github.com/a-h-i/autark8s/cli/internal/topology/topologytest"
)

// listCluster is a valid topology file of the cluster with one node and these lines.
func listCluster(t *testing.T, name, extra string) string {
	t.Helper()
	return topologytest.Cluster(t, "name: "+name+"\nnode_pools: { cps: { role: controlplane, nodes: { "+name+"-1: { host: atlas } } } }\n"+extra)
}

// listProject has the providers main, whose driver is installed, and gcp, whose driver is not, and the clusters ci and prod.
// Its credentials and writer files are not encrypted text, so reading one would fail.
func listProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "autark8s.yaml"), `dns: { infra: { zone: infra.example.com, provider: main },
providers: { main: { driver: fake, credentials: dns/main.sops.yaml }, gcp: { driver: absent, credentials: dns/gcp.sops.yaml } },
zones: { example.com: { provider: main }, apps.example.com: { provider: main, parent: example.com }, eu.example.org: { provider: gcp } } }
`)
	for name, dns := range map[string]string{
		"ci":   "dns: { app_zones: [apps.example.com, eu.example.org], writers: { main: autark8s-ci, gcp: ci@example.iam.gserviceaccount.com } }\n",
		"prod": "dns: { app_zones: [apps.example.com] }\n",
	} {
		writeFile(t, filepath.Join(root, "topology", "clusters", name+".yaml"), listCluster(t, name, dns))
	}
	for _, file := range []string{"dns/main.sops.yaml", "kubernetes/ci/controllers/dns-main.sops.yaml", "kubernetes/ci/controllers/dns-gcp.sops.yaml"} {
		writeFile(t, filepath.Join(root, file), "not: sops\n")
	}
	dnstest.Install(t, "fake")
	dnstest.Capabilities(t, "fake", "zones", "writer-grants")
	return root
}

func TestDNSListsShowTheProjectAndItsClusters(t *testing.T) {
	root := listProject(t)
	before := projectTree(t, root)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"dns", "provider", "list"}, `warning: the driver of gcp was not asked what it can do: dns.providers.gcp: autark8s-dns-absent is not installed: pin it in mise.toml and run ` + "`mise install`" + `
NAME  DRIVER  CAPS                  INFRA  CREDENTIALS         ZONES
gcp   absent  -                     no     dns/gcp.sops.yaml   1
main  fake    zones, writer-grants  yes    dns/main.sops.yaml  3
`},
		{[]string{"dns", "zone", "list"}, `ZONE               PROVIDER  PARENT       USED BY
infra.example.com  main      -            (infra domain)
apps.example.com   main      example.com  ci, prod
eu.example.org     gcp       -            ci
example.com        main      -            (parent of apps.example.com)
`},
		{[]string{"cluster", "dns", "list"}, `CLUSTER  ZONE                    ROLE   PROVIDER  WRITER FILE                                               WRITER PRINCIPAL
ci       ci.infra.example.com    infra  main      kubernetes/ci/controllers/dns-main.sops.yaml              autark8s-ci
ci       apps.example.com        app    main      kubernetes/ci/controllers/dns-main.sops.yaml              autark8s-ci
ci       eu.example.org          app    gcp       kubernetes/ci/controllers/dns-gcp.sops.yaml               ci@example.iam.gserviceaccount.com
prod     prod.infra.example.com  infra  main      kubernetes/prod/controllers/dns-main.sops.yaml (missing)  -
prod     apps.example.com        app    main      kubernetes/prod/controllers/dns-main.sops.yaml (missing)  -
`},
		{[]string{"cluster", "dns", "writer", "list"}, `CLUSTER  PROVIDER  WRITER FILE                                                PRINCIPAL                           WRITES
ci       main      present                                                    autark8s-ci                         ci.infra.example.com, apps.example.com
ci       gcp       present                                                    ci@example.iam.gserviceaccount.com  eu.example.org
prod     main      missing (run ` + "`autark8s cluster dns writer add prod main`" + `)  -                                   prod.infra.example.com, apps.example.com
`},
		{[]string{"cluster", "dns", "writer", "list", "prod"}, `CLUSTER  PROVIDER  WRITER FILE                                                PRINCIPAL  WRITES
prod     main      missing (run ` + "`autark8s cluster dns writer add prod main`" + `)  -          prod.infra.example.com, apps.example.com
`},
	} {
		out, err := run(t, append([]string{"--project", root}, c.args...)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", c.args, err, out)
		}
		if out != c.want {
			t.Errorf("%v:\n%s\nwant\n%s", c.args, out, c.want)
		}
	}
	if !maps.Equal(before, projectTree(t, root)) {
		t.Error("a list changed the project")
	}
}

func TestDNSListsOfNothingNameWhatAddsTheFirst(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "autark8s.yaml"), "{}\n")
	list := func(args ...string) string {
		t.Helper()
		out, err := run(t, append([]string{"--project", root}, args...)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	want := func(got, want string) {
		t.Helper()
		if got != want+"\n" {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	want(list("dns", "provider", "list"), "the project has no DNS provider: add one with `autark8s dns provider add <name> --driver <driver>`")
	want(list("dns", "zone", "list"), "the project has no DNS zone, and no provider to serve one: add one with `autark8s dns provider add <name> --driver <driver>`")
	want(list("cluster", "dns", "list"), "the project has no cluster: add one with `autark8s cluster add <name>`")
	want(list("cluster", "dns", "writer", "list"), "the project has no cluster: add one with `autark8s cluster add <name>`")

	writeFile(t, filepath.Join(root, "autark8s.yaml"), "dns: { providers: { main: { driver: fake, credentials: dns/main.sops.yaml } } }\n")
	writeFile(t, filepath.Join(root, "topology", "clusters", "ci.yaml"), listCluster(t, "ci", ""))
	want(list("dns", "zone", "list"), "the project has no DNS zone: add one with `autark8s dns zone add <zone> --provider <name>`")
	want(list("cluster", "dns", "list"), "ci writes no DNS zone: add one with `autark8s cluster dns add ci <zone>`")
	want(list("cluster", "dns", "writer", "list", "ci"), "ci writes no DNS zone: add one with `autark8s cluster dns add ci <zone>`")
}

func TestDNSListsFailOnAClusterFileTheyLeaveOut(t *testing.T) {
	root := listProject(t)
	writeFile(t, filepath.Join(root, "topology", "clusters", "old.yaml"), "name: other\n")
	for args, row := range map[string]string{
		"dns provider list":       "dns/main.sops.yaml",
		"dns zone list":           "apps.example.com",
		"cluster dns list":        "prod.infra.example.com",
		"cluster dns writer list": "prod.infra.example.com",
	} {
		out, err := run(t, append([]string{"--project", root}, strings.Fields(args)...)...)
		if err == nil || !strings.Contains(err.Error(), "broken clusters") {
			t.Errorf("%s: got %v", args, err)
		}
		contains(t, out, row, "\nBroken clusters:\ntopology/clusters/old.yaml: name is other")
	}
	if _, err := run(t, "--project", root, "cluster", "dns", "list", "gone"); err == nil {
		t.Error("an unknown cluster was accepted")
	}
}

func TestDNSProviderListTellsTheDriverNotToInstall(t *testing.T) {
	root := listProject(t)
	seen := filepath.Join(t.TempDir(), "seen")
	bin := t.TempDir()
	// A stand-in for a mise shim, under the name of the driver that is not installed.
	tooltest.WriteProgram(t, filepath.Join(bin, "autark8s-dns-absent"), "#!/bin/sh\necho \"$MISE_AUTO_INSTALL\" > '"+seen+"'\nexit 1\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("MISE_AUTO_INSTALL", "true")

	if out, err := run(t, "--project", root, "dns", "provider", "list"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	got, err := os.ReadFile(seen)
	if err != nil || string(got) != "false\n" {
		t.Errorf("the driver saw MISE_AUTO_INSTALL=%q, %v", got, err)
	}
	if after := os.Getenv("MISE_AUTO_INSTALL"); after != "true" {
		t.Errorf("the process is left with MISE_AUTO_INSTALL=%q", after)
	}
}

func TestDNSZoneRemoveOpensNoWriterFile(t *testing.T) {
	root := listProject(t)
	writer := filepath.Join(root, "kubernetes", "prod", "controllers", "dns-main.sops.yaml")
	// A folder in the file's place can't be read, by any user.
	if err := os.MkdirAll(writer, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := run(t, "--project", root, "dns", "zone", "remove", "apps.example.com")
	if err == nil || !strings.Contains(err.Error(), "dns.zones.apps.example.com is used") {
		t.Errorf("got %v", err)
	}
}
