// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestLiveSyncOnTheDevPlatform runs cluster sync's DNS against a dev platform namespace's DNS service, through the
// RFC 2136 driver on PATH: the API's record falls back into the namespace's zone, then moves once the cluster's zone exists.
func TestLiveSyncOnTheDevPlatform(t *testing.T) {
	namespace := os.Getenv("AUTARK8S_DNS_LIVE_NAMESPACE")
	if namespace == "" {
		t.Skip("AUTARK8S_DNS_LIVE_NAMESPACE=<dev platform namespace> runs it against that namespace's DNS service")
	}
	if _, err := exec.LookPath("autark8s-dns-rfc2136"); err != nil {
		t.Fatal(err)
	}
	var service struct {
		Address string   `json:"address"`
		Zones   []string `json:"zones"`
		Key     struct {
			Name      string `json:"name"`
			Algorithm string `json:"algorithm"`
			Secret    string `json:"secret"`
		} `json:"key"`
	}
	raw, err := exec.Command("autark8s-dev", "service", "show", "dns", "--namespace", namespace, "--json").Output()
	if err == nil {
		err = json.Unmarshal(raw, &service)
	}
	if err != nil {
		t.Fatal(err)
	}
	server, port, _ := strings.Cut(service.Address, ":")
	suffix := service.Zones[0]
	infra, app := "ci."+suffix, "apps."+suffix
	runtime := os.Getenv("XDG_RUNTIME_DIR")
	addZone(t, runtime, namespace, app)

	p := newSyncProject(t, noDisk)
	credentials := filepath.Join(t.TempDir(), "credentials.json")
	secret, err := json.Marshal(map[string]string{"tsig_key_name": service.Key.Name, "tsig_algorithm": service.Key.Algorithm, "tsig_secret": service.Key.Secret})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, credentials, string(secret))
	stubTool(t, "sops", "#!/bin/sh\ncase \"$*\" in *json*) cat "+credentials+" ;; *) printf eA== ;; esac\n")
	p.write(t, "autark8s.yaml", `observability: { base_remote_url: https://ingest.example.com/acme }
repo: { url: "ssh://git@github.com/o/p" }
dns:
  infra: { zone: `+suffix+`, provider: dev }
  providers:
    dev: { driver: rfc2136, settings: { server: `+server+`, port: `+port+` }, credentials: dns/dev.sops.yaml }
  zones:
    `+app+`: { provider: dev }
`)
	p.write(t, "topology/hosts/h6.yaml", "address: 203.0.113.6\n"+p.read(t, "topology/hosts/h6.yaml"))
	p.write(t, "topology/clusters/ci.yaml", "name: ci\nid: 7\napi_hostname: k8s."+infra+"\n"+
		"dns: { app_zones: ["+app+"] }\nnode_pools:\n  controlplane:\n    role: controlplane\n    nodes:\n      "+noDisk+"\n")

	if out, err := p.sync(t, noTerminal(), "--check"); err != nil {
		t.Fatalf("--check: %v\n%s", err, out)
	}
	apply := func(want ...string) {
		t.Helper()
		out, err := p.sync(t, noTerminal(), "--apply")
		t.Log(out)
		if err != nil {
			t.Fatal(err)
		}
		contains(t, out, want...)
		if out, _ := p.sync(t, noTerminal()); strings.Contains(out, "dns: would") {
			t.Errorf("a second sync would change DNS:\n%s", out)
		}
	}
	// The record lands in the suffix, unless a run before left it there; the move below proves it is there.
	apply("there is no zone " + infra)
	addZone(t, runtime, namespace, infra)
	apply("dns: done: write k8s."+infra+" A 203.0.113.6 in "+infra, "dns: done: delete k8s."+infra+" A 203.0.113.6 from "+suffix)
}

// addZone adds a zone to the namespace's DNS service for the length of the test, reaching the engine through the
// runtime folder the test started with.
func addZone(t *testing.T, runtime, namespace, zone string) {
	t.Helper()
	dev := func(args ...string) *exec.Cmd {
		cmd := exec.Command("autark8s-dev", append(args, "--namespace", namespace)...)
		cmd.Env = append(os.Environ(), "XDG_RUNTIME_DIR="+runtime)
		return cmd
	}
	if out, err := dev("zone", "add", zone).CombinedOutput(); err != nil {
		t.Fatalf("zone add %s: %v\n%s", zone, err, out)
	}
	t.Cleanup(func() { _ = dev("zone", "rm", zone).Run() })
}
