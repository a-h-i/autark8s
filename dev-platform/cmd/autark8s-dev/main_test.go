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
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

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
	Gateways:      []netip.Prefix{netip.MustParsePrefix("198.51.100.1/24"), netip.MustParsePrefix("203.0.113.1/28")},
	State:         protocol.NamespaceCreated,
	NetworkExists: true,
	Suffix:        "dev.u1000.autark8s.internal",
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

func TestAFailureIsPrintedWithoutTerminalControls(t *testing.T) {
	fakeEngine(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(protocol.ErrorBody{Error: &protocol.Error{Code: protocol.CodeInternal, Message: "QEMU:\x1b[2J one\r\n\u009btwo ☺"}})
	})
	if status, stdout, stderr := cli("server", "start", "srv-1"); status != 1 || stdout != "" || stderr != "autark8s-dev: QEMU:[2J one\ntwo ☺\n" {
		t.Fatalf("exit %d, output %q, error %q", status, stdout, stderr)
	}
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
	if len(lines) != 2 || strings.Join(strings.Fields(lines[1]), " ") != "dev 198.51.100.1/24,203.0.113.1/28 dev.u1000.autark8s.internal up" {
		t.Fatalf("printed:\n%s", stdout)
	}
}

func TestListPrintsTheTableOrJSON(t *testing.T) {
	creating := protocol.Namespace{Name: "b", Gateways: dev.Gateways[:1], State: protocol.NamespaceCreating}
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
	if status != 1 || !strings.Contains(stderr, "systemctl --user start autark8s-dev-engined.socket") {
		t.Fatalf("exit %d: %q", status, stderr)
	}
}

func TestACommandEndsWithItsContext(t *testing.T) {
	requests := fakeEngine(t, answer(dev))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stdout, stderr bytes.Buffer
	if status := run(ctx, []string{"namespace", "up", "dev"}, &stdout, &stderr); status != 1 || len(*requests) != 0 {
		t.Fatalf("exit %d, sent %+v: %q", status, *requests, stderr.String())
	}
}

func TestACancelledContextStopsAWaitingRequest(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	fakeEngine(t, func(http.ResponseWriter, *http.Request) { <-release })
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	ended := make(chan int, 1)
	go func() {
		var stdout, stderr bytes.Buffer
		ended <- run(ctx, []string{"server", "stop", "srv-1"}, &stdout, &stderr)
	}()
	select {
	case status := <-ended:
		if status != 1 {
			t.Errorf("exit %d, want 1", status)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the request still waits 10 seconds after its context ended")
	}
}

func TestASignalEndsTheCommandSilentlyWith128AndItsNumber(t *testing.T) {
	for _, c := range []struct {
		signal syscall.Signal
		status int
	}{{syscall.SIGINT, 130}, {syscall.SIGTERM, 143}} {
		t.Run(c.signal.String(), func(t *testing.T) {
			release := make(chan struct{})
			defer close(release)
			waiting := make(chan struct{})
			fakeEngine(t, func(http.ResponseWriter, *http.Request) { close(waiting); <-release })
			ctx, stop := untilSignal(context.Background(), c.signal)
			defer stop()
			ended := make(chan int, 1)
			var stdout, stderr bytes.Buffer
			go func() { ended <- run(ctx, []string{"server", "stop", "srv-1"}, &stdout, &stderr) }()
			<-waiting
			if err := syscall.Kill(os.Getpid(), c.signal); err != nil {
				t.Fatal(err)
			}
			select {
			case status := <-ended:
				if status != c.status || stdout.Len() != 0 || stderr.Len() != 0 {
					t.Fatalf("exit %d, printed %q and %q", status, stdout.String(), stderr.String())
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the request still waits 10 seconds after the signal")
			}
		})
	}
}

func TestWrongUseSendsNothing(t *testing.T) {
	requests := fakeEngine(t, answer(dev))
	for _, args := range [][]string{
		{},
		{"pool", "ls"},
		{"service", "ls", "dns"},
		{"service", "start"},
		{"service", "logs", "--namespace", "dev"},
		{"server", "logs"},
		{"server", "logs", "srv-1", "extra"},
		{"record", "add", "api", "--namespace", "dev"},
		{"record", "ls", "api", "--namespace", "dev"},
		{"record", "rm", "api"},
		{"zone", "ls", "--namespace", "dev", "extra"},
		{"zone", "rm", "--namespace", "dev"},
		{"repo", "ls", "--namespace", "dev", "extra"},
		{"repo", "rm", "--namespace", "dev"},
		{"git-key", "rm", "me"},
		{"git-key", "add", "me", "--namespace", "dev", "--access", "read"},
		{"git-key", "add", "me", "--namespace", "dev", "--key", "missing.pub"},
		{"git-key", "add", "me", "--namespace", "dev", "--key", "missing.pub", "--access", "admin"},
		{"git-key", "add", "me", "--namespace", "dev", "--key", "missing.pub", "--access", "read"},
		{"vswitch", "ls", "extra"},
		{"vswitch", "create", "--namespace", "dev", "--gateway", "192.0.2.1/24"},
		{"vswitch", "create", "--namespace", "dev", "--vlan", "4000"},
		{"vswitch", "create", "--namespace", "dev", "--vlan", "x", "--gateway", "192.0.2.1/24"},
		{"vswitch", "attach", "vsw-91c2"},
		{"vswitch", "detach", "vsw-91c2", "srv-7f3a", "srv-0001"},
		{"server", "ls", "extra"},
		{"server", "show"},
		{"server", "create", "--namespace", "dev"},
		{"server", "create", "--namespace", "dev", "--image", "/i.img", "--address", "198.51.100.10", "--ssh-key", "/dev/null"},
		{"server", "create", "--namespace", "dev", "--image", "/i.img", "--address", "198.51.100.10", "--ssh-key", "/dev/null", "--description", "missing.json"},
		{"server", "create", "--namespace", "dev", "--image", "/i.img", "--address", "198.51.100.10", "--ssh-key", "/dev/null", "--description", "/dev/null"},
		{"server", "rm", "a", "b"},
		{"namespace", "create"},
		{"namespace", "create", "a", "b"},
		{"namespace", "create", "a", "--gateway", "198.51.100.1"},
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

func TestNamespaceUpPrintsItsWarningsAndSucceeds(t *testing.T) {
	warned := dev
	warned.Warnings = []protocol.ServiceWarning{{Kind: protocol.ServiceS3, Message: "the S3 service's start failed"}, {Kind: protocol.ServiceOIDC, Message: "the OIDC service's start failed"}}
	fakeEngine(t, func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(warned) })
	status, stdout, stderr := cli("namespace", "up", "dev")
	if want := "warning: the S3 service's start failed\nwarning: the OIDC service's start failed\n"; status != 0 || stderr != want || !strings.Contains(stdout, dev.Name) || strings.Contains(stdout, "warning") {
		t.Errorf("exit %d: %q, and on standard error %q", status, stdout, stderr)
	}
	var answer protocol.Namespace
	if status, stdout, stderr := cli("namespace", "up", "dev", "--json"); status != 0 || stderr != "" || json.Unmarshal([]byte(stdout), &answer) != nil || !slices.Equal(answer.Warnings, warned.Warnings) {
		t.Errorf("with --json: exit %d: %q, and on standard error %q", status, stdout, stderr)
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

var web = protocol.Server{
	ID: "srv-7f3a",
	Hardware: protocol.Hardware{
		CPU: "Intel Core i7-6700", CPUShown: "Intel(R) Core(TM) i7-6700 CPU @ 3.40GHz", Cores: 4, ThreadsPerCore: 2, MemoryMiB: 16384,
		Drives: []protocol.Drive{
			{Type: protocol.DriveNVMe, CapacityGiB: 20, Serial: "SRV-7F3A-0"},
			{Type: protocol.DriveHDD, CapacityGiB: 4000, Serial: "SRV-7F3A-1"},
		},
		MAC: "02:00:00:00:00:01",
	},
	ServerOrder: protocol.ServerOrder{
		Namespace: "dev", Name: "web-1", Image: "/images/debian.qcow2", Address: netip.MustParseAddr("198.51.100.10"), Resolver: netip.MustParseAddr("1.1.1.1"),
		SSHKeys: []string{"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIGtest me@example"},
	},
	Gateway: netip.MustParsePrefix("198.51.100.1/24"), State: protocol.ServerCreated, VM: protocol.VMRunning,
	Unit: "autark8s-dev-srv-7f3a.service", Uplink: "br0-h0", Files: "/state/servers/srv-7f3a",
}

func TestServerCreateSendsTheRequest(t *testing.T) {
	requests := fakeEngine(t, answer(web))
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	keys := filepath.Join(dir, "keys.pub")
	if err := os.WriteFile(keys, []byte("ssh-ed25519 AAAA one\n\n# a comment\nssh-rsa BBBB two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	const description = `{"cpu": "Intel Core i7-6700", "unknown": [1.0]}`
	if err := os.WriteFile("server.json", []byte(description+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	status, stdout, stderr := cli("server", "create", "--no-wait", "--namespace", "dev", "--name", "web-1", "--image", "debian.qcow2",
		"--description", "server.json", "--address", "198.51.100.10", "--ssh-key", keys)
	if status != 0 {
		t.Fatalf("exit %d: %s", status, stderr)
	}
	var spec protocol.ServerSpec
	if len(*requests) != 2 || (*requests)[1].method != "POST" || (*requests)[1].path != "/v1/servers" ||
		json.Unmarshal([]byte((*requests)[1].body), &spec) != nil {
		t.Fatalf("sent %+v", *requests)
	}
	if spec.Image != filepath.Join(dir, "debian.qcow2") || string(spec.Description) != strings.ReplaceAll(strings.ReplaceAll(description, ": ", ":"), ", ", ",") || spec.Resolver.IsValid() ||
		strings.Join(spec.SSHKeys, "|") != "ssh-ed25519 AAAA one|ssh-rsa BBBB two" {
		t.Fatalf("sent %+v", spec)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 2 || strings.Join(strings.Fields(lines[1]), " ") != "srv-7f3a web-1 dev 198.51.100.10 Intel Core i7-6700, 16 GiB, nvme 20G + hdd 4000G running" {
		t.Fatalf("printed:\n%s", stdout)
	}
}

func TestServerCreateRefusesAPrivateKeyAndSendsNothing(t *testing.T) {
	requests := fakeEngine(t, answer(web))
	key := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(key, []byte("-----BEGIN OPENSSH PRIVATE KEY-----\nsecret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	description := filepath.Join(filepath.Dir(key), "server.json")
	if err := os.WriteFile(description, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	status, _, stderr := cli("server", "create", "--namespace", "dev", "--image", "/i.img", "--description", description, "--address", "198.51.100.10", "--ssh-key", key)
	if status != 2 || !strings.Contains(stderr, "is a private key") || strings.Contains(stderr, "secret") || len(*requests) != 0 {
		t.Fatalf("exit %d: %q, sent %+v", status, stderr, *requests)
	}
}

func TestServerListShowsTheStatus(t *testing.T) {
	creating, failed := web, web
	creating.ID, creating.Name, creating.State, creating.VM = "srv-0001", "", protocol.ServerCreating, protocol.VMStopped
	failed.ID, failed.VM = "srv-0002", protocol.VMFailed
	requests := fakeEngine(t, answer(protocol.ServerList{Servers: []protocol.Server{web, creating, failed}}))
	_, stdout, _ := cli("server", "ls", "--namespace", "dev")
	var statuses []string
	for _, line := range strings.Split(strings.TrimSpace(stdout), "\n")[1:] {
		fields := strings.Fields(line)
		statuses = append(statuses, fields[1]+" "+fields[len(fields)-1])
	}
	if strings.Join(statuses, ", ") != "web-1 running, - creating, web-1 failed" {
		t.Fatalf("printed:\n%s", stdout)
	}
	if (*requests)[0].path != "/v1/servers" {
		t.Fatalf("sent %+v", *requests)
	}
}

func TestServerShowPrintsEveryField(t *testing.T) {
	fakeEngine(t, answer(web))
	_, stdout, _ := cli("server", "show", "srv-7f3a")
	for _, want := range []string{"Address:    198.51.100.10/24 via 198.51.100.1", "CPU:        Intel Core i7-6700, 4 cores, 8 threads", "Memory:     16 GiB",
		"MAC:        02:00:00:00:00:01", "Drive 1:    hdd, 4000 GiB, serial SRV-7F3A-1",
		"SSH key:    ssh-ed25519 AAAAC3NzaC1l... me@example", "Console:    /state/servers/srv-7f3a/console.log", "Unit:       autark8s-dev-srv-7f3a.service"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("printed no %q:\n%s", want, stdout)
		}
	}
}

func TestAServerOfVersion010IsShownAsItWasMade(t *testing.T) {
	old := web
	old.Hardware = protocol.Hardware{Cores: 2, ThreadsPerCore: 1, MemoryMiB: 1536, MAC: "02:00:00:00:00:01",
		Drives: []protocol.Drive{{Type: protocol.DriveNVMe, CapacityGiB: 20, Model: "EXAMPLE NVME", Serial: "S1"}}}
	fakeEngine(t, answer(old))
	_, stdout, _ := cli("server", "show", "srv-7f3a")
	for _, want := range []string{"CPU:        the workstation's, 2 cores, 2 threads", "Memory:     1536 MiB", "Drive 0:    nvme, 20 GiB, model EXAMPLE NVME, serial S1"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("printed no %q:\n%s", want, stdout)
		}
	}
	fakeEngine(t, answer(protocol.ServerList{Servers: []protocol.Server{old}}))
	if _, stdout, _ = cli("server", "ls"); !strings.Contains(stdout, "2 CPUs, 1536 MiB, nvme 20G") {
		t.Fatalf("printed:\n%s", stdout)
	}
}

func TestServerStartStopResetRemoveSendTheirRequests(t *testing.T) {
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_ = json.NewEncoder(w).Encode(web)
	})
	for _, command := range []string{"stop", "start", "reset", "rm"} {
		if status, _, stderr := cli("server", command, "srv-7f3a"); status != 0 {
			t.Fatalf("%s: exit %d: %s", command, status, stderr)
		}
	}
	var got []string
	for _, r := range *requests {
		got = append(got, r.method+" "+r.path)
	}
	if strings.Join(got, ", ") != "POST /v1/servers/srv-7f3a/stop, POST /v1/servers/srv-7f3a/start, POST /v1/servers/srv-7f3a/reset, DELETE /v1/servers/srv-7f3a" {
		t.Fatalf("sent %v", got)
	}
}

var private = protocol.ProviderVSwitch{
	ID: "vsw-91c2",
	ProviderVSwitchSpec: protocol.ProviderVSwitchSpec{
		Namespace: "dev", Name: "private", VLAN: 4000,
		Gateways: []netip.Prefix{netip.MustParsePrefix("192.0.2.1/25"), netip.MustParsePrefix("192.0.2.129/26")},
	},
	State: protocol.VSwitchCreated, Servers: []string{"srv-7f3a", "srv-0001"}, Interface: "br0.4000",
}

func TestVSwitchCreateSendsTheRequest(t *testing.T) {
	requests := fakeEngine(t, answer(private))
	status, stdout, stderr := cli("vswitch", "create", "--namespace", "dev", "--name", "private", "--vlan", "4000",
		"--gateway", "192.0.2.1/25", "--gateway", "192.0.2.129/26")
	if status != 0 {
		t.Fatalf("exit %d: %s", status, stderr)
	}
	var spec protocol.ProviderVSwitchSpec
	if len(*requests) != 1 || (*requests)[0].method != "POST" || (*requests)[0].path != "/v1/vswitches" ||
		json.Unmarshal([]byte((*requests)[0].body), &spec) != nil {
		t.Fatalf("sent %+v", *requests)
	}
	if spec.Namespace != "dev" || spec.Name != "private" || spec.VLAN != 4000 || len(spec.Gateways) != 2 {
		t.Fatalf("sent %+v", spec)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	if len(lines) != 2 || strings.Join(strings.Fields(lines[1]), " ") != "vsw-91c2 private dev 4000 192.0.2.1/25,192.0.2.129/26 srv-7f3a,srv-0001 created" {
		t.Fatalf("printed:\n%s", stdout)
	}
}

func TestVSwitchListTakesANamespace(t *testing.T) {
	requests := fakeEngine(t, answer(protocol.ProviderVSwitchList{VSwitches: []protocol.ProviderVSwitch{private}}))
	status, stdout, _ := cli("vswitch", "ls", "--namespace", "dev", "--json")
	var list protocol.ProviderVSwitchList
	if status != 0 || json.Unmarshal([]byte(stdout), &list) != nil || len(list.VSwitches) != 1 || list.VSwitches[0].ID != "vsw-91c2" {
		t.Fatalf("exit %d, printed:\n%s", status, stdout)
	}
	if len(*requests) != 1 || (*requests)[0].path != "/v1/vswitches" {
		t.Fatalf("sent %+v", *requests)
	}
}

func TestVSwitchShowNamesItsServers(t *testing.T) {
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/servers" && r.URL.Query().Get("namespace") == "dev" {
			_ = json.NewEncoder(w).Encode(protocol.ServerList{Servers: []protocol.Server{web}})
			return
		}
		_ = json.NewEncoder(w).Encode(private)
	})
	_, stdout, _ := cli("vswitch", "show", "vsw-91c2")
	for _, want := range []string{"VLAN:       4000", "Gateway:    192.0.2.129/26", "Interface:  br0.4000",
		"Server:     srv-7f3a, web-1, 198.51.100.10", "Server:     srv-0001\n"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("printed no %q:\n%s", want, stdout)
		}
	}
	if len(*requests) != 2 || (*requests)[0].path != "/v1/vswitches/vsw-91c2" {
		t.Fatalf("sent %+v", *requests)
	}
}

func TestVSwitchShowSaysItsInterfaceIsMissing(t *testing.T) {
	missing := private
	missing.Interface = ""
	fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/servers" {
			_ = json.NewEncoder(w).Encode(protocol.ServerList{})
			return
		}
		_ = json.NewEncoder(w).Encode(missing)
	})
	_, stdout, _ := cli("vswitch", "show", "vsw-91c2")
	if !strings.Contains(stdout, "Interface:  missing: run autark8s-dev namespace up dev to make it again") {
		t.Fatalf("printed:\n%s", stdout)
	}
}

func TestVSwitchAttachDetachRemoveSendTheirRequests(t *testing.T) {
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete && !strings.Contains(r.URL.Path, "/servers/") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_ = json.NewEncoder(w).Encode(private)
	})
	for _, args := range [][]string{{"attach", "vsw-91c2", "srv-7f3a"}, {"detach", "vsw-91c2", "srv-7f3a"}, {"rm", "vsw-91c2"}} {
		if status, _, stderr := cli(append([]string{"vswitch"}, args...)...); status != 0 {
			t.Fatalf("%v: exit %d: %s", args, status, stderr)
		}
	}
	var got []string
	for _, r := range *requests {
		got = append(got, r.method+" "+r.path)
	}
	if strings.Join(got, ", ") != "PUT /v1/vswitches/vsw-91c2/servers/srv-7f3a, DELETE /v1/vswitches/vsw-91c2/servers/srv-7f3a, DELETE /v1/vswitches/vsw-91c2" {
		t.Fatalf("sent %v", got)
	}
}

func TestServerShowPrintsItsVSwitches(t *testing.T) {
	attached := web
	attached.VSwitches = []string{"vsw-91c2", "vsw-04be"}
	fakeEngine(t, answer(attached))
	_, stdout, _ := cli("server", "show", "srv-7f3a")
	if !strings.Contains(stdout, "vSwitches:  vsw-91c2, vsw-04be") {
		t.Fatalf("printed:\n%s", stdout)
	}
}

var devDNS = protocol.Service{Namespace: "dev", Kind: protocol.ServiceDNS, State: protocol.ServiceRunning,
	Unit: "autark8s-dev-dns-dev.service", Address: "198.51.100.1:10053", Zones: []string{"dev.u1000.autark8s.internal"},
	Key: &protocol.TSIGKey{Name: "dev", Algorithm: protocol.TSIGAlgorithm, Secret: "AAAAAAAAAAAAAAAAAAAAAA=="}}

func TestServiceShowPrintsTheKeyToUpdateTheZones(t *testing.T) {
	requests := fakeEngine(t, answer(devDNS))
	status, stdout, stderr := cli("service", "show", "dns", "--namespace", "dev")
	if status != 0 {
		t.Fatalf("exit %d: %s", status, stderr)
	}
	for _, line := range []string{"Address:    198.51.100.1:10053", "Zones:      dev.u1000.autark8s.internal", "Key name:   dev",
		"Algorithm:  hmac-sha256", "Secret:     AAAAAAAAAAAAAAAAAAAAAA=="} {
		if !strings.Contains(stdout, line) {
			t.Errorf("lacks %q:\n%s", line, stdout)
		}
	}
	if want := (sent{"GET", "/v1/namespaces/dev/services/dns", ""}); len(*requests) != 1 || (*requests)[0] != want {
		t.Fatalf("sent %+v", *requests)
	}
}

func TestServiceCommandsSendTheirRequests(t *testing.T) {
	listed := devDNS
	listed.Key = &protocol.TSIGKey{Name: "dev", Algorithm: protocol.TSIGAlgorithm}
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "/services/"):
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(protocol.ErrorBody{Error: &protocol.Error{Code: protocol.CodeRefused, Message: "the dns service goes with its namespace"}})
		case r.URL.Path == protocol.ServicesPath:
			_ = json.NewEncoder(w).Encode(protocol.ServiceList{Services: []protocol.Service{listed}})
		case strings.Contains(r.URL.Path, "/zones"):
			_ = json.NewEncoder(w).Encode(protocol.ZoneList{Zones: []string{"dev.u1000.autark8s.internal"}})
		default:
			_ = json.NewEncoder(w).Encode(listed)
		}
	})
	status, stdout, _ := cli("service", "ls", "--namespace", "dev")
	if status != 0 || !strings.Contains(stdout, "dev         dns       running   198.51.100.1:10053   dev.u1000.autark8s.internal") {
		t.Errorf("ls: exit %d:\n%s", status, stdout)
	}
	for _, args := range [][]string{
		{"service", "stop", "dns", "--namespace", "dev"},
		{"service", "start", "dns", "--namespace", "dev"},
		{"zone", "add", "lab", "--namespace", "dev"},
		{"zone", "rm", "lab", "--namespace", "dev"},
		{"zone", "ls", "--namespace", "dev"},
	} {
		if status, _, stderr := cli(args...); status != 0 {
			t.Errorf("%v: exit %d: %s", args, status, stderr)
		}
	}
	if status, _, stderr := cli("service", "rm", "dns", "--namespace", "dev"); status != 1 || !strings.Contains(stderr, "goes with its namespace") {
		t.Errorf("rm: exit %d: %s", status, stderr)
	}
	want := []sent{
		{"GET", "/v1/services", ""},
		{"POST", "/v1/namespaces/dev/services/dns/stop", ""},
		{"POST", "/v1/namespaces/dev/services/dns/start", ""},
		{"PUT", "/v1/namespaces/dev/zones/lab", ""},
		{"DELETE", "/v1/namespaces/dev/zones/lab", ""},
		{"GET", "/v1/namespaces/dev/zones", ""},
		{"DELETE", "/v1/namespaces/dev/services/dns", ""},
	}
	if !slices.Equal(*requests, want) {
		t.Fatalf("sent %+v", *requests)
	}
}

var devGit = protocol.Service{Namespace: "dev", Kind: protocol.ServiceGit, State: protocol.ServiceRunning, Image: "docker.io/charmcli/soft-serve@sha256:0000",
	Unit: "autark8s-dev-git-dev.service", Address: "198.51.100.1:2222", KnownHosts: "[198.51.100.1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIB"}

func TestServiceShowOfGitPrintsItsKnownHostsLine(t *testing.T) {
	fakeEngine(t, answer(devGit))
	status, stdout, stderr := cli("service", "show", "git", "--namespace", "dev")
	if status != 0 {
		t.Fatalf("exit %d: %s", status, stderr)
	}
	for _, line := range []string{"Address:      198.51.100.1:2222", "Known hosts:  [198.51.100.1]:2222 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIB"} {
		if !strings.Contains(stdout, line) {
			t.Errorf("lacks %q:\n%s", line, stdout)
		}
	}
	if strings.Contains(stdout, "Zones") {
		t.Errorf("a Git service shows zones:\n%s", stdout)
	}
}

func TestServiceShowOfACMEPrintsWhatAnIssuerIsGiven(t *testing.T) {
	root := "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n"
	fakeEngine(t, answer(protocol.Service{Namespace: "dev", Kind: protocol.ServiceACME, State: protocol.ServiceRunning, Address: "198.51.100.1:8443",
		Directory: "https://198.51.100.1:8443/acme/acme/directory", Root: root}))
	status, stdout, stderr := cli("service", "show", "acme", "--namespace", "dev")
	if status != 0 {
		t.Fatalf("exit %d: %s", status, stderr)
	}
	if !strings.Contains(stdout, "Directory:  https://198.51.100.1:8443/acme/acme/directory\n") || !strings.HasSuffix(stdout, "\n\n"+root) {
		t.Errorf("lacks the directory, or the root as it is at the end:\n%s", stdout)
	}
}

func TestServiceShowOfS3PrintsWhatAClientIsGiven(t *testing.T) {
	ends := time.Now().Add(time.Hour)
	s3 := protocol.Service{Namespace: "dev", Kind: protocol.ServiceS3, State: protocol.ServiceRunning, Address: "198.51.100.1:9000",
		Endpoint: "https://s3.dev.u1000.autark8s.internal:9000", AccessKey: &protocol.AccessKey{ID: "autark8s-dev-dev", Secret: "BBBBBBBBBBBB"}, CertificateEnds: &ends}
	fakeEngine(t, answer(s3))
	status, stdout, stderr := cli("service", "show", "s3", "--namespace", "dev")
	if status != 0 {
		t.Fatalf("exit %d: %s", status, stderr)
	}
	for _, line := range []string{"Endpoint:           https://s3.dev.u1000.autark8s.internal:9000", "Access key:         autark8s-dev-dev", "Secret key:         BBBBBBBBBBBB", "Status:             running\n"} {
		if !strings.Contains(stdout, line) {
			t.Errorf("lacks %q:\n%s", line, stdout)
		}
	}
	ends = time.Now().Add(-time.Hour)
	s3.AccessKey.Secret, s3.Made = "", []protocol.ServiceKind{protocol.ServiceACME}
	fakeEngine(t, answer(s3))
	if _, stdout, _ := cli("service", "start", "s3", "--namespace", "dev"); !strings.Contains(stdout, "had no acme service: this start made it too") || strings.Contains(stdout, "Secret key") {
		t.Errorf("a start that made the ACME service prints:\n%s", stdout)
	}
	fakeEngine(t, answer(protocol.ServiceList{Services: []protocol.Service{s3}}))
	if _, stdout, _ := cli("service", "ls"); !strings.Contains(stdout, "running, its certificate ended") {
		t.Errorf("a service past its certificate's end is listed as:\n%s", stdout)
	}
}

func TestServiceShowOfTheRegistryPrintsWhatAPushNeeds(t *testing.T) {
	registry := protocol.Service{Namespace: "dev", Kind: protocol.ServiceRegistry, State: protocol.ServiceRunning, Address: "198.51.100.1:5000",
		Endpoint: "https://registry.dev.u1000.autark8s.internal:5000", Credential: &protocol.Credential{User: "autark8s-dev-dev", Password: "BBBBBBBBBBBB"}}
	fakeEngine(t, answer(registry))
	status, stdout, stderr := cli("service", "show", "registry", "--namespace", "dev")
	if status != 0 {
		t.Fatalf("exit %d: %s", status, stderr)
	}
	for _, line := range []string{"Endpoint:   https://registry.dev.u1000.autark8s.internal:5000\n", "User:       autark8s-dev-dev\n", "Password:   BBBBBBBBBBBB\n"} {
		if !strings.Contains(stdout, line) {
			t.Errorf("lacks %q:\n%s", line, stdout)
		}
	}
}

func TestBucketCommandsSendTheirRequests(t *testing.T) {
	requests := fakeEngine(t, answer(protocol.BucketList{Buckets: []protocol.Bucket{{Name: "logs", Versioning: protocol.VersioningOff},
		{Name: "state", Versioning: protocol.VersioningOn, ObjectLock: true}}}))
	status, stdout, stderr := cli("bucket", "ls", "--namespace", "dev")
	if status != 0 || !strings.Contains(stdout, "logs    off          no") || !strings.Contains(stdout, "state   on           yes") {
		t.Errorf("ls: exit %d: %s%s", status, stdout, stderr)
	}
	for _, args := range [][]string{
		{"bucket", "add", "logs", "--namespace", "dev"},
		{"bucket", "add", "state", "--namespace", "dev", "--object-lock"},
		{"bucket", "set", "logs", "--namespace", "dev", "--versioning", "suspended"},
		{"bucket", "rm", "logs", "--namespace", "dev"},
	} {
		if status, _, stderr := cli(args...); status != 0 {
			t.Errorf("%v: exit %d: %s", args, status, stderr)
		}
	}
	for _, args := range [][]string{
		{"bucket", "set", "logs", "--namespace", "dev"},
		{"bucket", "set", "logs", "--namespace", "dev", "--versioning", "off"},
		{"bucket", "set", "logs", "--namespace", "dev", "--object-lock"},
	} {
		if status, _, _ := cli(args...); status != 2 {
			t.Errorf("%v: exit %d, not 2", args, status)
		}
	}
	want := []sent{
		{"GET", "/v1/namespaces/dev/buckets", ""},
		{"PUT", "/v1/namespaces/dev/buckets/logs", `{"object_lock":false}`},
		{"PUT", "/v1/namespaces/dev/buckets/state", `{"object_lock":true}`},
		{"PUT", "/v1/namespaces/dev/buckets/logs/versioning", `{"versioning":"suspended"}`},
		{"DELETE", "/v1/namespaces/dev/buckets/logs", ""},
	}
	if !slices.Equal(*requests, want) {
		t.Fatalf("sent %+v", *requests)
	}
}

// keyFile writes a file of keys in a test's folder.
func keyFile(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "key.pub")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRepoAndGitKeyCommandsSendTheirRequests(t *testing.T) {
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/git-keys") {
			_ = json.NewEncoder(w).Encode(protocol.GitKeyList{Keys: []protocol.GitKey{{Name: "me", Key: "ssh-ed25519 AAAA", Access: protocol.GitWrite, Fingerprint: "SHA256:abc"}}})
			return
		}
		_ = json.NewEncoder(w).Encode(protocol.RepositoryList{Repositories: []protocol.Repository{{Name: "app", URL: "ssh://git@198.51.100.1:2222/app.git"}}})
	})
	key := keyFile(t, "# mine\nssh-ed25519 AAAA me@example\n")
	status, stdout, stderr := cli("repo", "ls", "--namespace", "dev")
	if status != 0 || !strings.Contains(stdout, "app    ssh://git@198.51.100.1:2222/app.git") {
		t.Errorf("repo ls: exit %d: %s%s", status, stdout, stderr)
	}
	status, stdout, stderr = cli("git-key", "add", "me", "--namespace", "dev", "--key", key, "--access", "write")
	if status != 0 || !strings.Contains(stdout, "me     write    SHA256:abc") {
		t.Errorf("git-key add: exit %d: %s%s", status, stdout, stderr)
	}
	for _, args := range [][]string{
		{"repo", "add", "app", "--namespace", "dev"},
		{"repo", "rm", "app", "--namespace", "dev"},
		{"git-key", "ls", "--namespace", "dev"},
		{"git-key", "rm", "me", "--namespace", "dev"},
		{"service", "rm", "git", "--namespace", "dev"},
	} {
		if status, _, stderr := cli(args...); status != 0 {
			t.Errorf("%v: exit %d: %s", args, status, stderr)
		}
	}
	want := []sent{
		{"GET", "/v1/namespaces/dev/repositories", ""},
		{"PUT", "/v1/namespaces/dev/git-keys/me", `{"key":"ssh-ed25519 AAAA me@example","access":"write"}`},
		{"PUT", "/v1/namespaces/dev/repositories/app", ""},
		{"DELETE", "/v1/namespaces/dev/repositories/app", ""},
		{"GET", "/v1/namespaces/dev/git-keys", ""},
		{"DELETE", "/v1/namespaces/dev/git-keys/me", ""},
		{"DELETE", "/v1/namespaces/dev/services/git", ""},
	}
	if !slices.Equal(*requests, want) {
		t.Fatalf("sent %+v", *requests)
	}
}

func TestGitKeyAddRefusesAPrivateKeyOrTwoKeysAndSendsNothing(t *testing.T) {
	requests := fakeEngine(t, answer(protocol.GitKeyList{}))
	for _, text := range []string{"-----BEGIN OPENSSH PRIVATE KEY" + "-----\n", "ssh-ed25519 AAAA a\nssh-ed25519 BBBB b\n", "# nothing\n"} {
		status, _, stderr := cli("git-key", "add", "me", "--namespace", "dev", "--key", keyFile(t, text), "--access", "read")
		if status != 2 {
			t.Errorf("%q: exit %d: %s", text, status, stderr)
		}
	}
	if len(*requests) != 0 {
		t.Fatalf("sent %+v", *requests)
	}
}

func TestCAShowPrintsTheRootAndCARmSendsItsRequest(t *testing.T) {
	root := protocol.RootCA{Certificate: "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n", Subject: "CN=x", SHA256: "ab"}
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_ = json.NewEncoder(w).Encode(root)
	})
	if status, stdout, stderr := cli("ca", "show"); status != 0 || stdout != root.Certificate {
		t.Fatalf("show: exit %d, printed %q: %s", status, stdout, stderr)
	}
	status, stdout, _ := cli("ca", "show", "--json")
	var shown protocol.RootCA
	if err := json.Unmarshal([]byte(stdout), &shown); status != 0 || err != nil || shown.SHA256 != root.SHA256 {
		t.Fatalf("show --json: exit %d, printed %q", status, stdout)
	}
	if status, _, stderr := cli("ca", "rm"); status != 0 {
		t.Fatalf("rm: exit %d: %s", status, stderr)
	}
	if status, _, _ := cli("ca", "show", "extra"); status != 2 {
		t.Errorf("show with a name: exit %d", status)
	}
	var got []string
	for _, r := range *requests {
		got = append(got, r.method+" "+r.path)
	}
	if strings.Join(got, ", ") != "PUT /v1/ca, PUT /v1/ca, DELETE /v1/ca" {
		t.Fatalf("sent %v", got)
	}
}

func TestUserCommandsSendTheirRequests(t *testing.T) {
	requests := fakeEngine(t, answer(protocol.UserList{Users: []protocol.User{{Name: "alice", Roles: []string{"admin", "ops"}, Email: "alice@example.com"}, {Name: "carol"}}}))
	status, stdout, stderr := cli("user", "ls", "--namespace", "dev")
	if status != 0 || !strings.Contains(stdout, "alice   admin,ops   alice@example.com") || !strings.Contains(stdout, "carol   -           -") {
		t.Errorf("ls: exit %d: %s%s", status, stdout, stderr)
	}
	for _, args := range [][]string{
		{"user", "add", "alice", "--namespace", "dev", "--role", "admin", "--role", "ops", "--email", "alice@example.com"},
		{"user", "add", "carol", "--namespace", "dev"},
		{"user", "rm", "alice", "--namespace", "dev"},
	} {
		if status, _, stderr := cli(args...); status != 0 {
			t.Errorf("%v: exit %d: %s", args, status, stderr)
		}
	}
	for _, args := range [][]string{{"user", "add", "--namespace", "dev"}, {"user", "rm", "alice", "--namespace", "dev", "--role", "admin"}, {"user", "set", "alice", "--namespace", "dev"}} {
		if status, _, _ := cli(args...); status != 2 {
			t.Errorf("%v: exit %d, not 2", args, status)
		}
	}
	want := []sent{
		{"GET", "/v1/namespaces/dev/users", ""},
		{"PUT", "/v1/namespaces/dev/users/alice", `{"roles":["admin","ops"],"email":"alice@example.com"}`},
		{"PUT", "/v1/namespaces/dev/users/carol", `{}`},
		{"DELETE", "/v1/namespaces/dev/users/alice", ""},
	}
	if !slices.Equal(*requests, want) {
		t.Fatalf("sent %+v", *requests)
	}
}

func TestServiceShowOfOIDCPrintsTheIssuerAndTheRoot(t *testing.T) {
	root := "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"
	fakeEngine(t, answer(protocol.Service{Namespace: "dev", Kind: protocol.ServiceOIDC, State: protocol.ServiceRunning, Address: "198.51.100.1:8444",
		Issuer: "https://oidc.dev.u1000.autark8s.internal:8444/default", Root: root}))
	status, stdout, stderr := cli("service", "show", "oidc", "--namespace", "dev")
	if status != 0 || !strings.Contains(stdout, "https://oidc.dev.u1000.autark8s.internal:8444/default\n") || !strings.HasSuffix(stdout, "\n\n"+root) {
		t.Errorf("exit %d: %s%s", status, stdout, stderr)
	}
}

func TestRecordCommands(t *testing.T) {
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			answer(protocol.RecordList{Records: []protocol.Record{{Name: "api." + dev.Suffix, Address: "198.51.100.21"}}})(w, r)
		case http.MethodPut:
			answer(protocol.RecordChange{Name: "api." + dev.Suffix, Changed: true})(w, r)
		case http.MethodDelete:
			if strings.HasSuffix(r.URL.Path, "/absent") {
				w.Header().Set(protocol.RemovedHeader, "false")
				answer(protocol.RecordChange{Name: "absent." + dev.Suffix})(w, r)
				return
			}
			answer(protocol.RecordChange{Name: "api." + dev.Suffix, Changed: true, Removed: []string{"198.51.100.21", "198.51.100.22"}})(w, r)
		}
	})
	for _, test := range []struct{ args, out, err string }{
		{"add api 198.51.100.21", "Added api." + dev.Suffix + " 198.51.100.21", ""},
		{"ls", "NAME ADDRESS api." + dev.Suffix + " 198.51.100.21", ""},
		{"rm api", "Removed api." + dev.Suffix + " 198.51.100.21, 198.51.100.22", ""},
		{"rm absent", "", "absent." + dev.Suffix + " has no IPv4 addresses, nothing removed"},
	} {
		status, out, stderr := cli(strings.Fields("record " + test.args + " --namespace dev")...)
		if status != 0 || strings.Join(strings.Fields(out), " ") != test.out || strings.TrimSpace(stderr) != test.err {
			t.Errorf("%s: %d %q %q", test.args, status, out, stderr)
		}
	}
	want := []sent{{"PUT", "/v1/namespaces/dev/records/api", `{"address":"198.51.100.21"}`}, {"GET", "/v1/namespaces/dev/records", ""}, {"DELETE", "/v1/namespaces/dev/records/api", ""}, {"DELETE", "/v1/namespaces/dev/records/absent", ""}}
	if !slices.Equal(*requests, want) {
		t.Errorf("sent %v", *requests)
	}
	for _, test := range []struct{ args, json string }{
		{"add api 198.51.100.21", `{"name":"api.dev.u1000.autark8s.internal","changed":true}`},
		{"ls", `{"records":[{"name":"api.dev.u1000.autark8s.internal","address":"198.51.100.21"}]}`},
		{"rm api", `{"name":"api.dev.u1000.autark8s.internal","removed":["198.51.100.21","198.51.100.22"],"changed":true}`},
	} {
		status, out, stderr := cli(strings.Fields("record " + test.args + " --namespace dev --json")...)
		var compact bytes.Buffer
		if status != 0 || stderr != "" || json.Compact(&compact, []byte(out)) != nil || compact.String() != test.json {
			t.Errorf("%s: %d %q %q", test.args, status, out, stderr)
		}
	}
}

func TestServiceEnvS3(t *testing.T) {
	s3 := protocol.Service{State: protocol.ServiceRunning, Endpoint: "https://s3.example:9000", AccessKey: &protocol.AccessKey{ID: "id $HOME", Secret: "a'$(echo bad)\n\"b"}}
	requests := fakeEngine(t, answer(s3))
	status, out, stderr := cli("service", "env", "s3", "--namespace", "dev")
	if status != 0 || stderr != "" || !slices.Equal(*requests, []sent{{"GET", "/v1/namespaces/dev/services/s3", ""}}) {
		t.Fatalf("exit %d, stderr %q, requests %v", status, stderr, *requests)
	}
	cmd := exec.Command("/bin/sh", "-ec", `eval "$1"
exec /bin/sh -ec '
	test -z "${AWS_SESSION_TOKEN+x}${AWS_PROFILE+x}${AWS_ENDPOINT_URL_S3+x}"
	test "$AWS_ENDPOINT_URL" = "$1"
	test "$AWS_REGION" = us-east-1
	test "$AWS_ACCESS_KEY_ID" = "$2"
	test "$AWS_SECRET_ACCESS_KEY" = "$3"
	test -s "$AWS_CA_BUNDLE"
' sh "$2" "$3" "$4"`, "sh", out, s3.Endpoint, s3.AccessKey.ID, s3.AccessKey.Secret)
	cmd.Env = []string{"AWS_SESSION_TOKEN=old", "AWS_PROFILE=old", "AWS_ENDPOINT_URL_S3=old"}
	if err := cmd.Run(); err != nil {
		t.Fatalf("shell did not receive the S3 settings: %v", err)
	}
	s3.State = protocol.ServiceStopped
	t.Setenv("AUTARK8S_DEV_NAMESPACE", "")
	fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/namespaces" {
			answer(protocol.NamespaceList{Namespaces: []protocol.Namespace{dev}})(w, r)
			return
		}
		answer(s3)(w, r)
	})
	status, stopped, stderr := cli("service", "env", "s3")
	if status != 0 || stopped != out || !strings.Contains(stderr, "autark8s-dev service start s3 --namespace dev") {
		t.Fatalf("stopped S3: exit %d, stderr %q", status, stderr)
	}
}

func TestServiceEnvRefusesOtherServicesAndMissingKeys(t *testing.T) {
	requests := fakeEngine(t, answer(protocol.Service{}))
	if status, out, _ := cli("service", "env", "dns", "--namespace", "dev"); status != 2 || out != "" || len(*requests) != 0 {
		t.Fatalf("env dns: exit %d, requests %v", status, *requests)
	}
	if status, out, stderr := cli("service", "env", "s3", "--namespace", "dev"); status == 0 || out != "" || stderr == "" {
		t.Fatalf("env without keys: exit %d, stderr %q", status, stderr)
	}
}

func TestImageOnlyOrder(t *testing.T) {
	t.Setenv("AUTARK8S_DEV_NAMESPACE", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.Mkdir(filepath.Join(home, ".ssh"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".ssh", "id.pub"), []byte(web.SSHKeys[0]), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".ssh", "id-cert.pub"), []byte("certificate"), 0600); err != nil {
		t.Fatal(err)
	}
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/namespaces/dev":
			answer(dev)(w, r)
		case "/v1/namespaces":
			answer(protocol.NamespaceList{Namespaces: []protocol.Namespace{dev}})(w, r)
		default:
			answer(web)(w, r)
		}
	})
	if status, out, msg := cli("namespace", "create", "dev"); status != 0 || !strings.Contains(out, "198.51.100.1/24") {
		t.Errorf("namespace: %d %s %s", status, out, msg)
	}
	status, out, msg := cli("server", "create", "--image", "cloud.img", "--json")
	if status != 0 || !json.Valid([]byte(out)) {
		t.Fatalf("order: %d %s %s", status, out, msg)
	}
	var spec protocol.ServerSpec
	last := (*requests)[len(*requests)-1]
	if json.Unmarshal([]byte(last.body), &spec) != nil || spec.Namespace != "dev" || spec.Name != "server" || spec.Address.IsValid() || len(spec.SSHKeys) != 1 || !strings.Contains(string(spec.Description), `"memory_gib":8`) || strings.Count(string(spec.Description), `"type"`) != 1 || !strings.Contains(string(spec.Description), `"ssd"`) {
		t.Fatal(last)
	}
}

func TestNamespaceSelection(t *testing.T) {
	t.Setenv("AUTARK8S_DEV_NAMESPACE", "")
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/namespaces" {
			answer(protocol.NamespaceList{Namespaces: []protocol.Namespace{dev, {Name: "other"}}})(w, r)
			return
		}
		answer(protocol.ServerList{})(w, r)
	})
	for _, args := range [][]string{{"service", "show", "dns"}, {"zone", "add", "lab"}, {"repo", "add", "app"}, {"git-key", "ls"}, {"bucket", "ls"}, {"user", "ls"}, {"vswitch", "create", "--vlan", "4000", "--gateway", "192.0.2.1/24"}} {
		if status, _, msg := cli(args...); status != 2 || !strings.Contains(msg, "dev, other") {
			t.Fatalf("%v: %d %s", args, status, msg)
		}
	}
	t.Setenv("AUTARK8S_DEV_NAMESPACE", "dev")
	before := len(*requests)
	if status, _, _ := cli("zone", "rm", "lab"); status != 2 || len(*requests) != before {
		t.Fatal("removal used an implicit namespace")
	}
	for _, args := range [][]string{{"zone", "ls"}, {"zone", "ls", "-n", "other"}} {
		cli(args...)
	}
	for i, name := range []string{"dev", "other"} {
		if path := (*requests)[before+i].path; path != "/v1/namespaces/"+name+"/zones" {
			t.Fatal(path)
		}
	}
}

func TestDefaultNameRetryAndChangedImage(t *testing.T) {
	existing := web
	existing.Name = "server"
	fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			answer(protocol.ServerList{Servers: []protocol.Server{existing}})(w, r)
			return
		}
		answer(existing)(w, r)
	})
	key := filepath.Join(t.TempDir(), "key.pub")
	if err := os.WriteFile(key, []byte(web.SSHKeys[0]), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"server", "create", "-n", "dev", "--ssh-key", key, "--no-wait", "--image", existing.Image}
	if status, out, msg := cli(args...); status != 0 || !strings.Contains(out, "already exists") {
		t.Fatal(status, out, msg)
	}
	if status, out, msg := cli(append(args, "--address", existing.Address.String())...); status != 0 || strings.Contains(out, "Give --name") {
		t.Fatal(status, out, msg)
	}
	args[len(args)-1] = "/new.img"
	if status, _, msg := cli(args...); status != 1 || !strings.Contains(msg, existing.ID) || !strings.Contains(msg, "--name") {
		t.Fatal(status, msg)
	}
}

func TestWaitForAnSSHBanner(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		c, err := listener.Accept()
		if err == nil {
			defer c.Close()
			io.WriteString(c, "SSH-2.0-test\r\n")
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := waitSSH(ctx, listener.Addr().String()); err != nil {
		t.Fatal(err)
	}
}

func TestRepeatKeepsOriginalDefaultKeys(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	requests := fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			answer(protocol.ServerList{Servers: []protocol.Server{web}})(w, r)
			return
		}
		answer(web)(w, r)
	})
	status, out, msg := cli("server", "create", "-n", "dev", "--name", web.Name, "--image", web.Image, "--no-wait")
	if status != 0 || !strings.Contains(out, web.ID+" already exists") {
		t.Fatal(status, out, msg)
	}
	var spec protocol.ServerSpec
	if json.Unmarshal([]byte((*requests)[1].body), &spec) != nil || !slices.Equal(spec.SSHKeys, web.SSHKeys) {
		t.Fatal("keys changed")
	}
}

func TestJSONImageOrderKeepsEngineError(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "disk") }))
	defer site.Close()
	old := http.DefaultClient
	http.DefaultClient = site.Client()
	defer func() { http.DefaultClient = old }()
	fakeEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			answer(protocol.ServerList{})(w, r)
			return
		}
		w.WriteHeader(http.StatusConflict)
		answer(protocol.ErrorBody{Error: &protocol.Error{Code: protocol.CodeConflict, Message: "address taken"}})(w, r)
	})
	key := filepath.Join(t.TempDir(), "key.pub")
	if err := os.WriteFile(key, []byte(web.SSHKeys[0]), 0600); err != nil {
		t.Fatal(err)
	}
	status, _, msg := cli("server", "create", "-n", "dev", "--ssh-key", key, "--image", site.URL, "--json")
	if status != 1 || !json.Valid([]byte(msg)) || !strings.Contains(msg, "address taken") {
		t.Fatal(status, msg)
	}
}
