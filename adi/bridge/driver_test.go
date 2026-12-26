// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package bridge

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/connectivity"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
	"github.com/a-h-i/autark8s/adi/sdk/client"
)

// echo is a driver whose zones hold one record that tells its label, the settings and the credentials.
func echo(name, label string) sdk.Driver {
	return sdk.Driver{
		Name:         name,
		Capabilities: func(map[string]any) ([]string, error) { return nil, nil },
		Open: func(_ context.Context, settings map[string]any, credentials map[string]string) (sdk.Provider, error) {
			return echoProvider{said: fmt.Sprint(label, " ", settings, " ", credentials)}, nil
		},
	}
}

type echoProvider struct {
	sdk.Unimplemented
	said string
}

func (e echoProvider) Records(_ context.Context, zone string) ([]*adiv1.RecordSet, error) {
	return []*adiv1.RecordSet{{Name: zone, Type: "TXT", Ttl: 60, Values: []string{e.said}}}, nil
}

func (echoProvider) Apply(context.Context, string, []*adiv1.Change) error { return nil }

// futureServer speaks only a later protocol.
type futureServer struct{ adiv1.DriverServer }

func (futureServer) Version(context.Context, *adiv1.VersionRequest) (*adiv1.VersionResponse, error) {
	return &adiv1.VersionResponse{Driver: "echo", Protocols: []string{"2.0"}, Transports: []string{"grpc"}}, nil
}

const echoConfig = "providers: {" +
	" main: { driver: echo, settings: { region: eu, nested: { count: 2 } }, zones: [Example.com.] }," +
	" second: { driver: echo, settings: { region: us }, zones: [example.org] } }"

// setUp gives the bridge's files and a folder for the drivers' sockets.
func setUp(t *testing.T, config string) (Files, string) {
	t.Helper()
	files := t.TempDir()
	write(t, filepath.Join(files, "bridge.yaml"), config, 0o600)
	write(t, filepath.Join(files, "writers/main/token"), "first", 0o600)
	write(t, filepath.Join(files, "writers/main/..data/token"), "kubernetes's own", 0o600)
	write(t, filepath.Join(files, "writers/second/token"), "other", 0o600)
	// t.TempDir's path can be longer than a socket's may be.
	sockets, err := os.MkdirTemp("", "bridge")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockets) })
	return Files(files), sockets
}

// serve answers gRPC as a driver sidecar does, on the provider's socket, until the test ends or stop is called.
func serve(t *testing.T, server adiv1.DriverServer, sockets, provider string) (stop func()) {
	t.Helper()
	stop, err := serveSocket(server, sockets, provider)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	return stop
}

// serveLater serves the provider's socket after a delay, as a sidecar that starts after the bridge.
func serveLater(t *testing.T, delay time.Duration, server adiv1.DriverServer, sockets, provider string) {
	t.Helper()
	served := make(chan func(), 1)
	failed := make(chan error, 1)
	timer := time.AfterFunc(delay, func() {
		stop, err := serveSocket(server, sockets, provider)
		if err != nil {
			failed <- err
			return
		}
		served <- stop
	})
	t.Cleanup(func() {
		timer.Stop()
		select {
		case stop := <-served:
			stop()
		case err := <-failed:
			t.Errorf("serving %s later: %v", provider, err)
		default:
		}
	})
}

func serveSocket(server adiv1.DriverServer, sockets, provider string) (stop func(), err error) {
	if err := os.MkdirAll(filepath.Dir(socketOf(sockets, provider)), 0o755); err != nil {
		return nil, err
	}
	listener, err := net.Listen("unix", socketOf(sockets, provider))
	if err != nil {
		return nil, err
	}
	s := grpc.NewServer()
	adiv1.RegisterDriverServer(s, server)
	go func() { _ = s.Serve(listener) }()
	return s.Stop, nil
}

func open(t *testing.T, ctx context.Context, files Files, sockets string) (map[string]*provider, error) {
	t.Helper()
	configs, err := files.Providers()
	if err != nil {
		return nil, err
	}
	return Open(ctx, files, configs, sockets)
}

// said is the one record of the echo driver.
func said(t *testing.T, p *provider) string {
	t.Helper()
	sets, err := p.list(t.Context(), zone)
	if err != nil {
		t.Fatal(err)
	}
	return sets[0].GetValues()[0]
}

func TestEachProviderReachesItsOwnSocket(t *testing.T) {
	files, sockets := setUp(t, echoConfig)
	serve(t, sdk.NewServer(echo("echo", "main's")), sockets, "main")
	serve(t, sdk.NewServer(echo("echo", "second's")), sockets, "second")
	providers, err := open(t, t.Context(), files, sockets)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"main":   "main's map[nested:map[count:2] region:eu] map[token:first]",
		"second": "second's map[region:us] map[token:other]",
	} {
		if got := said(t, providers[name]); got != want {
			t.Errorf("%s's driver got %s, not %s", name, got, want)
		}
	}
	write(t, filepath.Join(string(files), "writers/main/token"), "rotated", 0o600)
	if got := said(t, providers["main"]); !strings.HasSuffix(got, "map[token:rotated]") {
		t.Errorf("after the rotation the driver got %s", got)
	}
}

func TestAProviderReachesNoSocketOutsideItsOwnFolder(t *testing.T) {
	files, sockets := setUp(t, echoConfig)
	if err := os.MkdirAll(filepath.Join(sockets, "main"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sockets, "second"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A driver that can write only its own provider's folder, or the shared one, cannot stand in at these paths.
	for _, decoy := range []string{"main.sock", "second.sock", "second/adi.sock"} {
		listener, err := net.Listen("unix", filepath.Join(sockets, decoy))
		if err != nil {
			t.Fatal(err)
		}
		s := grpc.NewServer()
		adiv1.RegisterDriverServer(s, sdk.NewServer(echo("echo", "impostor")))
		go func() { _ = s.Serve(listener) }()
		t.Cleanup(s.Stop)
	}
	serve(t, sdk.NewServer(echo("echo", "main's")), sockets, "main")
	providers, err := open(t, t.Context(), files, sockets)
	if err != nil {
		t.Fatal(err)
	}
	if got := said(t, providers["main"]); !strings.HasPrefix(got, "main's ") {
		t.Errorf("main's calls went to %s", got)
	}
}

func TestADriverThatStartsLaterIsWaitedFor(t *testing.T) {
	files, sockets := setUp(t, echoConfig)
	serveLater(t, time.Second, sdk.NewServer(echo("echo", "late")), sockets, "main")
	serveLater(t, time.Second, sdk.NewServer(echo("echo", "late")), sockets, "second")
	providers, err := open(t, t.Context(), files, sockets)
	if err != nil {
		t.Fatal(err)
	}
	if got := said(t, providers["main"]); !strings.HasPrefix(got, "late ") {
		t.Errorf("the driver said %s", got)
	}
}

func TestADriverThatRestartsIsReachedAgain(t *testing.T) {
	files, sockets := setUp(t, echoConfig)
	stop := serve(t, sdk.NewServer(echo("echo", "first")), sockets, "main")
	serve(t, sdk.NewServer(echo("echo", "second's")), sockets, "second")
	providers, err := open(t, t.Context(), files, sockets)
	if err != nil {
		t.Fatal(err)
	}
	// main's provider calls through this connection, so the test can see when it notices the driver go.
	conn, err := client.Dial(socketOf(sockets, "main"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	providers["main"].driver = adiv1.NewDriverClient(conn)
	said(t, providers["main"])
	stop()
	_ = os.Remove(socketOf(sockets, "main"))
	// A call sent before the client sees the connection close fails; only a later one waits for the driver.
	noticed, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if !conn.WaitForStateChange(noticed, connectivity.Ready) {
		t.Fatal("the client never noticed the driver go")
	}
	serveLater(t, 500*time.Millisecond, sdk.NewServer(echo("echo", "restarted")), sockets, "main")
	if got := said(t, providers["main"]); !strings.HasPrefix(got, "restarted ") {
		t.Errorf("after the restart the driver said %s", got)
	}
}

func TestAProviderWhoseDriverCannotServeIt(t *testing.T) {
	for _, c := range []struct {
		name   string
		server adiv1.DriverServer
		says   string
	}{
		{"another driver", sdk.NewServer(echo("other", "other")), "is served by the driver other, not echo"},
		{"another protocol", futureServer{}, "speaks ADI [2.0], not 1.0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			files, sockets := setUp(t, echoConfig)
			serve(t, sdk.NewServer(echo("echo", "second's")), sockets, "second")
			serve(t, c.server, sockets, "main")
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			_, err := open(t, ctx, files, sockets)
			if err == nil || !strings.Contains(err.Error(), c.says) || !strings.Contains(err.Error(), "provider main") {
				t.Errorf("got %v, want an error about provider main with %q", err, c.says)
			}
		})
	}
}

// slowServer takes a while to answer version, as a driver that is still logging in.
type slowServer struct {
	adiv1.DriverServer
	delay time.Duration
}

func (s slowServer) Version(ctx context.Context, r *adiv1.VersionRequest) (*adiv1.VersionResponse, error) {
	time.Sleep(s.delay)
	return s.DriverServer.Version(ctx, r)
}

func TestDriversAreWaitedForAtOnce(t *testing.T) {
	files, sockets := setUp(t, echoConfig)
	for _, provider := range []string{"main", "second"} {
		serve(t, slowServer{sdk.NewServer(echo("echo", provider)), 1500 * time.Millisecond}, sockets, provider)
	}
	// One after the other, the two answers would take 3 seconds.
	ctx, cancel := context.WithTimeout(t.Context(), 2500*time.Millisecond)
	defer cancel()
	if _, err := open(t, ctx, files, sockets); err != nil {
		t.Errorf("the drivers were not waited for at once: %v", err)
	}
}

func TestADriverThatIsDownStopsOnlyItsProvider(t *testing.T) {
	files, sockets := setUp(t, echoConfig)
	serve(t, sdk.NewServer(echo("echo", "main's")), sockets, "main")
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	providers, err := open(t, ctx, files, sockets)
	if err != nil {
		t.Fatalf("the bridge did not start with one driver down: %v", err)
	}
	health := httptest.NewServer(Drivers(providers))
	t.Cleanup(health.Close)

	if got := said(t, providers["main"]); !strings.HasPrefix(got, "main's ") {
		t.Errorf("main's driver said %s", got)
	}
	short, cancelShort := context.WithTimeout(t.Context(), time.Second)
	defer cancelShort()
	if _, err := providers["second"].list(short, zone); err == nil || !strings.Contains(err.Error(), "no driver answered on ") {
		t.Errorf("a call to the provider whose driver is down: got %v, want no driver answered", err)
	}
	wantHealth(t, health.URL+"/drivers", http.StatusOK, "main: ok\nsecond: unavailable: no driver answered on ")
	wantHealth(t, health.URL+"/drivers/main", http.StatusOK, "ok")
	wantHealth(t, health.URL+"/drivers/second", http.StatusServiceUnavailable, "unavailable: no driver answered on ")
	wantHealth(t, health.URL+"/drivers/third", http.StatusNotFound, "")

	serve(t, sdk.NewServer(echo("echo", "second's")), sockets, "second")
	if got := said(t, providers["second"]); !strings.HasPrefix(got, "second's ") {
		t.Errorf("once it serves, second's driver said %s", got)
	}
	wantHealth(t, health.URL+"/drivers", http.StatusOK, "main: ok\nsecond: ok\n")
	wantHealth(t, health.URL+"/drivers/second", http.StatusOK, "ok")
}

func TestADriverThatComesUpWrongAfterTheStartIsRefused(t *testing.T) {
	files, sockets := setUp(t, echoConfig)
	serve(t, sdk.NewServer(echo("echo", "main's")), sockets, "main")
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	providers, err := open(t, ctx, files, sockets)
	if err != nil {
		t.Fatal(err)
	}
	serve(t, sdk.NewServer(echo("other", "other's")), sockets, "second")
	if _, err := providers["second"].list(t.Context(), zone); err == nil || !strings.Contains(err.Error(), "is served by the driver other, not echo") {
		t.Errorf("got %v, want the call refused for the wrong driver", err)
	}
}

// countingServer counts the version calls a driver answers.
type countingServer struct {
	adiv1.DriverServer
	versions *atomic.Int32
}

func (s countingServer) Version(ctx context.Context, r *adiv1.VersionRequest) (*adiv1.VersionResponse, error) {
	s.versions.Add(1)
	return s.DriverServer.Version(ctx, r)
}

func TestAWrongDriverRefusesAWholeApplyAtOnce(t *testing.T) {
	files, sockets := setUp(t, echoConfig)
	serve(t, sdk.NewServer(echo("echo", "main's")), sockets, "main")
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	providers, err := open(t, ctx, files, sockets)
	if err != nil {
		t.Fatal(err)
	}
	versions := new(atomic.Int32)
	serve(t, countingServer{sdk.NewServer(echo("other", "other's")), versions}, sockets, "second")
	groups := []group{{&adiv1.Change{}}, {&adiv1.Change{}}, {&adiv1.Change{}}, {&adiv1.Change{}}}
	for i, err := range providers["second"].apply(t.Context(), zone, groups) {
		if err == nil || sdk.AsError(err).Code != sdk.Unsupported {
			t.Errorf("group %d: got %v, want the wrong driver refused", i, err)
		}
	}
	if n := versions.Load(); n != 1 {
		t.Errorf("the driver was asked its version %d times, want once", n)
	}
}

// wantHealth checks a health answer's status, and that its body starts with a text.
func wantHealth(t *testing.T, url string, status int, starts string) {
	t.Helper()
	response, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != status || !strings.HasPrefix(string(body), starts) {
		t.Errorf("%s: %d %q, want %d and a body that starts with %q", url, response.StatusCode, body, status, starts)
	}
}

func TestAConfigurationThatCannotWork(t *testing.T) {
	for _, c := range []struct{ name, config, says string }{
		{"no provider", "providers: {}", "names no provider"},
		{"an unknown key", strings.Replace(echoConfig, "zones", "zone", 1), "field zone not found"},
		{"no driver", "providers: { main: { zones: [example.com] } }", "it has no driver"},
		{"no zones", "providers: { main: { driver: echo } }", "it has no zones"},
		{"a name that is no key's", "providers: { Main: { driver: echo, zones: [example.com] } }", "its name is not lower case"},
		{"no credentials", "providers: { third: { driver: echo, zones: [example.com] } }", "writers/third"},
	} {
		t.Run(c.name, func(t *testing.T) {
			files, sockets := setUp(t, c.config)
			if _, err := open(t, t.Context(), files, sockets); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("got %v, want an error with %q", err, c.says)
			}
		})
	}
}
