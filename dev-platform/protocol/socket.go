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
	"syscall"
)

// Unreachable says why a daemon's socket could not be opened.
type Unreachable int

const (
	// SocketOther: the socket could not be opened for another reason.
	SocketOther Unreachable = iota
	// SocketMissing: no socket is at the path.
	SocketMissing
	// SocketDenied: the caller may not open the socket.
	SocketDenied
	// SocketRefused: nothing accepts connections on the socket.
	SocketRefused
)

// DialError is a request that never reached its daemon: the socket could not be opened.
type DialError struct {
	Reason Unreachable
	// Err is the request's failure, which says what was sent and why the socket could not be opened.
	Err error
}

func (e *DialError) Error() string { return e.Err.Error() }

func (e *DialError) Unwrap() error { return e.Err }

// socket sends requests as JSON over HTTP on a Unix domain socket, each on a connection of its own.
type socket struct {
	http *http.Client
}

func newSocket(path string) socket {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", path)
		},
		DisableKeepAlives: true,
	}
	return socket{http: &http.Client{Transport: transport}}
}

// do sends a request with a body, when not nil, and reads its answer into out, when not nil. It returns an *Error when
// the daemon refused, and a *DialError when the daemon was never reached.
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
