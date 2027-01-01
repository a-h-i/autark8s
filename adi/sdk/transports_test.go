// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package sdk_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/adi/sdk/client"
	"github.com/a-h-i/autark8s/adi/sdk/conformance"
	"github.com/a-h-i/autark8s/adi/sdk/internal/fake"
)

// runAsDriver makes this test binary the fake driver's executable.
const runAsDriver = "ADI_TEST_RUN_AS_DRIVER"

func TestMain(m *testing.M) {
	if os.Getenv(runAsDriver) != "" {
		sdk.Main(fake.Driver())
	}
	os.Exit(m.Run())
}

const (
	zone      = "example.com"
	principal = "principal-1"
	foreign   = "principal-2"
)

// account makes a fake provider that holds one zone, and the driver's settings and credentials for it.
func account(t *testing.T, declares ...string) (provider *adiv1.Provider, state string) {
	t.Helper()
	state = filepath.Join(t.TempDir(), "state.json")
	held := fake.NewZone(zone)
	held.Grants = []fake.Grant{{Principal: foreign, Foreign: true}}
	if err := fake.Write(state, fake.State{Zones: map[string]*fake.Zone{zone: held}}); err != nil {
		t.Fatal(err)
	}
	settings, err := structpb.NewStruct(map[string]any{"state": state, "declares": strings.Join(declares, " ")})
	if err != nil {
		t.Fatal(err)
	}
	return &adiv1.Provider{Settings: settings, Credentials: map[string]string{"token": fake.Token}}, state
}

func executable(t *testing.T) string {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(runAsDriver, "1")
	return path
}

// startServe runs `serve` on a socket and waits until it answers. The test ends with a SIGTERM, which must exit 0.
func startServe(t *testing.T, socket string) {
	t.Helper()
	command := exec.Command(executable(t), "serve", "--socket", socket)
	command.Stderr = os.Stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = command.Process.Signal(syscall.SIGTERM)
		if err := command.Wait(); err != nil {
			t.Errorf("serve, told to stop: %v", err)
		}
	})
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		conn, err := net.Dial("unix", socket)
		if err == nil {
			_ = conn.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("serve does not answer: %v", err)
		}
	}
}

// socketPath is short: a Unix socket's path has a limit that a test's own folder can pass.
func socketPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "adi")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "s")
}

var transports = map[string]func(*testing.T) grpc.ClientConnInterface{
	"exec": func(t *testing.T) grpc.ClientConnInterface { return client.Exec(executable(t)) },
	"grpc": func(t *testing.T) grpc.ClientConnInterface {
		socket := socketPath(t)
		startServe(t, socket)
		conn, err := client.Dial(socket)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	},
}

func TestTheFakeDriverConforms(t *testing.T) {
	for transport, connect := range transports {
		for name, declares := range map[string][]string{
			"the required core":    {},
			"every capability":     {sdk.Zones, sdk.WriterGrants, sdk.AtomicBatch},
			"a part of the others": {sdk.Zones},
		} {
			t.Run(transport+", "+name, func(t *testing.T) {
				provider, state := account(t, declares...)
				conformance.Run(t, conformance.Setup{
					Driver: connect(t), Provider: provider,
					Zone: zone, NewZone: "new." + zone, Principal: principal,
					ForeignPrincipal: foreign,
					ForeignHeld: func() bool {
						held, err := fake.Read(state)
						return err == nil && len(held.Zones[zone].Grants) == 1
					},
				})
			})
		}
	}
}

func TestTheFakeDriverNeedsWhatItSays(t *testing.T) {
	for transport, connect := range transports {
		t.Run(transport, func(t *testing.T) {
			provider, _ := account(t, sdk.Zones)
			conformance.Omissions(t, connect(t), provider)
		})
	}
}

// Every method, with a success and a failure where it has both, gives the same over each transport.
func TestTransportsAgree(t *testing.T) {
	a := &adiv1.RecordSet{Name: "a." + zone, Type: "A", Ttl: 60, Values: []string{"192.0.2.1", "192.0.2.2"}}
	b := &adiv1.RecordSet{Name: "a." + zone, Type: "A", Ttl: 0, Values: []string{"192.0.2.3"}}
	text := &adiv1.RecordSet{Name: zone, Type: "TXT", Ttl: 1 << 31, Values: []string{"ünï \"quoted\" <&>\n"}}
	creates := []*adiv1.Change{{Change: &adiv1.Change_Create{Create: a}}, {Change: &adiv1.Change_Create{Create: text}}}
	update := []*adiv1.Change{{Change: &adiv1.Change_Update_{Update: &adiv1.Change_Update{From: a, To: b}}}}
	remove := []*adiv1.Change{{Change: &adiv1.Change_Delete{Delete: b}}}
	const missing = "missing.example"

	type outcome struct {
		Method, Response string
		Failure          *sdk.Error
	}
	transcripts := map[string][]outcome{}
	for transport, connect := range transports {
		p, _ := account(t, sdk.Zones, sdk.WriterGrants)
		refused := proto.CloneOf(p)
		refused.Credentials["token"] = "wrong"
		driver := reflect.ValueOf(adiv1.NewDriverClient(connect(t)))
		for _, call := range []struct {
			method  string
			request proto.Message
		}{
			{"Version", &adiv1.VersionRequest{}},
			{"Describe", &adiv1.DescribeRequest{}},
			{"Capabilities", &adiv1.CapabilitiesRequest{Provider: p}},
			{"RecordsApply", &adiv1.RecordsApplyRequest{Provider: p, Zone: zone, Changes: creates}},
			{"RecordsApply", &adiv1.RecordsApplyRequest{Provider: p, Zone: zone, Changes: update}},
			{"RecordsApply", &adiv1.RecordsApplyRequest{Provider: p, Zone: zone, Changes: update[:1]}},
			{"RecordsApply", &adiv1.RecordsApplyRequest{Provider: p, Zone: zone, Changes: creates}},
			{"RecordsList", &adiv1.RecordsListRequest{Provider: p, Zone: zone}},
			{"RecordsApply", &adiv1.RecordsApplyRequest{Provider: p, Zone: zone, Changes: remove}},
			{"RecordsList", &adiv1.RecordsListRequest{Provider: p, Zone: zone}},
			{"RecordsList", &adiv1.RecordsListRequest{Provider: p, Zone: missing}},
			{"RecordsList", &adiv1.RecordsListRequest{Provider: refused, Zone: zone}},
			{"RecordsList", &adiv1.RecordsListRequest{Zone: zone}},
			{"ZoneEnsure", &adiv1.ZoneEnsureRequest{Provider: p, Zone: "new." + zone}},
			{"ZoneGet", &adiv1.ZoneGetRequest{Provider: p, Zone: "new." + zone}},
			{"ZoneGet", &adiv1.ZoneGetRequest{Provider: p, Zone: missing}},
			{"ZoneDelete", &adiv1.ZoneDeleteRequest{Provider: p, Zone: "new." + zone}},
			{"WriterList", &adiv1.WriterListRequest{Provider: p}},
			{"WriterEnsure", &adiv1.WriterEnsureRequest{Provider: p, Name: "w"}},
			{"WriterDelete", &adiv1.WriterDeleteRequest{Provider: p, Name: "w"}},
			{"WriterGrant", &adiv1.WriterGrantRequest{Provider: p, Zone: zone, Principal: principal}},
			{"WriterGrant", &adiv1.WriterGrantRequest{Provider: p, Zone: zone, Principal: foreign}},
			{"WriterGrantList", &adiv1.WriterGrantListRequest{Provider: p, Zone: zone}},
			{"WriterRevoke", &adiv1.WriterRevokeRequest{Provider: p, Zone: zone, Principal: principal}},
			{"WriterRevoke", &adiv1.WriterRevokeRequest{Provider: p, Zone: zone}},
		} {
			results := driver.MethodByName(call.method).Call([]reflect.Value{reflect.ValueOf(t.Context()), reflect.ValueOf(call.request)})
			got := outcome{Method: call.method}
			if err, failed := results[1].Interface().(error); failed {
				if !errors.As(err, &got.Failure) {
					t.Fatalf("%s: %s fails with %T, want an *sdk.Error", transport, call.method, err)
				}
			} else {
				wire, err := proto.MarshalOptions{Deterministic: true}.Marshal(results[0].Interface().(proto.Message))
				if err != nil {
					t.Fatal(err)
				}
				got.Response = string(wire)
			}
			transcripts[transport] = append(transcripts[transport], got)
		}
	}
	called, succeeded := map[string]bool{}, 0
	for i, want := range transcripts["exec"] {
		got := transcripts["grpc"][i]
		if !reflect.DeepEqual(got, want) {
			t.Errorf("call %d, %s: exec gives %q, %+v; grpc gives %q, %+v", i, want.Method, want.Response, want.Failure, got.Response, got.Failure)
		}
		called[want.Method] = true
		if want.Failure == nil {
			succeeded++
		}
	}
	for _, method := range adiv1.Driver_ServiceDesc.Methods {
		if !called[method.MethodName] {
			t.Errorf("%s is not called", method.MethodName)
		}
	}
	if succeeded != 16 {
		t.Errorf("%d calls succeeded, want 16", succeeded)
	}
}

// exchange runs the driver's executable once, on raw stdin.
func exchange(t *testing.T, stdin string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errs strings.Builder
	command := exec.Command(executable(t), args...)
	command.Stdin, command.Stdout, command.Stderr = strings.NewReader(stdin), &out, &errs
	err := command.Run()
	var exited *exec.ExitError
	if err != nil && !errors.As(err, &exited) {
		t.Fatal(err)
	}
	return out.String(), errs.String(), command.ProcessState.ExitCode()
}

func TestExecOnTheWire(t *testing.T) {
	_, state := account(t)
	p := `"provider": {"settings": {"state": "` + state + `", "declares": "writer-grants"}, "credentials": {"token": "` + fake.Token + `"}}`
	for _, tc := range []struct {
		name, operation, stdin string
		code                   int
		want                   string
	}{
		{"an empty stdin is an empty request", "version", "", 0,
			`{"driver": "fake", "driverVersion": "1.2.3", "protocols": ["1.0", "1.1", "1.2"], "transports": ["exec", "grpc"]}`},
		{"what the driver takes, on an empty stdin", "describe", "", 0, `{
			"settings": [
				{"name": "state", "dataType": "string", "required": true, "help": "File that holds the provider's state"},
				{"name": "declares", "dataType": "string", "required": false, "help": "Capabilities to declare, with spaces between them; none when absent"},
				{"name": "panics", "dataType": "number", "required": false, "help": "1 to make records-list panic; 0 when absent"}],
			"credentialTypes": [{"name": "token", "fields": [
				{"name": "token", "required": true, "multiline": false, "help": "Token of the account"}]}]}`},
		{"grant a writer", "writer-grant", `{` + p + `, "zone":"example.com", "principal":"principal-1"}`, 0, `{}`},
		{"writer grant ownership", "writer-grant-list", `{` + p + `, "zone":"example.com"}`, 0,
			`{"grants":[{"principal":"principal-1","foreign":false},{"principal":"principal-2","foreign":true}]}`},
		{"a request", "records-apply", `{` + p + `, "zone": "example.com", "changes": [{"create": {"name": "a.example.com", "type": "A", "values": ["192.0.2.1"]}}]}`, 0, `{}`},
		{"an unknown field is ignored", "records-list", `{` + p + `, "zone": "example.com", "later": 1}`, 0,
			`{"records": [{"name": "a.example.com", "type": "A", "ttl": 300, "values": ["192.0.2.1"]}]}`},
		{"a failure is an error, with its false fields", "records-list", `{` + p + `, "zone": "missing.example"}`, 1,
			`{"code": "not-found", "message": "there is no zone missing.example", "retryable": false}`},
		{"an unknown operation", "records-guess", `{}`, 1,
			`{"code": "unsupported", "message": "there is no operation \"records-guess\"", "retryable": false}`},
		{"malformed JSON, its content kept out of the error", "records-list", `{"provider": "` + fake.Token + `"}`, 1,
			`{"code": "invalid-argument", "message": "stdin is not a RecordsListRequest in the proto3 JSON mapping", "retryable": false}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, code := exchange(t, tc.stdin, tc.operation)
			var got, want any
			if err := json.Unmarshal([]byte(stdout), &got); err != nil {
				t.Fatalf("stdout is %q: %v", stdout, err)
			}
			if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
				t.Fatal(err)
			}
			if code != tc.code || !reflect.DeepEqual(got, want) || stderr != "" {
				t.Errorf("exit %d, stdout %s, stderr %q; want exit %d, stdout %s", code, stdout, stderr, tc.code, tc.want)
			}
		})
	}
}

func TestUsage(t *testing.T) {
	for name, args := range map[string][]string{
		"no operation": {}, "two operations": {"version", "capabilities"}, "a flag": {"--help"}, "serve with no socket": {"serve"}, "probe with no socket": {"probe"},
	} {
		t.Run(name, func(t *testing.T) {
			stdout, stderr, code := exchange(t, "", args...)
			if code != 2 || stdout != "" || !strings.Contains(strings.ToLower(stderr), "usage") {
				t.Errorf("exit %d, stdout %q, stderr %q; want exit 2 and the usage on stderr", code, stdout, stderr)
			}
		})
	}
}

func TestServeSocket(t *testing.T) {
	t.Run("only its user can open it, and it goes with the driver", func(t *testing.T) {
		socket := socketPath(t)
		t.Run("serving", func(t *testing.T) {
			startServe(t, socket)
			info, err := os.Stat(socket)
			if err != nil || info.Mode().Perm() != 0o600 {
				t.Errorf("got %v, %v, want the mode 0600", info, err)
			}
			if _, stderr, code := exchange(t, "", "serve", "--socket", socket); code != 1 || !strings.Contains(stderr, "another process serves") {
				t.Errorf("a second driver: exit %d, stderr %q", code, stderr)
			}
		})
		if _, err := os.Stat(socket); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("after the driver stopped: %v, want no file", err)
		}
	})
	t.Run("one that a killed driver left is replaced", func(t *testing.T) {
		socket := socketPath(t)
		listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket})
		if err != nil {
			t.Fatal(err)
		}
		listener.SetUnlinkOnClose(false)
		_ = listener.Close()
		startServe(t, socket)
	})
	t.Run("another file is kept", func(t *testing.T) {
		path := socketPath(t)
		if err := os.WriteFile(path, []byte("kept"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, stderr, code := exchange(t, "", "serve", "--socket", path); code != 1 || !strings.Contains(stderr, "is not a socket") {
			t.Errorf("exit %d, stderr %q", code, stderr)
		}
		if text, _ := os.ReadFile(path); string(text) != "kept" {
			t.Errorf("the file holds %q", text)
		}
	})
}

func TestProbe(t *testing.T) {
	socket := socketPath(t)
	t.Run("nothing serves the socket", func(t *testing.T) {
		if _, stderr, code := exchange(t, "", "probe", "--socket", socket); code != 1 || !strings.Contains(stderr, "no answer on "+socket) {
			t.Errorf("exit %d, stderr %q; want exit 1 naming the socket", code, stderr)
		}
	})
	t.Run("the driver serves it", func(t *testing.T) {
		startServe(t, socket)
		if stdout, stderr, code := exchange(t, "", "probe", "--socket", socket); code != 0 || stdout != "" {
			t.Errorf("exit %d, stdout %q, stderr %q; want exit 0", code, stdout, stderr)
		}
	})
	t.Run("a process that answers no gRPC", func(t *testing.T) {
		other := socketPath(t)
		listener, err := net.Listen("unix", other)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = listener.Close() })
		go func() {
			for {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				_, _ = conn.Write([]byte("not gRPC\n"))
				_ = conn.Close()
			}
		}()
		if _, stderr, code := exchange(t, "", "probe", "--socket", other); code != 1 || !strings.Contains(stderr, "no answer on "+other) {
			t.Errorf("exit %d, stderr %q; want exit 1", code, stderr)
		}
	})
}

func TestProbeOfADriverThatHangs(t *testing.T) {
	socket := socketPath(t)
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	var held sync.Map
	t.Cleanup(func() {
		held.Range(func(conn, _ any) bool { _ = conn.(net.Conn).Close(); return true })
	})
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			held.Store(conn, nil)
		}
	}()
	started := time.Now()
	_, stderr, code := exchange(t, "", "probe", "--socket", socket)
	if took := time.Since(started); code != 1 || took > 5*time.Second || !strings.Contains(stderr, "no answer on "+socket) {
		t.Errorf("exit %d after %s, stderr %q; want exit 1 naming the socket within the probe's 3 seconds", code, took, stderr)
	}
}

func TestAPanicIsAnInternalErrorOfItsCallAlone(t *testing.T) {
	for transport, connect := range transports {
		t.Run(transport, func(t *testing.T) {
			healthy, _ := account(t)
			broken := proto.CloneOf(healthy)
			broken.Settings.Fields["panics"] = structpb.NewNumberValue(1)
			driver := adiv1.NewDriverClient(connect(t))
			_, err := driver.RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: broken, Zone: zone})
			var failure *sdk.Error
			if !errors.As(err, &failure) || failure.Code != sdk.Internal || failure.Retryable || !strings.Contains(failure.Message, "records-list") {
				t.Errorf("got %v, want an internal error that names records-list", err)
			}
			if strings.Contains(err.Error(), fake.Token) {
				t.Error("the error holds what the driver panicked with")
			}
			if _, err := driver.RecordsList(t.Context(), &adiv1.RecordsListRequest{Provider: healthy, Zone: zone}); err != nil {
				t.Errorf("the next call: %v", err)
			}
		})
	}
}

func TestExecClientOnADriverThatBreaksTheProtocol(t *testing.T) {
	for name, tc := range map[string]struct{ script, want string }{
		"no ADI error":   {"echo ignored >&2; echo boom >&2; exit 3", "exit status 3, with no ADI error: boom"},
		"not JSON":       {"echo hello", "its output is not the operation's JSON"},
		"not executable": {"", "no such file"},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "driver")
			if tc.script != "" {
				if err := os.WriteFile(path, []byte("#!/bin/sh\ncat >/dev/null\n"+tc.script+"\n"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			_, err := adiv1.NewDriverClient(client.Exec(path)).Version(t.Context(), &adiv1.VersionRequest{})
			var failure *sdk.Error
			if !errors.As(err, &failure) || failure.Code != sdk.Internal || !strings.Contains(failure.Message, tc.want) {
				t.Errorf("got %v, want an internal error with %q", err, tc.want)
			}
		})
	}
}

func TestACallThatIsStoppedCanBeTriedAgain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "driver")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexec sleep 60\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	_, err := adiv1.NewDriverClient(client.Exec(path)).Version(ctx, &adiv1.VersionRequest{})
	var failure *sdk.Error
	if !errors.As(err, &failure) || failure.Code != sdk.Unavailable || !failure.Retryable {
		t.Errorf("got %v, want a retryable unavailable", err)
	}
}

func TestExecByRunsEachProcessOfTheDriver(t *testing.T) {
	path := filepath.Join(t.TempDir(), "driver")
	if err := os.WriteFile(path, []byte("#!/bin/sh\ncat >/dev/null\necho '{\"code\":\"conflict\",\"message\":\"why\"}'\nexit 3\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	var ran []string
	run := func(command *exec.Cmd) error {
		err := command.Run()
		ran = append(ran, strings.Join(command.Args, " ")+": "+command.ProcessState.String())
		return err
	}
	_, err := adiv1.NewDriverClient(client.ExecBy(run, path)).Version(t.Context(), &adiv1.VersionRequest{})
	var failure *sdk.Error
	if !errors.As(err, &failure) || failure.Code != sdk.Conflict {
		t.Errorf("got %v", err)
	}
	if want := []string{path + " version: exit status 3"}; !slices.Equal(ran, want) {
		t.Errorf("ran %q, want %q", ran, want)
	}
}
