// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"os"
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
