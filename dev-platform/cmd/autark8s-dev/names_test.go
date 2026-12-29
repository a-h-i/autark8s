// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

func TestNamesSelectTheSwitchThenItsServer(t *testing.T) {
	other := web
	other.Namespace, other.ID = "other", "srv-1111"
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/servers":
			answer(protocol.ServerList{Servers: []protocol.Server{other, web}})(w, r)
		case "/v1/vswitches":
			answer(protocol.ProviderVSwitchList{VSwitches: []protocol.ProviderVSwitch{private}})(w, r)
		default:
			answer(private)(w, r)
		}
	})
	t.Setenv("AUTARK8S_DEV_NAMESPACE", "")
	status, _, stderr := cli("server", "show", "web-1", "--json")
	var failure protocol.ErrorBody
	if status != 1 || json.Unmarshal([]byte(stderr), &failure) != nil || failure.Error == nil || !strings.Contains(failure.Error.Message, "--namespace") || !strings.Contains(stderr, "dev") || !strings.Contains(stderr, "other") {
		t.Fatalf("exit %d: %s", status, stderr)
	}
	for _, verb := range []string{"attach", "detach"} {
		status, _, stderr = cli("vswitch", verb, "private", "web-1")
		if status != 0 || (*requests)[len(*requests)-1].path != "/v1/vswitches/vsw-91c2/servers/srv-7f3a" {
			t.Fatalf("%s: %s %+v", verb, stderr, *requests)
		}
	}
}

func TestRemovalByNameNeedsAnExplicitNamespace(t *testing.T) {
	t.Setenv("AUTARK8S_DEV_NAMESPACE", "dev")
	requests := fakeEngine(t, answer(protocol.ServerList{Servers: []protocol.Server{web}}))
	for _, args := range [][]string{{"web-1"}, {"web-1", "-n", "other"}, {"", "-n", "dev"}, {"srv-7f3a", "-n", "other"}} {
		status, _, stderr := cli(append([]string{"server", "rm"}, args...)...)
		if status == 0 || !strings.Contains(stderr, "namespace") {
			t.Errorf("%v: %d %q", args, status, stderr)
		}
	}
	for _, r := range *requests {
		if r.method != "GET" {
			t.Fatalf("unsafe request %+v", r)
		}
	}
}

func TestNamesFollowCurrentOwnershipAndExactIDsWin(t *testing.T) {
	t.Setenv("AUTARK8S_DEV_NAMESPACE", "dev")
	alias := web
	alias.Name, alias.ID = web.ID, "srv-1111"
	list := []protocol.Server{alias, web}
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			answer(protocol.ServerList{Servers: list})(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	for _, want := range []string{web.ID, alias.ID} {
		status, _, stderr := cli("server", "rm", web.ID, "-n", "dev")
		if status != 0 || (*requests)[len(*requests)-1].path != "/v1/servers/"+want {
			t.Fatalf("%s: %s %+v", want, stderr, *requests)
		}
		list = []protocol.Server{alias}
	}
}

func withInventory(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			next(w, r)
			return
		}
		switch r.URL.Path {
		case "/v1/servers":
			answer(protocol.ServerList{Servers: []protocol.Server{web}})(w, r)
		case "/v1/vswitches":
			answer(protocol.ProviderVSwitchList{VSwitches: []protocol.ProviderVSwitch{private}})(w, r)
		default:
			next(w, r)
		}
	}
}

func TestTabOmitsNamesShadowedByIDs(t *testing.T) {
	alias := web
	alias.Name, alias.ID = web.ID, "srv-1111"
	fakeEngine(t, answer(protocol.ServerList{Servers: []protocol.Server{alias, web}}))
	got := tab(t, "server", "rm", "")
	if len(got) != 3 || got[0] != "srv-1111\tsrv-7f3a, dev, running" || got[1] != "srv-7f3a\tweb-1, dev, running" || got[2] != "web-1\tsrv-7f3a, dev, running" {
		t.Fatalf("offered %q", got)
	}
}

func TestNameScopeAndJSON(t *testing.T) {
	other := web
	other.Namespace, other.ID = "other", "srv-1111"
	t.Setenv("AUTARK8S_DEV_NAMESPACE", "other")
	fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/servers":
			answer(protocol.ServerList{Servers: []protocol.Server{web, other}})(w, r)
		case "/v1/servers/srv-1111":
			answer(other)(w, r)
		case "/v1/servers/srv-7f3a":
			answer(web)(w, r)
		default:
			http.NotFound(w, r)
		}
	})
	for args, want := range map[string]string{"web-1": other.ID, "web-1 -n dev": web.ID, "srv-7f3a": web.ID} {
		status, out, stderr := cli(append([]string{"server", "show", "--json"}, strings.Fields(args)...)...)
		var got protocol.Server
		if status != 0 || stderr != "" || json.Unmarshal([]byte(out), &got) != nil || got.ID != want {
			t.Errorf("%s: %d %q %q", args, status, out, stderr)
		}
	}
}

func TestSwitchRemovalByName(t *testing.T) {
	t.Setenv("AUTARK8S_DEV_NAMESPACE", "dev")
	requests := fakeEngine(t, withInventory(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	if status, _, stderr := cli("vswitch", "rm", "private"); status == 0 || !strings.Contains(stderr, "--namespace") || len(*requests) != 0 {
		t.Fatalf("exit %d: %s %+v", status, stderr, *requests)
	}
	status, _, stderr := cli("vswitch", "rm", "private", "-n", "dev")
	if status != 0 || len(*requests) != 2 || (*requests)[1].method != "DELETE" || (*requests)[1].path != "/v1/vswitches/vsw-91c2" {
		t.Fatalf("exit %d: %s %+v", status, stderr, *requests)
	}
}

func TestRemovalRejectsAnIncompleteMatch(t *testing.T) {
	broken := web
	broken.ID = ""
	requests := fakeEngine(t, answer(protocol.ServerList{Servers: []protocol.Server{broken}}))
	status, _, stderr := cli("server", "rm", "web-1", "-n", "dev")
	if status == 0 || !strings.Contains(stderr, "incomplete") || len(*requests) != 1 || (*requests)[0].method != "GET" {
		t.Fatalf("exit %d: %s %+v", status, stderr, *requests)
	}
}
