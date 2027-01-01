// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package protocol

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"syscall"
)

// DialReason says why a daemon's socket could not be opened.
type DialReason int

const (
	// SocketOther: the socket could not be opened for another reason.
	SocketOther DialReason = iota
	// SocketMissing: no socket is at the path.
	SocketMissing
	// SocketDenied: the caller may not open the socket.
	SocketDenied
	// SocketRefused: nothing accepts connections on the socket.
	SocketRefused
)

// DialError is a request that never reached its daemon: the socket could not be opened.
type DialError struct {
	Reason DialReason
	// Err is the request's failure, which says what was sent and why the socket could not be opened.
	Err error
}

func (e *DialError) Error() string { return e.Err.Error() }

func (e *DialError) Unwrap() error { return e.Err }

// socket sends requests as JSON over HTTP on a Unix domain socket, each on a connection of its own.
type socket struct {
	nothingRemoved func()
	path           string
	http           *http.Client
}

func newSocket(path string) socket { return dialing(path, nil) }

// passing is the socket with a file sent with each request, as a descriptor the daemon receives.
func (s socket) passing(file *os.File) socket { return dialing(s.path, file) }

func dialing(path string, file *os.File) socket {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			conn, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
			if err != nil || file == nil {
				return conn, err
			}
			return &passingConn{UnixConn: conn.(*net.UnixConn), file: file}, nil
		},
		DisableKeepAlives: true,
	}
	return socket{path: path, http: &http.Client{Transport: transport, CheckRedirect: answerAsItIs}}
}

// answerAsItIs keeps the client from following a redirect, so a request only ever reaches the path it was sent to.
func answerAsItIs(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

// passingConn sends a file's descriptor with the first bytes written.
type passingConn struct {
	*net.UnixConn
	file *os.File
}

func (c *passingConn) Write(b []byte) (int, error) {
	if c.file == nil || len(b) == 0 {
		return c.UnixConn.Write(b)
	}
	rights := syscall.UnixRights(int(c.file.Fd()))
	n, _, err := c.UnixConn.WriteMsgUnix(b, rights, nil)
	if err != nil {
		return n, err
	}
	c.file = nil
	// An empty write fails once the daemon has answered and closed the connection.
	if n == len(b) {
		return n, nil
	}
	rest, err := c.UnixConn.Write(b[n:])
	return n + rest, err
}

// ReadFrom keeps the writer from going round Write.
func (c *passingConn) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{c}, r)
}

// do sends a request with an optional body, reads its answer into an optional out, and fails as the clients say.
func (s socket) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://autark8s-dev"+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return dialError(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		var failed ErrorBody
		if json.Unmarshal(raw, &failed) == nil && failed.Error != nil {
			return failed.Error
		}
		return fmt.Errorf("%s %s: HTTP %d", method, path, resp.StatusCode)
	}
	if method == http.MethodDelete && resp.Header.Get(RemovedHeader) == "false" && s.nothingRemoved != nil {
		s.nothingRemoved()
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

// dialError is a failed request as a *DialError when its socket could not be opened, or as it is.
func dialError(err error) error {
	var op *net.OpError
	if !errors.As(err, &op) || op.Op != "dial" {
		return err
	}
	reason := SocketOther
	switch {
	case errors.Is(err, fs.ErrNotExist):
		reason = SocketMissing
	case errors.Is(err, fs.ErrPermission):
		reason = SocketDenied
	case errors.Is(err, syscall.ECONNREFUSED):
		reason = SocketRefused
	}
	return &DialError{Reason: reason, Err: err}
}
