// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"io"
	"maps"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

const defaultAPIName = "k8s.ci.infra.example.com"

// addCI adds the cluster ci without --api-hostname.
func addCI(t *testing.T, root string, in io.Reader, name ...string) (string, error) {
	t.Helper()
	args := append([]string{"--project", root, "cluster", "add"}, name...)
	return runIn(t, in, append(args, "--host", "host-1", "--modules", "../m", "--tag", "v0.0.1",
		"--state-s3-bucket", "state", "--state-s3-endpoint", "https://s3.example.com", "--state-s3-region", "region-1", "--apply")...)
}

func apiName(t *testing.T, root string) string {
	t.Helper()
	cluster, err := topology.ReadCluster(root, "ci")
	if err != nil {
		t.Fatal(err)
	}
	return cluster.APIHostname
}

func TestScenarioClusterAddOffersTheAPIName(t *testing.T) {
	root := clusterProject(t)
	before := projectTree(t, root)
	out, err := addCI(t, root, interact.AsTerminal(strings.NewReader("")), "ci")
	if err == nil || !strings.Contains(out, "the DNS name of the cluster's API ["+defaultAPIName+"]: ") {
		t.Fatalf("got %v, want the default offered before the question is answered:\n%s", err, out)
	}
	if !maps.Equal(before, projectTree(t, root)) {
		t.Error("an unanswered question changed the project")
	}
	// The name is typed too, and the empty answer after it takes the default.
	out, err = addCI(t, root, interact.AsTerminal(strings.NewReader("ci\n\n")))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := apiName(t, root); got != defaultAPIName {
		t.Errorf("api_hostname is %q", got)
	}
}

func TestScenarioClusterAddFromAScriptFillsTheAPIName(t *testing.T) {
	root := clusterProject(t)
	out, err := addCI(t, root, noTerminal(), "ci")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := apiName(t, root); got != defaultAPIName {
		t.Errorf("api_hostname is %q", got)
	}
	if line := "the API of ci is at " + defaultAPIName + "\n"; !strings.Contains(out, line) {
		t.Errorf("the output lacks %q:\n%s", line, out)
	}
}

func TestScenarioClusterAddNamesTheDNSCommandsOfTheProvider(t *testing.T) {
	root := clusterProject(t)
	writeFile(t, root+"/autark8s.yaml", strings.Replace(projectFile(t, root), "    zone: infra.example.com\n",
		"    zone: infra.example.com\n    provider: main\n  providers:\n    main: { driver: rfc2136, credentials: dns/main.sops.yaml }\n", 1))
	out, err := addCI(t, root, noTerminal(), "ci")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	_, next, _ := strings.Cut(out, "next:\n")
	for _, line := range []string{
		"  give ci DNS for its API, Grafana, and Radar: autark8s cluster dns writer add ci main\n",
		"  add an app zone (and set up its writer at the same time): autark8s cluster dns add ci <zone>\n",
	} {
		if !strings.Contains(next, line) {
			t.Errorf("the next steps lack %q:\n%s", line, out)
		}
	}
	if strings.Contains(next, "configure DNS") {
		t.Errorf("a project with a provider is told to add one:\n%s", out)
	}
}

func TestScenarioClusterAddSaysHowToGetDNSWithoutAProvider(t *testing.T) {
	root := clusterProject(t)
	out, err := addCI(t, root, noTerminal(), "ci")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	_, next, _ := strings.Cut(out, "next:\n")
	want := "  configure DNS: autark8s dns provider add <provider> --driver <driver> --set-infra (or make the API record that `autark8s cluster sync ci` prints yourself)\n"
	if !strings.Contains(next, want) {
		t.Errorf("the next steps lack %q:\n%s", want, out)
	}
	if strings.Contains(next, "cluster dns ") {
		t.Errorf("a project with no provider is told to use one:\n%s", out)
	}
}
