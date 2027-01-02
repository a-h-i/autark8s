// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"bytes"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/secrets"
	"github.com/a-h-i/autark8s/cli/internal/tool/tooltest"
)

// The acceptance tests of `cluster dns add`: a zone for the cluster ci, with its writer when the cluster has none.

var secretValues = []string{firstID, firstToken, secondID, secondToken, projectID, dnstest.Credential}

// noCredentialIn fails the test when a made-up credential is in the text or readable in the project.
func (p writerProject) noCredentialIn(t *testing.T, said string) {
	t.Helper()
	tree := projectTree(t, p.root)
	for _, value := range secretValues {
		if strings.Contains(said, value) {
			t.Error("a credential is in the output")
		}
		for path, text := range tree {
			if strings.Contains(text, value) {
				t.Errorf("a credential is readable in %s", path)
			}
		}
	}
}

// zoneAdd runs cluster dns add.
func (p writerProject) zoneAdd(t *testing.T, in io.Reader, args ...string) (string, error) {
	t.Helper()
	out, err := runIn(t, in, append([]string{"--project", p.root, "cluster", "dns", "add"}, args...)...)
	said := out
	if err != nil {
		said += err.Error()
	}
	p.noCredentialIn(t, said)
	return out, err
}

func (p writerProject) mustZoneAdd(t *testing.T, in io.Reader, args ...string) string {
	t.Helper()
	out, err := p.zoneAdd(t, in, args...)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return out
}

// atTerminal runs cluster dns add, answering one line a question. It checks that the project is unchanged at every question, and
// that each of shown is printed by the last one.
func (p writerProject) atTerminal(t *testing.T, answers, shown []string, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	before := projectTree(t, p.root)
	var left []byte
	asked := 0
	in := readerFunc(func(b []byte) (int, error) {
		if len(left) == 0 {
			if asked == len(answers) {
				return 0, io.EOF
			}
			if !maps.Equal(before, projectTree(t, p.root)) {
				t.Errorf("the project changed before question %d was answered", asked+1)
			}
			if asked == len(answers)-1 {
				contains(t, out.String(), shown...)
			}
			left = []byte(answers[asked] + "\n")
			asked++
		}
		n := copy(b, left)
		left = left[n:]
		return n, nil
	})
	cmd := NewWith("test", func(string) release.Verifier { return fakeVerifier{} })
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(interact.AsTerminal(in))
	cmd.SetArgs(append([]string{"--project", p.root, "cluster", "dns", "add"}, args...))
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if asked != len(answers) {
		t.Errorf("it asked %d questions, not %d:\n%s", asked, len(answers), out.String())
	}
	p.noCredentialIn(t, out.String())
	return out.String()
}

// clusterDNS is the dns a cluster's topology file states.
func (p writerProject) clusterDNS(t *testing.T, cluster string) (appZones []string, writers map[string]string) {
	t.Helper()
	var c struct {
		DNS struct {
			AppZones []string          `yaml:"app_zones"`
			Writers  map[string]string `yaml:"writers"`
		} `yaml:"dns"`
	}
	if err := yaml.Unmarshal([]byte(p.read(t, "topology/clusters/"+cluster+".yaml")), &c); err != nil {
		t.Fatal(err)
	}
	return c.DNS.AppZones, c.DNS.Writers
}

// synced writes the files that follow, as the sync after the command does, and gives what it says.
func (p writerProject) synced(t *testing.T) string {
	t.Helper()
	t.Setenv("PATH", p.stubPath)
	defer t.Setenv("PATH", p.realPath)
	out, err := p.sync(t, noTerminal(), "--files-only")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return out
}

// changedSince checks that the files are all that changed in the project since before.
func (p writerProject) changedSince(t *testing.T, before map[string]string, want ...string) {
	t.Helper()
	after := projectTree(t, p.root)
	var changed []string
	for path := range after {
		if was, ok := before[path]; !ok || was != after[path] {
			changed = append(changed, strings.TrimPrefix(path, p.root+"/"))
		}
	}
	for path := range before {
		if _, ok := after[path]; !ok {
			changed = append(changed, strings.TrimPrefix(path, p.root+"/"))
		}
	}
	slices.Sort(changed)
	slices.Sort(want)
	if !slices.Equal(changed, want) {
		t.Errorf("the command changed %v, and not %v alone", changed, want)
	}
}

// addsTheNewZones checks what the first two scenarios write.
func (p writerProject) addsTheNewZones(t *testing.T) {
	t.Helper()
	_, zones := statedDNS(t, p.root)
	for name, want := range map[string]project.DNSZone{"example.net": {Provider: "main"}, "apps.example.net": {Provider: "main", Parent: "example.net"}} {
		if zones[name] != want {
			t.Errorf("the project states %s as %v", name, zones[name])
		}
	}
	appZones, writers := p.clusterDNS(t, "ci")
	if !slices.Equal(appZones, []string{"dev.example.com", "apps.example.net"}) {
		t.Errorf("the app zones are %v", appZones)
	}
	if writers["main"] != writerIdentity {
		t.Errorf("the identity is %q", writers["main"])
	}
	p.holds(t, map[string]string{"key_id": firstID, "token": firstToken})
}

func TestScenarioAZoneNeitherTheProjectNorTheClusterHas(t *testing.T) {
	p := newWriterProject(t)
	shown := []string{
		"dns.zones.example.net: provider main\n",
		"dns.zones.apps.example.net: provider main, parent example.net\n",
		"dns.app_zones in topology/clusters/ci.yaml: apps.example.net added",
		"dns.writers.main in topology/clusters/ci.yaml: none -> " + writerIdentity,
		writerFile + ": new, encrypted",
	}
	p.atTerminal(t, []string{"y", "example.net", writerIdentity, "1", firstID, firstToken, "", "y"}, shown, "ci", "apps.example.net")
	p.addsTheNewZones(t)
}

func TestScenarioTheSameFromAScript(t *testing.T) {
	p := newWriterProject(t)
	before := projectTree(t, p.root)
	out := p.mustZoneAdd(t, strings.NewReader(`{"key_id":"`+firstID+`","token":"`+firstToken+`"}`),
		"ci", "apps.example.net", "--provider", "main", "--parent", "example.net", "--writer", writerIdentity, "--credentials", "-", "--apply")
	asksNothing(t, out)
	contains(t, out, "next: `autark8s cluster sync ci`, which makes the files that follow, then commit and push\n")
	p.changedSince(t, before, "autark8s.yaml", writerCluster, writerFile)
	p.addsTheNewZones(t)
}

func TestScenarioASecondZoneForAClusterThatHasItsWriter(t *testing.T) {
	p := newWriterProject(t)
	p.hasWriterByHand(t)
	p.statesIdentity(t)
	before := p.read(t, writerFile)
	out := p.atTerminal(t, []string{"y", "y"}, []string{"dns.app_zones in topology/clusters/ci.yaml: staging.example.com added", "ci keeps the credentials in " + writerFile},
		"ci", "staging.example.com", "--parent", "example.com")
	if strings.Contains(out, "(hidden)") || strings.Contains(out, "writer identity") {
		t.Errorf("it asked about the writer:\n%s", out)
	}
	if p.read(t, writerFile) != before {
		t.Error("the writer file changed")
	}
	if appZones, _ := p.clusterDNS(t, "ci"); !slices.Contains(appZones, "staging.example.com") {
		t.Errorf("the app zones are %v", appZones)
	}
}

// addCluster gives the project a second cluster, prod, with the folders ci has.
func (p writerProject) addCluster(t *testing.T) {
	t.Helper()
	for path, text := range projectTree(t, p.root) {
		rel := strings.TrimPrefix(path, p.root+"/")
		if text == "folder" || !strings.Contains(rel, "/ci/") {
			continue
		}
		p.write(t, strings.Replace(rel, "/ci/", "/prod/", 1), text)
	}
	topology := strings.NewReplacer("name: ci", "name: prod", "id: 7", "id: 8", "k8s.ci.", "k8s.prod.", "app_zones: [dev.example.com]", "app_zones: []", "ip_last_octet: 10", "ip_last_octet: 20").Replace(p.read(t, writerCluster))
	p.write(t, "topology/clusters/prod.yaml", topology)
	p.write(t, ".sops.yaml", strings.Replace(p.read(t, ".sops.yaml"), "^kubernetes/ci/", "^kubernetes/(ci|prod)/", 1))
}

func TestScenarioAZoneAnotherClusterHas(t *testing.T) {
	p := newWriterProject(t)
	p.addCluster(t)
	_, before := statedDNS(t, p.root)
	out := p.mustZoneAdd(t, strings.NewReader(`{"key_id":"`+secondID+`","token":"`+secondToken+`"}`),
		"prod", "dev.example.com", "--credentials", "-", "--apply")
	contains(t, out, "shared with: ci", "kubernetes/prod/controllers/dns-main.sops.yaml: new")
	if _, zones := statedDNS(t, p.root); !maps.Equal(zones, before) {
		t.Errorf("the project states %v", zones)
	}
	if appZones, _ := p.clusterDNS(t, "prod"); !slices.Equal(appZones, []string{"dev.example.com"}) {
		t.Errorf("the app zones are %v", appZones)
	}
	p.savedCredentials(t, "prod", map[string]string{"key_id": secondID, "token": secondToken})
}

// savedCredentials checks what the cluster's saved writer for main holds.
func (p writerProject) savedCredentials(t *testing.T, cluster string, want map[string]string) {
	t.Helper()
	raw, err := secrets.Open(t.Context(), tooltest.Env(t, p.root), "kubernetes/"+cluster+"/controllers/dns-main.sops.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var secret struct {
		StringData map[string]string `yaml:"stringData"`
	}
	if err := yaml.Unmarshal(raw, &secret); err != nil {
		t.Fatal("the writer file is not YAML")
	}
	if !maps.Equal(secret.StringData, want) {
		t.Errorf("the writer of %s holds other values or keys than were given", cluster)
	}
}

func TestScenarioAWriterWhoseIdentityIsNotStated(t *testing.T) {
	p := newWriterProject(t)
	p.hasWriterByHand(t)
	before := p.read(t, writerFile)
	out := p.atTerminal(t, []string{"y", "", "y"}, []string{"dns.writers.main", "nobody", "--writer"}, "ci", "other.example.org")
	if strings.Contains(out, "(hidden)") || strings.Contains(out, "writer identity") {
		t.Errorf("it asked about the writer:\n%s", out)
	}
	p.mustZoneAdd(t, noTerminal(), "ci", "other.example.org", "--writer", writerIdentity, "--apply")
	if _, writers := p.clusterDNS(t, "ci"); writers["main"] != writerIdentity {
		t.Errorf("the identity is %q", writers["main"])
	}
	if p.read(t, writerFile) != before {
		t.Error("the writer file changed")
	}
}

func TestScenarioAZoneAtAProviderTheProjectLacks(t *testing.T) {
	p := newWriterProject(t)
	before := projectTree(t, p.root)
	out, err := p.zoneAdd(t, typed("y", "", writerIdentity, "1", firstID, firstToken, "", "y"), "ci", "apps.example.org", "--provider", "gcp")
	if err == nil {
		t.Fatalf("accepted:\n%s", out)
	}
	contains(t, err.Error(), "autark8s dns provider add gcp --driver <driver>")
	asksNothing(t, out)
	if strings.Contains(out, "add it?") {
		t.Errorf("it asked:\n%s", out)
	}
	if !maps.Equal(before, projectTree(t, p.root)) {
		t.Error("a refused run changed the project")
	}
}
