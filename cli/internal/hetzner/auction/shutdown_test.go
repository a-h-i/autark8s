// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package auction

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
)

type singleListener struct {
	conn   net.Conn
	closed chan struct{}
	once   sync.Once
}

func (l *singleListener) Addr() net.Addr { return l.conn.LocalAddr() }
func (l *singleListener) Close() error   { close(l.closed); return nil }
func (l *singleListener) Accept() (net.Conn, error) {
	var conn net.Conn
	l.once.Do(func() { conn = l.conn })
	if conn != nil {
		return conn, nil
	}
	<-l.closed
	return nil, net.ErrClosed
}

type heldBody struct {
	net.Conn
	started, release chan struct{}
}

func (c *heldBody) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if n > 0 && string(b[:n]) == "signed-in" {
		close(c.started)
		<-c.release
	}
	return n, err
}

func TestShutdownJoinsStatusWriter(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		server, client := net.Pipe()
		defer client.Close()
		conn := &heldBody{Conn: server, started: make(chan struct{}), release: make(chan struct{})}
		r := New(io.Discard, io.Discard, nil)
		r.Listen = func(string, string) (net.Listener, error) {
			return &singleListener{conn: conn, closed: make(chan struct{})}, nil
		}
		w := watcher{Runner: r, dir: dir}
		stop := w.listen()
		if _, err := io.WriteString(client, "POST / HTTP/1.1\r\nHost: localhost\r\nContent-Length: 9\r\n\r\n"); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(client, "signed-in"); err != nil {
			t.Fatal(err)
		}
		<-conn.started
		done := make(chan struct{})
		go func() { stop(); close(done) }()
		synctest.Wait()
		select {
		case <-done:
			t.Error("shutdown returned before the outstanding POST completed")
		default:
		}
		close(conn.release)
		<-done
		synctest.Wait()
		if b, err := os.ReadFile(filepath.Join(dir, "robot-sign-in")); err != nil || string(b) != "signed-in\n" {
			t.Fatalf("status %q, err %v", b, err)
		}
	})
}
