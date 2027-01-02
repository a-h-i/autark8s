// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package ingest

import (
	"maps"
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
	t.Parallel()
	p := newIngestProject(t, []string{"mon", "ci"}, "ci")
	p.unchanged(t, func() {
		out := p.must(t, "observability", "set", "--url", ingestOutside)
		saysAll(t, out, "the project sends its telemetry to: nowhere", "it would send it to:                 "+ingestOutside, "would change autark8s.yaml", "--apply")
	})

	out := p.must(t, "observability", "set", "--cluster", "mon", "--url", ingestOutside, "--apply")
	saysAll(t, out, "autark8s host configure host-1", "mon does not run LGTM yet", "autark8s cluster sync mon")
	if n := strings.Count(out, "generated/observability-vars.yaml"); n > 2 {
		t.Errorf("names the shared settings %d times:\n%s", n, out)
	}
	p.bringsUpLGTM(t, "mon")

	out = p.must(t, "observability", "set", "--cluster", "later", "--apply")
	saysAll(t, out, ingestOutside+", the cluster mon", "https://later."+ingestZone+", the cluster later",
		"autark8s cluster add later", "mon still runs LGTM", "created "+p.credential("mon"), "the ingest learns the password of mon once later runs LGTM")
	p.states(t, map[string]any{"cluster": "later"})

	p.must(t, "observability", "set", "--cluster", "ci", "--apply")
	p.runs(t, "ci", noAlloy)
	p.takesLineOut(t, appsOf("mon"))
	p.takesLineOut(t, alertsOf("mon"))
	p.bringsUpLGTM(t, "ci")
	p.runs(t, "ci", localAlloy)
	p.must(t, "observability", "set", "--cluster", "later", "--apply")

	out = p.must(t, "observability", "set", "--cluster", "later")
	saysAll(t, out, "states https://later."+ingestZone+", the cluster later already", "autark8s cluster add later")

	for want, args := range map[string][]string{
		"at least one of the flags": {"set"},
		"is not a cluster's name":   {"set", "--cluster", "Mon_1"},
		"observability.ingest.url":  {"set", "--url", "http://plain.example.com"},
		"the cluster ci runs LGTM,": {"unset", "--apply"},
	} {
		p.unchanged(t, func() {
			if out, err := p.says(t, nil, append([]string{"observability"}, args...)...); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%v: %v, want an error saying %q\n%s", args, err, want, out)
			}
		})
	}
}

func TestObservabilitySetLeavesOnlyWhatIsStillToBeDone(t *testing.T) {
	t.Parallel()
	p := newIngestProject(t, []string{"mon", "ci"}, "ci")
	p.hostsHavePassword(t, hostsByHand)
	const configure = "configure the hosts, which send there from then on: autark8s host configure host-1"
	left := func(out string) []string {
		_, list, _ := strings.Cut(out, "left for you:\n")
		var lines []string
		for line := range strings.Lines(list) {
			lines = append(lines, strings.TrimSpace(line))
		}
		return lines
	}
	// Each want is how a line starts.
	is := func(when string, got []string, want ...string) {
		t.Helper()
		if !slices.EqualFunc(got, want, strings.HasPrefix) {
			t.Errorf("%s leaves:\n%s\nwant:\n%s", when, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	set := func(args ...string) []string {
		t.Helper()
		return left(p.must(t, append([]string{"observability", "set", "--apply"}, args...)...))
	}

	is("a new ingest", set("--cluster", "mon"), configure,
		"mon does not run LGTM yet", "infra:envoy-gateway", lgtmOf("mon")+grafanasKey, lgtmOf("mon")+theStore, lgtmOf("mon")+theStoreRoute, lgtmOf("mon")+theStoresKey, lgtmOf("mon")+theSwitch,
		"kubernetes/settings/operator-oidc-vars.yaml", lgtmOf("mon")+"alertmanager-egress.yaml")
	p.bringsUpLGTM(t, "mon")
	is("the same ingest", set("--cluster", "mon"), configure)
	is("the address it has already", set("--cluster", "mon", "--url", "https://mon."+ingestZone), configure)
	p.states(t, map[string]any{"cluster": "mon", "url": "https://mon." + ingestZone})
	is("another cluster", set("--cluster", "ci"), configure,
		"ci does not run LGTM yet", "mon still lists an LGTM, and a project runs one at a time: take `lgtm`, or your folder that takes it in, out of "+appsOf("mon"),
		"infra:envoy-gateway", lgtmOf("ci")+grafanasKey, lgtmOf("ci")+theStore, lgtmOf("ci")+theStoreRoute, lgtmOf("ci")+theStoresKey, lgtmOf("ci")+theSwitch,
		"kubernetes/settings/operator-oidc-vars.yaml", lgtmOf("ci")+"alertmanager-egress.yaml")
}

func TestAChangedAddressNamesTheCredentialsMadeForTheOldOne(t *testing.T) {
	t.Parallel()
	p := newIngestProject(t, []string{"mon", "ci", "prod"}, "mon", "ci")
	const replace = "if the new one uses another"
	for _, c := range []struct {
		args  []string
		names []string // the clusters whose credential is named
	}{
		{[]string{"--url", ingestOutside}, []string{"mon", "ci"}},
		{[]string{"--url", ingestOutside}, nil},
		{[]string{"--cluster", "mon", "--url", ingestOutside}, nil},
		{[]string{"--cluster", "mon"}, []string{"ci", "prod"}},
		{[]string{"--url", ingestOutside}, []string{"mon", "ci", "prod"}},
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
	t.Parallel()
	p := newIngestProject(t, []string{"mon", "ci"})
	p.must(t, "observability", "set", "--url", ingestOutside, "--apply")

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
	t.Parallel()
	p := newIngestProject(t, nil)
	p.edit(t, "autark8s.yaml", func(project map[string]any) {
		project["observability"] = map[string]any{"ingest": map[string]any{"cluster": "mon"}}
		delete(project["dns"].(map[string]any)["infra"].(map[string]any), "zone")
	})
	saysAll(t, p.must(t, "observability", "set", "--cluster", "mon", "--url", ingestOutside, "--apply"), "sends its telemetry to: the cluster mon\n")
	p.states(t, map[string]any{"cluster": "mon", "url": ingestOutside})
}

func TestAClusterThatStatesNoSignalsIsNamed(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	byHand := newIngestProject(t, []string{"mon", "ci"}, "ci")
	byHand.hostsHavePassword(t, hostsByHand)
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
	t.Parallel()
	p := newIngestProject(t, nil)
	p.must(t, "observability", "set", "--url", ingestOutside, "--apply")
	if err := os.Remove(p.path("topology/hosts/host-1.yaml")); err != nil {
		t.Fatal(err)
	}
	if out := p.must(t, "observability", "unset", "--apply"); strings.Contains(out, "left for you") || strings.Contains(out, "host configure") {
		t.Errorf("leaves something to do in a project with no hosts:\n%s", out)
	}
}

// The file alone is enough: with no cluster, the two commands read nothing else.
func TestObservabilityGetsPastABadNameOfTheOldIngest(t *testing.T) {
	t.Parallel()
	const (
		zone    = "dns: { infra: { zone: infra.example.com } }\n"
		grammar = "\" is not a cluster's name: lower-case letters, digits and dashes, starting with a letter"
		badURL  = "autark8s.yaml: observability.ingest.url must be https://<host>[/<path>], with no port, query or trailing slash"
		sends   = "the project sends its telemetry to: https://Mon_1.infra.example.com, the cluster Mon_1\n"
	)
	project := func(t *testing.T, observability string) string {
		t.Helper()
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "autark8s.yaml"), []byte(zone+"observability: "+observability+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return root
	}
	for name, c := range map[string]struct {
		observability string
		args          []string
		first         string // the first three lines of what it shows
		refused       string // the whole error
	}{
		"unset": {"{ ingest: { cluster: Mon_1 } }", []string{"unset"},
			sends + "it would send it to:                 nowhere\nwould change autark8s.yaml\n", ""},
		"set an address": {"{ ingest: { cluster: Mon_1 } }", []string{"set", "--url", "https://x.example.com"},
			sends + "it would send it to:                 https://x.example.com, outside the project\nwould change autark8s.yaml\n", ""},
		"an old name that could act on a terminal": {`{ ingest: { cluster: "a\u001b[2J" } }`, []string{"unset"},
			"the project sends its telemetry to: https://a?[2J.infra.example.com, the cluster a?[2J\nit would send it to:                 nowhere\nwould change autark8s.yaml\n", ""},
		"a new bad name": {"{ ingest: { cluster: Mon_1 } }", []string{"set", "--cluster", "2ci"}, "", "\"2ci" + grammar},
		"base_remote_url beside it": {"{ base_remote_url: https://x.example.com, ingest: { cluster: 1ci } }", []string{"unset"}, "",
			"this project has not moved to observability.ingest:\n  autark8s.yaml has observability.base_remote_url"},
		"a bad url in the file": {"{ ingest: { cluster: 1ci, url: http://x.example.com } }", []string{"unset"}, "", badURL},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := project(t, c.observability)
			before := projectTree(t, root)
			out, err := run(t, append([]string{"--project", root, "observability"}, c.args...)...)
			said := ""
			if err != nil {
				said = err.Error()
			}
			shown := strings.SplitAfterN(out, "\n", 4)
			switch {
			case c.refused == "":
				if got := strings.Join(shown[:min(3, len(shown))], ""); got != c.first {
					t.Errorf("shows %q, %v; want %q", out, err, c.first)
				}
			case name == "base_remote_url beside it":
				if !strings.HasPrefix(said, c.refused) {
					t.Errorf("got %q, want it to start %q", said, c.refused)
				}
			case said != c.refused:
				t.Errorf("got %q, want %q", said, c.refused)
			}
			if !maps.Equal(before, projectTree(t, root)) {
				t.Error("changed the project without --apply")
			}
		})
	}
}

func TestTheIngestComesAndGoesWithoutThePeriods(t *testing.T) {
	t.Parallel()
	const retention = "  retention:\n    # a quarter\n    clusters:\n      metrics: 90d\n"
	root := t.TempDir()
	file := filepath.Join(root, "autark8s.yaml")
	if err := os.WriteFile(file, []byte("dns: { infra: { zone: infra.example.com } }\nobservability:\n"+retention), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"set", "--url", ingestOutside}, {"unset"}} {
		if out, err := run(t, append([]string{"--project", root, "observability"}, append(args, "--apply")...)...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), retention) {
			t.Errorf("after %v the file is\n%s", args, raw)
		}
		if has := strings.Contains(string(raw), "ingest:"); has != (args[0] == "set") {
			t.Errorf("after %v the file is\n%s", args, raw)
		}
	}
}

func TestObservabilitySetWarnsOfASelfSignedIngest(t *testing.T) {
	t.Parallel()
	p := newIngestProject(t, []string{"mon", "ci"}, "ci")
	p.must(t, "observability", "set", "--cluster", "mon", "--apply")
	for _, cluster := range []string{"mon", "ci"} {
		p.edit(t, topology(cluster), func(c map[string]any) {
			c["certificates"] = map[string]any{"issuers": []any{"selfsigned"}}
		})
	}
	out := p.must(t, "observability", "set", "--cluster", "mon")
	saysAll(t, out, "selfsigned becomes the default issuer of mon, which receives the telemetry")
	if strings.Contains(out, "default issuer of ci") {
		t.Errorf("warns of a cluster that only sends:\n%s", out)
	}
}
