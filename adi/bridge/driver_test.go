// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package bridge

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	adiv1 "github.com/a-h-i/autark8s/adi/proto/autark8s/adi/v1"
	"github.com/a-h-i/autark8s/adi/sdk"
)

// TestMain is the driver autark8s-dns-echo when the test binary runs under that name. Its zones hold one record that
// tells the process, the settings and the credentials.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == "autark8s-dns-echo" {
		sdk.Main(sdk.Driver{
			Name:         "echo",
			Capabilities: func(map[string]any) ([]string, error) { return nil, nil },
			Open: func(_ context.Context, settings map[string]any, credentials map[string]string) (sdk.Provider, error) {
				return echo{said: fmt.Sprint(settings, credentials)}, nil
			},
		})
	}
	os.Exit(m.Run())
}

type echo struct {
	sdk.Unimplemented
	said string
}

func (e echo) Records(_ context.Context, zone string) ([]*adiv1.RecordSet, error) {
	return []*adiv1.RecordSet{{Name: zone, Type: "TXT", Ttl: 60, Values: []string{strconv.Itoa(os.Getpid()) + " " + e.said}}}, nil
}

func (echo) Apply(context.Context, string, []*adiv1.Change) error { return nil }

const echoConfig = "providers: { main: { driver: echo, settings: { region: eu, nested: { count: 2 } }, zones: [Example.com.] } }"

// install puts drivers on PATH and gives the bridge's files.
func install(t *testing.T, config string) Files {
	t.Helper()
	binaries, files := t.TempDir(), t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(self, filepath.Join(binaries, "autark8s-dns-echo")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(binaries, "autark8s-dns-script"), `#!/bin/sh
case $1 in
version) echo '{"driver": "script", "protocols": ["1.0"], "transports": ["exec"]}' ;;
records-list) echo '{"records": [{"name": "example.com", "type": "TXT", "ttl": 60, "values": ["a script"]}]}' ;;
esac
`, 0o755)
	write(t, filepath.Join(binaries, "autark8s-dns-future"), "#!/bin/sh\necho '{\"protocols\": [\"2.0\"]}'\n", 0o755)
	t.Setenv("PATH", binaries+":"+os.Getenv("PATH"))
	write(t, filepath.Join(files, "bridge.yaml"), config, 0o600)
	write(t, filepath.Join(files, "writers/main/token"), "first", 0o600)
	write(t, filepath.Join(files, "writers/main/..data/token"), "kubernetes's own", 0o600)
	return Files(files)
}

func open(t *testing.T, files Files) (*provider, error) {
	t.Helper()
	configs, err := files.Providers()
	if err != nil {
		return nil, err
	}
	// t.TempDir's path can be longer than a socket's may be.
	sockets, err := os.MkdirTemp("", "bridge")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockets) })
	providers, err := Open(t.Context(), files, configs, sockets)
	return providers["main"], err
}

// said is the one record of the test's drivers, its first word apart.
func said(t *testing.T, p *provider) (first, rest string) {
	t.Helper()
	sets, err := p.list(t.Context(), zone)
	if err != nil {
		t.Fatal(err)
	}
	first, rest, _ = strings.Cut(sets[0].GetValues()[0], " ")
	return first, rest
}

func TestADriverWithGRPCKeepsRunning(t *testing.T) {
	files := install(t, echoConfig)
	p, err := open(t, files)
	if err != nil {
		t.Fatal(err)
	}
	process, got := said(t, p)
	if want := "map[nested:map[count:2] region:eu] map[token:first]"; got != want {
		t.Errorf("the driver got %s, not %s", got, want)
	}
	write(t, filepath.Join(string(files), "writers/main/token"), "rotated", 0o600)
	again, got := said(t, p)
	if again != process {
		t.Error("the second call ran in another process")
	}
	if !strings.HasSuffix(got, "map[token:rotated]") {
		t.Errorf("after the rotation the driver got %s", got)
	}

	pid, err := strconv.Atoi(process)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		sets, err := p.list(t.Context(), zone)
		if err == nil {
			if strings.HasPrefix(sets[0].GetValues()[0], process+" ") {
				t.Error("the killed process answered")
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the driver did not come back: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestADriverWithoutGRPCRunsForEachCall(t *testing.T) {
	p, err := open(t, install(t, strings.Replace(echoConfig, "echo", "script", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if first, rest := said(t, p); first+" "+rest != "a script" {
		t.Errorf("the driver said %s %s", first, rest)
	}
}

func TestAConfigurationThatCannotWork(t *testing.T) {
	for _, c := range []struct{ name, config, says string }{
		{"no provider", "providers: {}", "names no provider"},
		{"an unknown key", strings.Replace(echoConfig, "zones", "zone", 1), "field zone not found"},
		{"no driver", "providers: { main: { zones: [example.com] } }", "it has no driver"},
		{"no zones", "providers: { main: { driver: echo } }", "it has no zones"},
		{"a name that is no key's", "providers: { Main: { driver: echo, zones: [example.com] } }", "its name is not lower case"},
		{"a driver that is not there", strings.Replace(echoConfig, "echo", "missing", 1), "autark8s-dns-missing"},
		{"a driver of another protocol", strings.Replace(echoConfig, "echo", "future", 1), "speaks ADI [2.0], not 1.0"},
		{"no credentials", strings.Replace(echoConfig, "main", "second", 1), "writers/second"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := open(t, install(t, c.config)); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("got %v, want an error with %q", err, c.says)
			}
		})
	}
}
