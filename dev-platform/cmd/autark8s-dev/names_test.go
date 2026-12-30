// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"encoding/json"
	"net/http"
	"slices"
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
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/servers/srv-7f3a" {
			answer(web)(w, r)
			return
		}
		answer(protocol.ServerList{Servers: []protocol.Server{web}})(w, r)
	})
	for _, args := range [][]string{{"web-1"}, {"web-1", "-n", ""}, {"", "-n", "dev"}, {"srv-7f3a", "-n", "other"}} {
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

func TestASwitchIDOutsideTheGivenNamespaceIsNotRemoved(t *testing.T) {
	requests := fakeEngine(t, answer(private))
	status, _, stderr := cli("vswitch", "rm", "vsw-91c2", "-n", "other")
	if status != 1 || !strings.Contains(stderr, "vsw-91c2 is in namespace dev, outside namespace other") || len(*requests) != 1 || (*requests)[0].method != "GET" {
		t.Fatalf("exit %d: %s %+v", status, stderr, *requests)
	}
}

func TestGoneIDNeverSelectsAnotherServerByName(t *testing.T) {
	alias := web
	alias.Name, alias.ID = web.ID, "srv-1111"
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/servers" {
			answer(protocol.ServerList{Servers: []protocol.Server{alias}})(w, r)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		answer(protocol.ErrorBody{Error: &protocol.Error{Code: protocol.CodeNotFound, Source: protocol.SourceEngine, Message: "there is no server srv-7f3a"}})(w, r)
	})
	status, out, stderr := cli("server", "rm", web.ID, "-n", "dev", "--json")
	if status != 0 || out != "" || stderr != "server \"srv-7f3a\" not found in namespace dev, nothing removed\n" || len(*requests) != 1 || (*requests)[0].method != "GET" {
		t.Fatalf("exit %d: %s %s %+v", status, out, stderr, *requests)
	}
}

func TestRemovalOfAbsentResources(t *testing.T) {
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/servers":
			answer(protocol.ServerList{Servers: []protocol.Server{web}})(w, r)
		case "/v1/vswitches":
			answer(protocol.ProviderVSwitchList{})(w, r)
		default:
			w.WriteHeader(http.StatusNotFound)
			answer(protocol.ErrorBody{Error: &protocol.Error{Code: protocol.CodeNotFound, Source: protocol.SourceEngine, Message: "there is no vSwitch vsw-dead"}})(w, r)
		}
	})
	for command, want := range map[string]string{
		"server rm web-1 -n other":   "server \"web-1\" not found in namespace other, nothing removed\n",
		"vswitch rm private -n dev":  "vSwitch \"private\" not found in namespace dev, nothing removed\n",
		"vswitch rm vsw-dead -n dev": "vSwitch \"vsw-dead\" not found in namespace dev, nothing removed\n",
	} {
		status, out, stderr := cli(strings.Fields(command)...)
		if status != 0 || out != "" || stderr != want {
			t.Errorf("%s: exit %d %q %q", command, status, out, stderr)
		}
	}
	for _, r := range *requests {
		if r.method != "GET" {
			t.Fatalf("unsafe request %+v", r)
		}
	}
}

func TestRemovalStillReportsAnUnknownNamespace(t *testing.T) {
	fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		answer(protocol.ErrorBody{Error: &protocol.Error{Code: protocol.CodeNotFound, Source: protocol.SourceEngine, Message: "there is no namespace typo"}})(w, r)
	})
	status, _, stderr := cli("server", "rm", "web", "-n", "typo")
	if status != 1 || !strings.Contains(stderr, "there is no namespace typo") {
		t.Fatalf("exit %d: %s", status, stderr)
	}
}

func TestTabOnlyOffersUsableNames(t *testing.T) {
	t.Setenv("AUTARK8S_DEV_NAMESPACE", "")
	other := web
	other.Namespace, other.ID, other.VM = "other", "srv-1111", protocol.VMStopped
	alias := web
	alias.Name, alias.ID = "srv-dead", "srv-2222"
	fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		list := []protocol.Server{web, alias}
		if r.URL.Query().Get("namespace") == "" {
			list = append(list, other)
		}
		answer(protocol.ServerList{Servers: list})(w, r)
	})
	for line, want := range map[string][]string{
		"server reset ":     {"srv-7f3a", "srv-2222"},
		"server rm ":        {"srv-7f3a", "srv-2222", "srv-1111"},
		"server rm -n dev ": {"srv-7f3a", "web-1", "srv-2222"},
	} {
		got := tab(t, strings.Split(line, " ")...)
		for i, v := range got {
			got[i], _, _ = strings.Cut(v, "\t")
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s offers %q", line, got)
		}
	}
}

func TestTabUsesTheSwitchIDDespiteTheDefaultNamespace(t *testing.T) {
	namesEngine(t)
	t.Setenv("AUTARK8S_DEV_NAMESPACE", "other")
	got := tab(t, "vswitch", "detach", "vsw-91c2", "")
	if !slices.Equal(got, []string{"srv-9e83\thost-1, dev, running", "host-1\tsrv-9e83, dev, running"}) {
		t.Fatalf("offered %q", got)
	}
}

func TestUnknownSwitchNamesTheList(t *testing.T) {
	fakeEngine(t, answer(protocol.ProviderVSwitchList{}))
	status, _, stderr := cli("vswitch", "show", "unknown")
	if status == 0 || !strings.Contains(stderr, "vSwitch") || !strings.Contains(stderr, "autark8s-dev vswitch ls") {
		t.Fatalf("exit %d: %s", status, stderr)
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
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			answer(protocol.ProviderVSwitchList{VSwitches: []protocol.ProviderVSwitch{private}})(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	if status, _, stderr := cli("vswitch", "rm", "private"); status == 0 || !strings.Contains(stderr, "autark8s-dev vswitch rm private -n NAMESPACE") || !strings.Contains(stderr, "AUTARK8S_DEV_NAMESPACE") || len(*requests) != 0 {
		t.Fatalf("exit %d: %s %+v", status, stderr, *requests)
	}
	status, _, stderr := cli("vswitch", "rm", "private", "-n", "dev")
	if status != 0 || len(*requests) != 2 || (*requests)[1].method != "DELETE" || (*requests)[1].path != "/v1/vswitches/vsw-91c2" {
		t.Fatalf("exit %d: %s %+v", status, stderr, *requests)
	}
}

func TestAServerCommandTakesAName(t *testing.T) {
	t.Setenv("AUTARK8S_DEV_NAMESPACE", "")
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/servers" {
			answer(protocol.ServerList{Servers: []protocol.Server{web}})(w, r)
			return
		}
		answer(web)(w, r)
	})
	for _, verb := range []string{"start", "stop", "reset"} {
		*requests = nil
		status, _, stderr := cli("server", verb, "web-1", "-n", "dev")
		if status != 0 || len(*requests) != 2 || (*requests)[1].path != "/v1/servers/srv-7f3a/"+verb {
			t.Errorf("%s: exit %d: %s %+v", verb, status, stderr, *requests)
		}
	}
}
