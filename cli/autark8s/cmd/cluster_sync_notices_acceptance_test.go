// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/dns/dnstest"
)

const (
	missingWriterNotice  = "dns: no external-dns or DNS-01 solver for main: run `autark8s cluster dns writer add ci main`\n"
	unsetIdentityNotice  = "info: dns.writers.main is unset; grant zones automatically with `autark8s cluster dns writer add ci main --writer <principal>` (leave unset for a pre-granted writer or Route 53 role)\n"
	unsetIdentityOpening = "info: dns.writers"
)

func TestScenarioSyncNamesTheCommandForAMissingWriter(t *testing.T) {
	p, _ := newDNSProject(t)
	dnstest.Capabilities(t, "fake", "zones", "writer-grants")
	out, err := p.sync(t, noTerminal())
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, out, missingWriterNotice)
	if strings.Contains(out, unsetIdentityOpening) {
		t.Errorf("a cluster with no writer is also told of its identity:\n%s", out)
	}
}

func TestScenarioSyncSaysThatAWritersIdentityIsUnset(t *testing.T) {
	p, _ := newDNSProject(t)
	p.write(t, "kubernetes/ci/controllers/dns-main.sops.yaml", "apiVersion: v1\nkind: Secret\n")
	p.write(t, "kubernetes/ci/configs/kustomization.yaml", "kind: Kustomization\nresources: []\n")
	dnstest.Capabilities(t, "fake", "zones", "writer-grants")
	for _, args := range [][]string{nil, {"--files-only"}} {
		out, err := p.sync(t, noTerminal(), args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if got := strings.Count(out, unsetIdentityNotice); got != 1 {
			t.Errorf("%v: %d lines, want one %q in:\n%s", args, got, unsetIdentityNotice, out)
		}
	}

	dnstest.Capabilities(t, "fake", "zones")
	out, err := p.sync(t, noTerminal())
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(out, unsetIdentityOpening) {
		t.Errorf("a driver that can't grant:\n%s", out)
	}

	dnstest.Capabilities(t, "fake", "zones", "writer-grants")
	const file = "topology/clusters/ci.yaml"
	p.write(t, file, strings.Replace(p.read(t, file), "dns: {app_zones: [dev.example.com]}", "dns: {app_zones: [dev.example.com], writers: {main: ci-writer}}", 1))
	out, err = p.sync(t, noTerminal())
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	contains(t, p.read(t, file), "ci-writer")
	if strings.Contains(out, unsetIdentityOpening) {
		t.Errorf("a stated identity:\n%s", out)
	}
}
