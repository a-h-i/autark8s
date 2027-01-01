// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package protocol

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// socketPath is a path for a socket in a short folder of the test's own.
func socketPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "protocol")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "test.sock")
}

func TestASocketThatCannotBeOpenedSaysWhy(t *testing.T) {
	missing := socketPath(t)

	refused := socketPath(t)
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: refused, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	listener.SetUnlinkOnClose(false)
	_ = listener.Close()

	denied := socketPath(t)
	listener, err = net.ListenUnix("unix", &net.UnixAddr{Name: denied, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := os.Chmod(denied, 0); err != nil {
		t.Fatal(err)
	}

	cases := map[string]DialReason{missing: SocketMissing, refused: SocketRefused}
	if os.Geteuid() != 0 {
		cases[denied] = SocketDenied
	}
	for path, want := range cases {
		err := NewEngineClient(path).RemoveNamespace(context.Background(), "dev")
		var unreached *DialError
		if !errors.As(err, &unreached) || unreached.Reason != want {
			t.Errorf("%s: %#v, want the reason %d", filepath.Base(filepath.Dir(path)), err, want)
			continue
		}
		if !strings.Contains(err.Error(), `Delete "http://autark8s-dev/v1/namespaces/dev"`) {
			t.Errorf("the error does not say what was sent: %v", err)
		}
	}
}

func TestAnAnswerIsNotADialError(t *testing.T) {
	path := socketPath(t)
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":{"code":"conflict","message":"taken"}}`))
	})}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()

	err = NewNetClient(path).RemoveLink(context.Background(), "dev")
	var answer *Error
	var unreached *DialError
	if !errors.As(err, &answer) || answer.Code != CodeConflict || errors.As(err, &unreached) {
		t.Errorf("got %#v, want the daemon's conflict", err)
	}
}

func TestAFailureAfterTheSocketOpenedIsNotADialError(t *testing.T) {
	path := socketPath(t)
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()

	err = NewNetClient(path).RemoveLink(context.Background(), "dev")
	var unreached *DialError
	if err == nil || errors.As(err, &unreached) {
		t.Errorf("got %#v, want a failure that is not a DialError", err)
	}
}

func TestARequestWithADescriptorIsSentThoughTheDaemonClosesOnceItHasReadIt(t *testing.T) {
	path := socketPath(t)
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_, _ = conn.Read(make([]byte, 64))
			_ = conn.Close()
		}
	}()
	for i := range 5000 {
		conn, err := net.Dial("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		n, err := (&passingConn{UnixConn: conn.(*net.UnixConn), file: os.Stdin}).Write([]byte("a request"))
		if err != nil || n != len("a request") {
			t.Fatalf("sent %d bytes: %v", n, err)
		}
		// Every so often, waits for the daemon's close, so that dials don't outrun the listener's queue.
		if i%1000 == 999 {
			_, _ = conn.Read(make([]byte, 1))
		}
		_ = conn.Close()
	}
}

func TestARemovalNamedDotDotNeverRemovesTheNamespace(t *testing.T) {
	path := socketPath(t)
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	var removed atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("DELETE /v1/namespaces/{name}", func(http.ResponseWriter, *http.Request) { removed.Add(1) })
	mux.HandleFunc("DELETE /v1/namespaces/{namespace}/{kind}/{name}", func(http.ResponseWriter, *http.Request) {})
	server := &http.Server{Handler: mux}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()

	ctx := context.Background()
	c := NewEngineClient(path)
	removals := map[string]func() error{
		"record":     func() error { _, err := c.RemoveRecord(ctx, "dev", ".."); return err },
		"zone":       func() error { _, err := c.RemoveZone(ctx, "dev", ".."); return err },
		"repository": func() error { _, err := c.RemoveRepository(ctx, "dev", ".."); return err },
		"git key":    func() error { _, err := c.RemoveGitKey(ctx, "dev", ".."); return err },
		"bucket":     func() error { _, err := c.RemoveBucket(ctx, "dev", ".."); return err },
		"user":       func() error { _, err := c.RemoveUser(ctx, "dev", ".."); return err },
		"service":    func() error { return c.RemoveService(ctx, "dev", "..") },
	}
	for what, remove := range removals {
		err := remove()
		if removed.Swap(0) != 0 {
			t.Errorf("%s: removing \"..\" removed the namespace", what)
		}
		if err == nil || !strings.Contains(err.Error(), "HTTP 307") {
			t.Errorf("%s: got %v, want the redirect as the failure", what, err)
		}
	}
}
