// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

type sent struct {
	method, path, body string
}

// fakeEngine answers on the engine's socket in a temporary runtime folder, and keeps what it was sent.
func fakeEngine(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) *[]sent {
	t.Helper()
	runtime, err := os.MkdirTemp("", "cli")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(runtime) })
	t.Setenv("XDG_RUNTIME_DIR", runtime)
	if handler == nil {
		return nil
	}
	if err := os.Mkdir(filepath.Join(runtime, "autark8s-dev"), 0o700); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", filepath.Join(runtime, "autark8s-dev", "engine.sock"))
	if err != nil {
		t.Fatal(err)
	}
	var requests []sent
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		requests = append(requests, sent{r.Method, r.URL.Path, string(body)})
		handler(w, r)
	})}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	return &requests
}

var dev = protocol.Namespace{
	Name:          "dev",
	Network:       3,
	Gateways:      []netip.Prefix{netip.MustParsePrefix("198.51.100.1/24"), netip.MustParsePrefix("203.0.113.1/28")},
	State:         protocol.NamespaceCreated,
	NetworkExists: true,
}

func answer(value any) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(value)
	}
}

func cli(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	status := run(context.Background(), args, &stdout, &stderr)
	return status, stdout.String(), stderr.String()
}

func TestCreateTakesGatewaysAfterTheName(t *testing.T) {
	requests := fakeEngine(t, answer(dev))
	status, stdout, stderr := cli("namespace", "create", "dev", "--gateway", "198.51.100.1/24", "--gateway=203.0.113.1/28")
	if status != 0 {
		t.Fatalf("exit %d: %s", status, stderr)
	}
	want := sent{"PUT", "/v1/namespaces/dev", `{"gateways":["198.51.100.1/24","203.0.113.1/28"]}` + "\n"}
	if len(*requests) != 1 || (*requests)[0].method != want.method || (*requests)[0].path != want.path ||
		strings.TrimSpace((*requests)[0].body) != strings.TrimSpace(want.body) {
		t.Fatalf("sent %+v", *requests)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 2 || strings.Join(strings.Fields(lines[1]), " ") != "dev 3 198.51.100.1/24,203.0.113.1/28 up" {
		t.Fatalf("printed:\n%s", stdout)
	}
}

func TestListPrintsTheTableOrJSON(t *testing.T) {
	creating := protocol.Namespace{Name: "b", Network: 4, Gateways: dev.Gateways[:1], State: protocol.NamespaceCreating}
	down := dev
	down.Name, down.NetworkExists = "c", false
	fakeEngine(t, answer(protocol.NamespaceList{Namespaces: []protocol.Namespace{dev, creating, down}}))
	_, stdout, _ := cli("namespace", "ls")
	var statuses []string
	for _, line := range strings.Split(strings.TrimSpace(stdout), "\n")[1:] {
		fields := strings.Fields(line)
		statuses = append(statuses, fields[len(fields)-1])
	}
	if strings.Join(statuses, " ") != "up creating down" {
		t.Fatalf("printed:\n%s", stdout)
	}
	_, stdout, _ = cli("namespace", "ls", "--json")
	var list protocol.NamespaceList
	if err := json.Unmarshal([]byte(stdout), &list); err != nil || len(list.Namespaces) != 3 {
		t.Fatalf("printed %q: %v", stdout, err)
	}
}

func TestAnErrorPrintsTheEnginesMessage(t *testing.T) {
	fakeEngine(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(protocol.ErrorBody{Error: &protocol.Error{Code: protocol.CodeConflict, Message: "198.51.100.0/24 overlaps 198.51.100.0/24, which namespace a holds"}})
	})
	status, _, stderr := cli("namespace", "create", "b", "--gateway", "198.51.100.1/24")
	if status != 1 || stderr != "autark8s-dev: 198.51.100.0/24 overlaps 198.51.100.0/24, which namespace a holds\n" {
		t.Fatalf("exit %d: %q", status, stderr)
	}
}

func TestWithoutTheEngineItSaysHowToInstallIt(t *testing.T) {
	fakeEngine(t, nil)
	status, _, stderr := cli("namespace", "ls")
	if status != 1 || !strings.Contains(stderr, "systemctl --user enable --now autark8s-dev-engined.socket") {
		t.Fatalf("exit %d: %q", status, stderr)
	}
}

func TestWrongUseSendsNothing(t *testing.T) {
	requests := fakeEngine(t, answer(dev))
	for _, args := range [][]string{
		{},
		{"server", "ls"},
		{"namespace", "create"},
		{"namespace", "create", "a", "b"},
		{"namespace", "create", "a", "--gateway", "198.51.100.1"},
		{"namespace", "create", "a"},
		{"namespace", "rm"},
		{"namespace", "ls", "extra"},
		{"namespace", "rm", "a", "--gateway", "198.51.100.1/24"},
	} {
		if status, _, _ := cli(args...); status != 2 {
			t.Errorf("%v: exit %d, not 2", args, status)
		}
	}
	if len(*requests) != 0 {
		t.Fatalf("sent %+v", *requests)
	}
}

func TestRemoveAndUpSendTheirRequests(t *testing.T) {
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_ = json.NewEncoder(w).Encode(dev)
	})
	if status, _, stderr := cli("namespace", "rm", "dev"); status != 0 {
		t.Fatalf("rm: exit %d: %s", status, stderr)
	}
	if status, _, stderr := cli("namespace", "up", "dev"); status != 0 {
		t.Fatalf("up: exit %d: %s", status, stderr)
	}
	got := []string{(*requests)[0].method + " " + (*requests)[0].path, (*requests)[1].method + " " + (*requests)[1].path}
	if strings.Join(got, ", ") != "DELETE /v1/namespaces/dev, PUT /v1/namespaces/dev/network" {
		t.Fatalf("sent %v", got)
	}
}

func TestWithJSONAFailureIsTheErrorBody(t *testing.T) {
	fakeEngine(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(protocol.ErrorBody{Error: &protocol.Error{Code: protocol.CodeNotFound, Message: "there is no namespace dev", Source: protocol.SourceEngine}})
	})
	for _, args := range [][]string{{"namespace", "up", "dev", "--json"}, {"namespace", "rm", "dev", "--json"}} {
		status, _, stderr := cli(args...)
		var body protocol.ErrorBody
		if err := json.Unmarshal([]byte(stderr), &body); status != 1 || err != nil || body.Error.Code != protocol.CodeNotFound {
			t.Errorf("%v: exit %d, %q", args, status, stderr)
		}
	}
	fakeEngine(t, nil)
	status, _, stderr := cli("namespace", "ls", "--json")
	var body protocol.ErrorBody
	if err := json.Unmarshal([]byte(stderr), &body); status != 1 || err != nil || body.Error.Code != protocol.CodeUnavailable {
		t.Fatalf("without the engine: exit %d, %q", status, stderr)
	}
}
