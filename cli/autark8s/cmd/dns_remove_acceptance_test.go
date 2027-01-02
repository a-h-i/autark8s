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
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/autark8s/cmd/interact"
	"github.com/a-h-i/autark8s/cli/internal/release"
)

// The acceptance tests of `cluster dns remove`, `cluster dns writer remove` and `dns zone remove`, on the cluster ci.

const (
	otherWriterFile = "kubernetes/ci/controllers/dns-other.sops.yaml"
	otherInstance   = "kubernetes/ci/controllers/generated/external-dns-other/kustomization.yaml"
	controllersList = "kubernetes/ci/controllers/kustomization.yaml"
	otherIdentity   = "ci-other-writer@example.com"
)

// newRemoveProject is the writer project with a second provider, "other", and its zones apps.example.org and www.example.org.
func newRemoveProject(t *testing.T) writerProject {
	t.Helper()
	p := newWriterProject(t)
	was := p.read(t, "autark8s.yaml")
	is := strings.Replace(was, "providers: { main: ", "providers: { other: { driver: fake, credentials: dns/other.sops.yaml, image: registry.example.com/adi-driver-fake }, main: ", 1)
	is = strings.Replace(is, "zones: { ", "zones: { apps.example.org: { provider: other }, www.example.org: { provider: other }, ", 1)
	if is == was {
		t.Fatalf("no providers or zones in:\n%s", was)
	}
	p.write(t, "autark8s.yaml", is)
	p.encrypt(t, "dns/other.sops.yaml", "key_id: "+projectID+"\n")
	return p
}

// writesAtOther gives ci the zones at other, and its writer and identity there.
func (p writerProject) writesAtOther(t *testing.T, zones ...string) {
	t.Helper()
	for _, zone := range zones {
		args := []string{"ci", zone, "--apply"}
		if zone == zones[0] {
			args = append(args, "--writer", otherIdentity, "--credentials", "-")
		}
		p.mustZoneAdd(t, strings.NewReader(`{"key_id":"`+secondID+`","token":"`+secondToken+`"}`), args...)
	}
	p.synced(t)
}

// hasWriterAtMain gives ci its writer and identity at main.
func (p writerProject) hasWriterAtMain(t *testing.T) {
	t.Helper()
	p.must(t, strings.NewReader(`{"key_id":"`+firstID+`","token":"`+firstToken+`"}`), "main", "--writer", writerIdentity, "--credentials", "-", "--apply")
	p.synced(t)
}

// remove runs the command, and fails the test when it is refused.
func (p writerProject) remove(t *testing.T, args ...string) string {
	t.Helper()
	out, err := runIn(t, noTerminal(), append([]string{"--project", p.root}, args...)...)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	p.noCredentialIn(t, out)
	return out
}

// removeAtTerminal runs the command at a terminal and says yes to its one question, before which the project is unchanged and each
// of shown is printed.
func (p writerProject) removeAtTerminal(t *testing.T, shown []string, args ...string) {
	t.Helper()
	var out bytes.Buffer
	before := projectTree(t, p.root)
	answer := []byte("y\n")
	asked := false
	in := readerFunc(func(b []byte) (int, error) {
		if !asked {
			asked = true
			if !maps.Equal(before, projectTree(t, p.root)) {
				t.Error("the project changed before the question was answered")
			}
			contains(t, out.String(), shown...)
		}
		if len(answer) == 0 {
			return 0, io.EOF
		}
		n := copy(b, answer)
		answer = answer[n:]
		return n, nil
	})
	cmd := NewWith("test", func(string) release.Verifier { return fakeVerifier{} })
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(interact.AsTerminal(in))
	cmd.SetArgs(append([]string{"--project", p.root}, args...))
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !asked {
		t.Errorf("nothing was asked:\n%s", out.String())
	}
	p.noCredentialIn(t, out.String())
}

// gone checks that none of the files is there.
func (p writerProject) gone(t *testing.T, files ...string) {
	t.Helper()
	for _, file := range files {
		if _, err := os.Stat(filepath.Join(p.root, file)); !os.IsNotExist(err) {
			t.Errorf("%s is there: %v", file, err)
		}
	}
}

func TestScenarioTheLastZoneAClusterHasAtAProvider(t *testing.T) {
	p := newRemoveProject(t)
	p.writesAtOther(t, "apps.example.org")
	file, before := p.read(t, otherWriterFile), projectTree(t, p.root)
	p.removeAtTerminal(t, []string{
		"dns.app_zones in " + writerCluster + ": apps.example.org removed",
		"dns.writers.other in " + writerCluster + ": " + otherIdentity + " removed",
		otherWriterFile,
		"apps.example.org in autark8s.yaml",
		"stays at other",
		"autark8s cluster dns writer remove ci other",
	}, "cluster", "dns", "remove", "ci", "apps.example.org")
	p.changedSince(t, before, writerCluster)
	contains(t, p.synced(t), "this stops external-dns and certificates on ci for apps.example.org: their records stay as they are")
	appZones, writers := p.clusterDNS(t, "ci")
	if !slices.Equal(appZones, []string{"dev.example.com"}) || len(writers) != 0 {
		t.Errorf("ci has the app zones %v and the writers %v", appZones, writers)
	}
	p.gone(t, otherInstance)
	if p.read(t, otherWriterFile) != file {
		t.Error("the writer file changed")
	}
	contains(t, p.read(t, controllersList), "- dns-other.sops.yaml")
	if _, zones := statedDNS(t, p.root); zones["apps.example.org"].Provider != "other" {
		t.Error("the project's zone is gone")
	}
}

func TestScenarioOneOfTwoZonesAtAProviderFromAScript(t *testing.T) {
	p := newRemoveProject(t)
	p.writesAtOther(t, "apps.example.org", "www.example.org")
	out := p.remove(t, "cluster", "dns", "remove", "ci", "apps.example.org", "--apply")
	asksNothing(t, out)
	if strings.Contains(out, "dns.writers") || strings.Contains(out, "dns writer remove") {
		t.Errorf("it speaks of taking out the writer that www.example.org needs:\n%s", out)
	}
	appZones, writers := p.clusterDNS(t, "ci")
	if !slices.Equal(appZones, []string{"dev.example.com", "www.example.org"}) || writers["other"] != otherIdentity {
		t.Errorf("ci has the app zones %v and the writers %v", appZones, writers)
	}
	contains(t, p.synced(t), "this stops external-dns and certificates on ci for apps.example.org: ")
	p.read(t, otherWriterFile)
	p.read(t, otherInstance)
}

func TestScenarioAWriterTheClusterStillWritesAZoneWith(t *testing.T) {
	p := newRemoveProject(t)
	p.hasWriterAtMain(t)
	before := projectTree(t, p.root)
	p.removeAtTerminal(t, []string{
		"stays at main: the credentials and the grants to " + writerIdentity,
		writerFile + ": removed",
	}, "cluster", "dns", "writer", "remove", "ci", "main")
	p.changedSince(t, before, writerCluster, writerFile)
	contains(t, p.synced(t),
		"this stops external-dns and certificates on ci for ci.infra.example.com, dev.example.com: their records stay as they are",
		"run `autark8s cluster dns writer add ci main`")
	appZones, writers := p.clusterDNS(t, "ci")
	if !slices.Equal(appZones, []string{"dev.example.com"}) || len(writers) != 0 {
		t.Errorf("ci has the app zones %v and the writers %v", appZones, writers)
	}
	p.gone(t, writerFile, "kubernetes/ci/controllers/generated/external-dns-main/kustomization.yaml")
	if strings.Contains(p.read(t, controllersList), "dns-main.sops.yaml") {
		t.Error("the writer file is still listed")
	}
}

func TestScenarioTheWriterARemovedZoneLeftBehind(t *testing.T) {
	p := newRemoveProject(t)
	p.writesAtOther(t, "apps.example.org")
	p.remove(t, "cluster", "dns", "remove", "ci", "apps.example.org", "--apply")
	p.synced(t)
	out := p.remove(t, "cluster", "dns", "writer", "remove", "ci", "other", "--apply")
	asksNothing(t, out)
	if out := p.synced(t); strings.Contains(out, "this stops") {
		t.Errorf("it names zones that stop, and the cluster writes none there:\n%s", out)
	}
	p.gone(t, otherWriterFile)
	if strings.Contains(p.read(t, controllersList), "dns-other.sops.yaml") {
		t.Error("the writer file is still listed")
	}
}

func TestScenarioAZoneNothingUses(t *testing.T) {
	p := newRemoveProject(t)
	_, want := statedDNS(t, p.root)
	delete(want, "apps.example.org")
	p.removeAtTerminal(t, []string{"would remove dns.zones.apps.example.org from autark8s.yaml", "stays at other", "records", "grants"},
		"dns", "zone", "remove", "apps.example.org")
	if _, zones := statedDNS(t, p.root); !maps.Equal(zones, want) {
		t.Errorf("the project states %v", zones)
	}
}

func TestScenarioAZoneSomethingUses(t *testing.T) {
	p := newRemoveProject(t)
	p.write(t, "autark8s.yaml", strings.Replace(p.read(t, "autark8s.yaml"), "provider: main },", "provider: main, parent: example.com },", 1))
	for zone, named := range map[string][]string{
		"dev.example.com": {"ci", "autark8s cluster dns remove ci dev.example.com"},
		"example.com": {"autark8s dns zone remove dev.example.com", "take the line dns.infra.parent out of autark8s.yaml",
			"the delegation at the provider stays as it is", "To choose another parent: `autark8s dns infra set --parent"},
	} {
		before := projectTree(t, p.root)
		out, err := runIn(t, noTerminal(), "--project", p.root, "dns", "zone", "remove", zone, "--apply")
		if err == nil {
			t.Fatalf("%s was removed:\n%s", zone, out)
		}
		contains(t, err.Error(), named...)
		if !maps.Equal(before, projectTree(t, p.root)) {
			t.Error("a refused run changed the project")
		}
	}
	p.remove(t, "cluster", "dns", "remove", "ci", "dev.example.com", "--apply")
	p.remove(t, "dns", "zone", "remove", "dev.example.com", "--apply")
	p.write(t, "autark8s.yaml", strings.Replace(p.read(t, "autark8s.yaml"), "provider: main, parent: example.com}", "provider: main}", 1))
	p.remove(t, "dns", "zone", "remove", "example.com", "--apply")
	if _, zones := statedDNS(t, p.root); zones["example.com"].Provider != "" {
		t.Errorf("the project states %v", zones)
	}
}
