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
		saysAll(t, p.must(t, "observability", "set", "--url", ingestOutside), "set observability.ingest.url to "+ingestOutside+"\n", "telemetry goes to "+ingestOutside+"\n", "--apply")
	})
	p.must(t, "observability", "set", "--cluster", "mon", "--url", ingestOutside, "--apply")
	p.bringsUpLGTM(t, "mon")

	p.onlyChanges(t, func() {
		saysAll(t, p.must(t, "observability", "set", "--cluster", "later", "--apply"),
			"set observability.ingest.cluster to later, in place of mon\n", "remove observability.ingest.url, which was "+ingestOutside+"\n",
			"telemetry goes to https://later."+ingestZone+", in place of "+ingestOutside+"\n",
			"mon still runs LGTM", "next: `autark8s cluster add later`\n")
	}, "autark8s.yaml")
	p.states(t, map[string]any{"cluster": "later"})

	p.sendsByHand(t, "ci")
	p.unchanged(t, func() {
		saysAll(t, p.must(t, "observability", "set", "--cluster", "later", "--apply"), "autark8s.yaml states this already: telemetry goes to https://later."+ingestZone+", the cluster later\n")
	})

	p.must(t, "observability", "set", "--cluster", "ci", "--apply")
	p.takesLineOut(t, appsOf("mon"))
	p.takesLineOut(t, alertsOf("mon"))
	p.bringsUpLGTM(t, "ci")
	p.runs(t, "ci", localAlloy)
	p.must(t, "observability", "set", "--cluster", "later", "--apply")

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
		for _, cluster := range []string{"mon", "ci", "prod"} {
			p.syncs(t, cluster)
		}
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
	saysAll(t, p.must(t, "cluster", "sync", "ci", "--files-only"), "ci lists Alloy itself in "+p.own("ci"))
	if after, _ := os.ReadFile(p.path(p.own("ci"))); string(after) != string(before) {
		t.Errorf("changed a kustomization that lists Alloy itself:\n%s", after)
	}
}

func TestAnIngestWithoutAnAddressCanBeGivenOne(t *testing.T) {
	t.Parallel()
	p := newIngestProject(t, nil)
	p.edit(t, "autark8s.yaml", func(project map[string]any) {
		project["observability"] = map[string]any{"ingest": map[string]any{"cluster": "mon"}}
		delete(project["dns"].(map[string]any)["infra"].(map[string]any), "zone")
	})
	saysAll(t, p.must(t, "observability", "set", "--cluster", "mon", "--url", ingestOutside, "--apply"), "set observability.ingest.url to "+ingestOutside+"\n", "telemetry goes to "+ingestOutside+"\n")
	p.states(t, map[string]any{"cluster": "mon", "url": ingestOutside})
}

func TestAClusterThatStatesNoSignalsIsNamed(t *testing.T) {
	t.Parallel()
	p := newIngestProject(t, []string{"mon", "ci"}, "ci")
	p.edit(t, "topology/clusters/ci.yaml", func(c map[string]any) { delete(c, "telemetry") })
	saysAll(t, p.must(t, "observability", "set", "--url", ingestOutside, "--apply"), "ci states no signals and sends nothing: autark8s cluster signal add ci <signal>\n")
	saysAll(t, p.must(t, "cluster", "sync", "ci", "--files-only"), "ci runs no Alloy: it states no signals")
	p.runs(t, "ci", noAlloy)
	p.edit(t, "topology/clusters/ci.yaml", func(c map[string]any) { c["telemetry"] = map[string]any{"signals": []any{}} })
	if out := p.must(t, "cluster", "sync", "ci", "--files-only"); strings.Contains(out, "states no signals") {
		t.Errorf("names a cluster that says it sends nothing:\n%s", out)
	}
}

func TestAnIngestEditedByHandIsBroughtInByTheSyncs(t *testing.T) {
	t.Parallel()
	byHand := newIngestProject(t, []string{"mon", "ci"}, "ci")
	byHand.hostsHavePassword(t, hostsByHand)
	for _, step := range []struct {
		name   string
		ingest map[string]any
	}{
		{"stated", map[string]any{"cluster": "mon"}},
		{"changed", map[string]any{"url": ingestOutside}},
		{"dropped", nil},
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
		old     = "      remove observability.ingest.cluster, which was Mon_1\n"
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
		step          string // the line of its step
		refused       string // the whole error
	}{
		"unset": {"{ ingest: { cluster: Mon_1 } }", []string{"unset"},
			old, ""},
		"set an address": {"{ ingest: { cluster: Mon_1 } }", []string{"set", "--url", "https://x.example.com"},
			old + "      set observability.ingest.url to https://x.example.com\n", ""},
		"an old name that could act on a terminal": {`{ ingest: { cluster: "a\u001b[2J" } }`, []string{"unset"},
			"      remove observability.ingest.cluster, which was a?[2J\n", ""},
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
			switch {
			case c.refused == "":
				if err != nil || !strings.Contains(out, c.step) {
					t.Errorf("shows %q, %v; want %q", out, err, c.step)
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

func TestASelfSignedIngestIsWarnedOfAndASenderIsNot(t *testing.T) {
	t.Parallel()
	p := newIngestProject(t, []string{"mon", "ci"}, "ci")
	for _, cluster := range []string{"mon", "ci"} {
		p.edit(t, topology(cluster), func(c map[string]any) {
			c["certificates"] = map[string]any{"issuers": []any{"selfsigned"}}
		})
	}
	out := p.must(t, "observability", "set", "--cluster", "mon", "--apply")
	saysAll(t, out, "selfsigned is the default issuer of mon, which receives the telemetry")
	out += p.must(t, "cluster", "sync", "ci", "--files-only")
	if strings.Contains(out, "default issuer of ci") {
		t.Errorf("warns of a cluster that only sends:\n%s", out)
	}
	saysAll(t, p.must(t, "cluster", "sync", "mon", "--files-only"), "selfsigned becomes the default issuer of mon, which receives the telemetry")
}
