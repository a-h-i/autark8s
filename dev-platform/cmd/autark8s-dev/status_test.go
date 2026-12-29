// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

func TestStatus(t *testing.T) {
	ended := time.Now().Add(-time.Hour)
	ns := dev
	running := protocol.Server{ID: "srv-1", ServerOrder: protocol.ServerOrder{Name: "web", Address: netip.MustParseAddr("198.51.100.21")}, VM: protocol.VMRunning}
	stopped := protocol.Server{ID: "srv-2", ServerOrder: protocol.ServerOrder{Name: "db"}, VM: protocol.VMStopped}
	failed := protocol.Server{ID: "srv-3", VM: protocol.VMFailed}
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/namespaces/dev":
			answer(ns)(w, r)
		case "/v1/servers":
			answer(protocol.ServerList{Servers: []protocol.Server{running, stopped, failed,
				{ID: "srv-4", State: protocol.ServerCreating}, {ID: "srv-5", State: protocol.ServerRemoving},
			}})(w, r)
		case "/v1/services":
			answer(protocol.ServiceList{Services: []protocol.Service{
				{Kind: "dns", State: "running", Address: "198.51.100.1:10053"},
				{Kind: "acme", State: "running", CertificateEnds: &ended, Directory: "https://ca/directory"},
				{Kind: "oidc", State: "stopped", Issuer: "https://issuer"},
				{Kind: "s3", State: "failed", Endpoint: "https://s3", Address: "198.51.100.1:9000"},
			}})(w, r)
		}
		if r.URL.Path != "/v1/namespaces/dev" && r.URL.Query().Get("namespace") != "dev" {
			t.Errorf("unscoped request %s", r.URL)
		}
	})
	status, out, stderr := cli("status", "--namespace", "dev")
	want := `Namespace dev: up

SERVERS
ID NAME STATUS LOGIN
srv-1 web running ssh root@198.51.100.21
srv-2 db stopped
srv-3 - failed
srv-4 - creating
srv-5 - removing

SERVICES
KIND STATUS ENDPOINT
dns running 198.51.100.1:10053
acme running, its certificate ended https://ca/directory
oidc stopped https://issuer
s3 failed https://s3

db is stopped: autark8s-dev server start srv-2
srv-3 failed: autark8s-dev server console srv-3
srv-4 is being created. If interrupted: autark8s-dev server start srv-4
srv-5 is being removed. If interrupted: autark8s-dev server rm srv-5
acme's certificate ended: autark8s-dev service start acme --namespace dev
s3 failed: autark8s-dev service logs s3 --namespace dev, then autark8s-dev service start s3 --namespace dev
`
	lines := strings.Split(out, "\n")
	for i, line := range lines {
		lines[i] = strings.Join(strings.Fields(line), " ")
	}
	if status != 0 || stderr != "" || strings.Join(lines, "\n") != want {
		t.Fatalf("exit %d, stdout %q, stderr %q", status, out, stderr)
	}
	if !slices.Equal(*requests, []sent{{"GET", "/v1/namespaces/dev", ""}, {"GET", "/v1/servers", ""}, {"GET", "/v1/services", ""}}) {
		t.Errorf("sent %v", *requests)
	}
	ns.NetworkExists = false
	for _, heading := range []string{"down", "creating"} {
		if heading == "creating" {
			ns.State = protocol.NamespaceCreating
		}
		status, out, stderr := cli("status", "-n", "dev")
		if status != 0 || !strings.HasPrefix(out, "Namespace dev: "+heading+". Bring it up with autark8s-dev namespace up dev") || strings.Contains(out, "ssh root@") {
			t.Fatalf("exit %d, stdout %q, stderr %q", status, out, stderr)
		}
	}
}

func TestStatusOfDownNamespace(t *testing.T) {
	fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/namespaces/dev" {
			answer(protocol.Namespace{Name: "dev"})(w, r)
			return
		}
		answer(struct{}{})(w, r)
	})
	status, out, stderr := cli("status", "--namespace", "dev")
	want := `Namespace dev: down. Bring it up with autark8s-dev namespace up dev

SERVERS
No servers. Replace IMAGE with a path or an HTTPS URL.
autark8s-dev server create --namespace dev --image IMAGE

SERVICES
No services.
`
	if status != 0 || out != want || stderr != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", status, out, stderr)
	}
}

func TestStatusUsesTheOnlyNamespace(t *testing.T) {
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/namespaces":
			answer(protocol.NamespaceList{Namespaces: []protocol.Namespace{dev}})(w, r)
		case "/v1/namespaces/dev":
			answer(dev)(w, r)
		case "/v1/services":
			answer(protocol.ServiceList{Services: []protocol.Service{{Kind: "dns", State: "running", Address: "198.51.100.1:10053"}}})(w, r)
		default:
			answer(protocol.ServerList{})(w, r)
		}
	})
	status, out, stderr := cli("status")
	if status != 0 || stderr != "" || !strings.HasPrefix(out, "Namespace dev: up\n") || !strings.Contains(out, "198.51.100.1:10053") {
		t.Fatalf("exit %d, stdout %q, stderr %q, requests %v", status, out, stderr, *requests)
	}
}

func TestStatusAsksWhichNamespace(t *testing.T) {
	requests := fakeEngine(t, answer(protocol.NamespaceList{Namespaces: []protocol.Namespace{dev, {Name: "other"}}}))
	status, out, stderr := cli("status")
	if status != 2 || out != "" || !strings.Contains(stderr, "choose a namespace with --namespace: dev, other") || len(*requests) != 1 {
		t.Fatalf("exit %d, stdout %q, stderr %q, requests %v", status, out, stderr, *requests)
	}
}
