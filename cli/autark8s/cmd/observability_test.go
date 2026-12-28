// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/kustomization"
)

func saysAll(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Errorf("does not say %q:\n%s", want, out)
		}
	}
}

func TestObservabilitySetShowsBothAddressesAndWhatIsLeft(t *testing.T) {
	p := newIngestProject(t, []string{"mon", "ci"}, "ci")
	p.unchanged(t, func() {
		out := p.must(t, "observability", "set", "--url", ingestOutside)
		saysAll(t, out, "the project sends its telemetry to: nowhere", "it would send it to:                 "+ingestOutside, "would change autark8s.yaml", "--apply")
	})

	out := p.must(t, "observability", "set", "--cluster", "mon", "--url", ingestOutside, "--apply")
	saysAll(t, out, "autark8s host configure host-1", "autark8s cluster component add mon app:lgtm")
	if n := strings.Count(out, "generated/observability-vars.yaml"); n > 2 {
		t.Errorf("names the shared settings %d times:\n%s", n, out)
	}
	p.must(t, "cluster", "component", "add", "mon", "app:lgtm")

	out = p.must(t, "observability", "set", "--cluster", "later", "--apply")
	saysAll(t, out, ingestOutside+", the cluster mon", "https://later."+ingestZone+", the cluster later",
		"autark8s cluster add later", "mon still runs LGTM", "mon runs no Alloy: it lacks its credential for the ingest, "+p.credential("mon"))
	p.states(t, map[string]any{"cluster": "later"})

	p.must(t, "observability", "set", "--cluster", "ci", "--apply")
	p.runs(t, "ci", localAlloy)
	p.must(t, "observability", "set", "--cluster", "later", "--apply")

	out = p.must(t, "observability", "set", "--cluster", "later")
	saysAll(t, out, "states https://later."+ingestZone+", the cluster later already", "autark8s cluster add later")

	for want, args := range map[string][]string{
		"at least one of the flags":  {"set"},
		"is not a cluster's name":    {"set", "--cluster", "Mon_1"},
		"observability.ingest.url":   {"set", "--url", "http://plain.example.com"},
		"the cluster mon runs LGTM,": {"unset", "--apply"},
	} {
		p.unchanged(t, func() {
			if out, err := p.says(t, nil, append([]string{"observability"}, args...)...); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%v: %v, want an error saying %q\n%s", args, err, want, out)
			}
		})
	}
}

func TestObservabilitySetLeavesOnlyWhatIsStillToBeDone(t *testing.T) {
	p := newIngestProject(t, []string{"mon", "ci"}, "ci")
	writeFile(t, p.path(hostsPasswordFile), hostsPassword)
	const configure = "configure the hosts, which send there from then on: autark8s host configure host-1"
	left := func(out string) []string {
		_, list, _ := strings.Cut(out, "left for you:\n")
		var lines []string
		for line := range strings.Lines(list) {
			lines = append(lines, strings.TrimSpace(line))
		}
		return lines
	}
	addLGTM := func(cluster string) string {
		return "add LGTM to " + cluster + ", which receives the telemetry: autark8s cluster component add " + cluster + " app:lgtm"
	}
	is := func(when string, got []string, want ...string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s leaves:\n%s\nwant:\n%s", when, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	set := func(args ...string) []string {
		t.Helper()
		return left(p.must(t, append([]string{"observability", "set", "--apply"}, args...)...))
	}

	is("a new ingest", set("--cluster", "mon"), configure, addLGTM("mon"))
	p.must(t, "cluster", "component", "add", "mon", "app:lgtm")
	is("the same ingest", set("--cluster", "mon"), configure)
	is("the address it has already", set("--cluster", "mon", "--url", "https://mon."+ingestZone), configure)
	p.states(t, map[string]any{"cluster": "mon", "url": "https://mon." + ingestZone})
	got := set("--cluster", "ci")
	if len(got) != 4 || !strings.HasPrefix(got[2], "mon runs no Alloy: it lacks its credential") {
		t.Fatalf("another cluster leaves:\n%s", strings.Join(got, "\n"))
	}
	is("another cluster", slices.Delete(got, 2, 3), configure, addLGTM("ci"),
		"mon still runs LGTM, under the new address, and is not the ingest: take lgtm out of kubernetes/mon/apps/kustomization.yaml when you no longer need it")
}

func TestAChangedAddressNamesTheCredentialsMadeForTheOldOne(t *testing.T) {
	p := newIngestProject(t, []string{"mon", "ci", "prod"}, "mon", "ci")
	const replace = "if the new one uses another"
	for _, c := range []struct {
		args  []string
		names []string // the clusters whose credential is named
	}{
		{[]string{"--url", ingestOutside}, nil},
		{[]string{"--url", ingestOutside}, nil},
		{[]string{"--cluster", "mon", "--url", ingestOutside}, nil},
		{[]string{"--cluster", "mon"}, []string{"ci"}},
		{[]string{"--url", ingestOutside}, []string{"mon", "ci"}},
	} {
		out := p.must(t, append(append([]string{"observability", "set"}, c.args...), "--apply")...)
		if strings.Contains(out, replace) != (len(c.names) > 0) {
			t.Errorf("%v:\n%s", c.args, out)
		}
		for _, line := range strings.Split(out, "\n") {
			if !strings.Contains(line, replace) {
				continue
			}
			for _, name := range []string{"mon", "ci", "prod"} {
				if named := strings.Contains(line, p.credential(name)); named != slices.Contains(c.names, name) {
					t.Errorf("%v: names %s: %v\n%s", c.args, name, named, line)
				}
			}
		}
	}
}

func TestSyncSaysWhatKeepsAClusterFromItsAlloy(t *testing.T) {
	p := newIngestProject(t, []string{"mon", "ci"})
	p.must(t, "observability", "set", "--cluster", "mon", "--apply")

	saysAll(t, p.must(t, "cluster", "sync", "ci", "--files-only"), "ci runs no Alloy", p.credential("ci"), "autark8s secret new --k8s-secret alloy/alloy-ingest")
	p.runs(t, "ci", noAlloy)

	if _, err := kustomization.Add(p.path(p.own("ci")), []kustomization.Entry{{List: "resources", Value: platformAlloy}}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(p.path(p.own("ci")))
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"cluster", "sync", "ci", "--files-only"}, {"observability", "set", "--url", ingestOutside, "--apply"}} {
		saysAll(t, p.must(t, args...), "ci lists Alloy itself in "+p.own("ci"))
	}
	if after, _ := os.ReadFile(p.path(p.own("ci"))); string(after) != string(before) {
		t.Errorf("changed a kustomization that lists Alloy itself:\n%s", after)
	}
}

// writtenFiles is what the project's files hold, by their path in it, without git's own and the edited autark8s.yaml.
func (p ingestProject) writtenFiles(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{}
	for path, content := range projectTree(t, p.root) {
		rel, err := filepath.Rel(p.root, path)
		if err != nil {
			t.Fatal(err)
		}
		if rel != "autark8s.yaml" && rel != ".git" && !strings.HasPrefix(rel, ".git/") {
			files[rel] = content
		}
	}
	return files
}

func TestAnIngestWithoutAnAddressCanBeGivenOne(t *testing.T) {
	p := newIngestProject(t, nil)
	p.edit(t, "autark8s.yaml", func(project map[string]any) {
		project["observability"] = map[string]any{"ingest": map[string]any{"cluster": "mon"}}
		delete(project["dns"].(map[string]any)["infra"].(map[string]any), "zone")
	})
	saysAll(t, p.must(t, "observability", "set", "--cluster", "mon", "--url", ingestOutside, "--apply"), "sends its telemetry to: the cluster mon\n")
	p.states(t, map[string]any{"cluster": "mon", "url": ingestOutside})
}

func TestAClusterThatStatesNoSignalsIsNamed(t *testing.T) {
	p := newIngestProject(t, []string{"mon", "ci"}, "ci")
	p.edit(t, "topology/clusters/ci.yaml", func(c map[string]any) { delete(c, "telemetry") })
	saysAll(t, p.must(t, "observability", "set", "--url", ingestOutside, "--apply"), "ci runs no Alloy: it states no signals", "topology/clusters/ci.yaml")
	saysAll(t, p.must(t, "cluster", "sync", "ci", "--files-only"), "ci runs no Alloy: it states no signals")
	p.runs(t, "ci", noAlloy)
	p.edit(t, "topology/clusters/ci.yaml", func(c map[string]any) { c["telemetry"] = map[string]any{"signals": []any{}} })
	if out := p.must(t, "cluster", "sync", "ci", "--files-only"); strings.Contains(out, "states no signals") {
		t.Errorf("names a cluster that says it sends nothing:\n%s", out)
	}
}

func TestAnIngestEditedByHandGivesTheFilesTheCommandWrites(t *testing.T) {
	byHand := newIngestProject(t, []string{"mon", "ci"}, "ci")
	command := byHand.copied(t)
	for _, step := range []struct {
		name   string
		ingest map[string]any
		args   []string
	}{
		{"stated", map[string]any{"cluster": "mon"}, []string{"set", "--cluster", "mon"}},
		{"changed", map[string]any{"url": ingestOutside}, []string{"set", "--url", ingestOutside}},
		{"dropped", nil, []string{"unset"}},
	} {
		byHand.edit(t, "autark8s.yaml", func(project map[string]any) {
			delete(project, "observability")
			if step.ingest != nil {
				project["observability"] = map[string]any{"ingest": step.ingest}
			}
		})
		out, err := byHand.check()
		if err == nil {
			t.Errorf("%s: check passes while the clusters' files are behind", step.name)
		}
		saysAll(t, out, "autark8s cluster sync mon", "autark8s cluster sync ci")
		for _, cluster := range []string{"mon", "ci"} {
			byHand.must(t, "cluster", "sync", cluster, "--files-only")
		}
		byHand.passesCheck(t)

		command.must(t, append(append([]string{"observability"}, step.args...), "--apply")...)
		got, want := byHand.writtenFiles(t), command.writtenFiles(t)
		for path := range want {
			if _, ok := got[path]; !ok {
				t.Errorf("%s: by hand there is no %s", step.name, path)
			}
		}
		for path := range got {
			if got[path] != want[path] {
				t.Errorf("%s: %s is not as the command writes it", step.name, path)
			}
		}
	}
}

func TestObservabilityUnsetSaysNothingOfHostsWhereThereAreNone(t *testing.T) {
	p := newIngestProject(t, nil)
	p.must(t, "observability", "set", "--url", ingestOutside, "--apply")
	if err := os.Remove(p.path("topology/hosts/host-1.yaml")); err != nil {
		t.Fatal(err)
	}
	if out := p.must(t, "observability", "unset", "--apply"); strings.Contains(out, "left for you") || strings.Contains(out, "host configure") {
		t.Errorf("leaves something to do in a project with no hosts:\n%s", out)
	}
}
