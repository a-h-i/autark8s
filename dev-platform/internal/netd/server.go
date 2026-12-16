// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"syscall"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/internal/serve"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// requestTimeout bounds one request's work on the workstation; it is below the time systemd gives a unit to stop.
const requestTimeout = time.Minute

// DefaultLimits are the limits the daemon runs with.
var DefaultLimits = serve.Limits{Idle: 5 * time.Second, Read: 15 * time.Second, Work: requestTimeout, Connections: 32}

// The keys of a request's context: the user who sent it, and its connection.
type (
	peerUID    struct{}
	callerConn struct{}
)

// NewHandler serves the daemon's requests, and nothing else, from a Manager. Each is carried out for the caller's user,
// to its end or its timeout, whether or not the caller stays.
func NewHandler(m *Manager) http.Handler {
	routes := serve.NewRoutes(DefaultLimits, serve.RouteOptions{Body: 64 << 10, Caller: func(r *http.Request) string {
		uid, _ := r.Context().Value(peerUID{}).(uint32)
		return fmt.Sprintf(" uid=%d", uid)
	}})
	handle := func(pattern string, request func(r *http.Request, uid uint32) (any, error)) {
		routes.Handle(pattern, func(r *http.Request) (any, error) {
			uid, known := r.Context().Value(peerUID{}).(uint32)
			if !known {
				return nil, fail(protocol.CodeRefused, "the caller's user is not known")
			}
			return request(r, uid)
		})
	}
	handle("PUT /v1/links/{namespace}", func(r *http.Request, uid uint32) (any, error) {
		var spec protocol.LinkSpec
		if err := routes.ReadBody(r, &spec); err != nil {
			return nil, err
		}
		conn, _ := r.Context().Value(callerConn{}).(*receivingConn)
		if conn == nil {
			return nil, fail(protocol.CodeInternal, "the connection brings no descriptors")
		}
		file := conn.take()
		if file == nil {
			return nil, fail(protocol.CodeInvalid, "the request comes without the descriptor of a network namespace")
		}
		defer file.Close()
		netns, err := openNetNS(file)
		if err != nil {
			return nil, err
		}
		return m.MakeLink(r.Context(), uid, r.PathValue("namespace"), netns, spec)
	})
	handle("DELETE /v1/links/{namespace}", func(r *http.Request, uid uint32) (any, error) {
		return nil, m.RemoveLink(r.Context(), uid, r.PathValue("namespace"))
	})
	handle("PUT /v1/trusted-root", func(r *http.Request, uid uint32) (any, error) {
		var spec protocol.TrustedRootSpec
		if err := routes.ReadBody(r, &spec); err != nil {
			return nil, err
		}
		return m.MakeRoot(r.Context(), uid, spec)
	})
	handle("GET /v1/trusted-root", func(r *http.Request, uid uint32) (any, error) {
		return m.TrustedRoot(r.Context(), uid)
	})
	handle("DELETE /v1/trusted-root", func(r *http.Request, uid uint32) (any, error) {
		return nil, m.UntrustRoot(r.Context(), uid)
	})
	return routes
}

// Serve answers requests on a listener as serve.Serve does, each carrying its connection and the user at its other end.
func Serve(ctx context.Context, listener net.Listener, handler http.Handler, limits serve.Limits) error {
	return serve.Serve(ctx, receivingListener{listener}, handler, limits, withCaller)
}

// withCaller records a connection, and the user at its other end as the kernel names it.
func withCaller(ctx context.Context, conn net.Conn) context.Context {
	caller, ok := conn.(*receivingConn)
	if !ok {
		return ctx
	}
	raw, err := caller.SyscallConn()
	if err != nil {
		return ctx
	}
	var peer *syscall.Ucred
	var peerErr error
	if err := raw.Control(func(fd uintptr) {
		peer, peerErr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil || peerErr != nil {
		return ctx
	}
	return context.WithValue(context.WithValue(ctx, callerConn{}, caller), peerUID{}, peer.Uid)
}
