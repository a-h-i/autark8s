// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package netd

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// requestTimeout bounds one request's work on the workstation; it is below the time systemd gives a unit to stop.
const requestTimeout = time.Minute

// Limits bound what a caller can hold of the server.
type Limits struct {
	// Idle is how long the server stays once no connection is open.
	Idle time.Duration
	// Read is how long a caller has to send a whole request.
	Read time.Duration
	// Connections is how many connections may be open at once; one more is closed as it arrives.
	Connections int
}

// DefaultLimits are the limits the daemon runs with.
var DefaultLimits = Limits{Idle: 5 * time.Second, Read: 15 * time.Second, Connections: 32}

type peerUID struct{}

// NewHandler serves the daemon's requests, and nothing else, from a Manager. Each is carried out for the caller's user,
// to its end or its timeout, whether or not the caller stays.
func NewHandler(m *Manager) http.Handler {
	mux := http.NewServeMux()
	handle := func(pattern string, request func(r *http.Request, uid uint32) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			uid, known := r.Context().Value(peerUID{}).(uint32)
			if !known {
				writeError(w, fail(protocol.CodeRefused, "the caller's user is not known"))
				return
			}
			value, err := request(r, uid)
			switch {
			case err != nil:
				writeError(w, err)
			case value == nil:
				w.WriteHeader(http.StatusNoContent)
			default:
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(value)
			}
		})
	}
	handle("PUT /v1/networks/{network}", func(r *http.Request, uid uint32) (any, error) {
		var spec protocol.NetworkSpec
		ids, err := pathNumbers(r, "network")
		if err == nil {
			err = readBody(r, &spec)
		}
		if err != nil {
			return nil, err
		}
		return m.CreateNetwork(r.Context(), ids[0], uid, spec)
	})
	handle("DELETE /v1/networks/{network}", func(r *http.Request, uid uint32) (any, error) {
		ids, err := pathNumbers(r, "network")
		if err != nil {
			return nil, err
		}
		return nil, m.RemoveNetwork(r.Context(), ids[0], uid)
	})
	handle("PUT /v1/networks/{network}/uplinks/{host}", func(r *http.Request, uid uint32) (any, error) {
		ids, err := pathNumbers(r, "network", "host")
		if err != nil {
			return nil, err
		}
		return m.CreateUplink(r.Context(), ids[0], ids[1], uid)
	})
	handle("PUT /v1/networks/{network}/vswitches/{vlan}", func(r *http.Request, uid uint32) (any, error) {
		var spec protocol.VSwitchSpec
		ids, err := pathNumbers(r, "network", "vlan")
		if err == nil {
			err = readBody(r, &spec)
		}
		if err != nil {
			return nil, err
		}
		return m.CreateVSwitch(r.Context(), ids[0], ids[1], uid, spec)
	})
	handle("DELETE /v1/networks/{network}/uplinks/{host}", func(r *http.Request, uid uint32) (any, error) {
		ids, err := pathNumbers(r, "network", "host")
		if err != nil {
			return nil, err
		}
		return nil, m.RemoveUplink(r.Context(), ids[0], ids[1], uid)
	})
	handle("DELETE /v1/networks/{network}/vswitches/{vlan}", func(r *http.Request, uid uint32) (any, error) {
		ids, err := pathNumbers(r, "network", "vlan")
		if err != nil {
			return nil, err
		}
		return nil, m.RemoveVSwitch(r.Context(), ids[0], ids[1], uid)
	})
	handle("PUT /v1/networks/{network}/vswitches/{vlan}/uplinks/{host}", func(r *http.Request, uid uint32) (any, error) {
		ids, err := pathNumbers(r, "network", "vlan", "host")
		if err != nil {
			return nil, err
		}
		return nil, m.Attach(r.Context(), ids[0], ids[1], ids[2], uid)
	})
	handle("DELETE /v1/networks/{network}/vswitches/{vlan}/uplinks/{host}", func(r *http.Request, uid uint32) (any, error) {
		ids, err := pathNumbers(r, "network", "vlan", "host")
		if err != nil {
			return nil, err
		}
		return nil, m.Detach(r.Context(), ids[0], ids[1], ids[2], uid)
	})
	handle("PUT /v1/networks/{network}/domains/{domain}", func(r *http.Request, uid uint32) (any, error) {
		var spec protocol.DomainRouteSpec
		ids, err := pathNumbers(r, "network")
		if err == nil {
			err = readBody(r, &spec)
		}
		if err != nil {
			return nil, err
		}
		return m.RouteDomain(r.Context(), ids[0], r.PathValue("domain"), uid, spec)
	})
	handle("DELETE /v1/networks/{network}/domains/{domain}", func(r *http.Request, uid uint32) (any, error) {
		ids, err := pathNumbers(r, "network")
		if err != nil {
			return nil, err
		}
		return nil, m.RemoveDomain(r.Context(), ids[0], r.PathValue("domain"), uid)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), requestTimeout)
		defer cancel()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		mux.ServeHTTP(recorder, r.WithContext(ctx))
		uid, _ := ctx.Value(peerUID{}).(uint32)
		log.Printf("%s %q uid=%d: %d %q", r.Method, r.URL.Path, uid, recorder.status, recorder.failure)
	})
}

// Serve answers requests on a listener until no connection has been open for the idle time, or ctx ends.
func Serve(ctx context.Context, listener net.Listener, handler http.Handler, limits Limits) error {
	var (
		mu   sync.Mutex
		open int
		quit = make(chan struct{})
		once sync.Once
	)
	timer := time.AfterFunc(limits.Idle, func() { once.Do(func() { close(quit) }) })
	server := &http.Server{
		Handler:      handler,
		ReadTimeout:  limits.Read,
		WriteTimeout: limits.Read + requestTimeout,
		IdleTimeout:  limits.Idle,
		ConnContext:  withPeerUID,
		ConnState: func(conn net.Conn, state http.ConnState) {
			mu.Lock()
			defer mu.Unlock()
			switch state {
			case http.StateNew:
				open++
				timer.Stop()
				if open > limits.Connections {
					_ = conn.Close()
				}
			case http.StateClosed, http.StateHijacked:
				open--
				if open == 0 {
					timer.Reset(limits.Idle)
				}
			}
		},
	}
	stopped := make(chan error, 1)
	go func() {
		select {
		case <-quit:
		case <-ctx.Done():
		}
		stopped <- server.Shutdown(context.WithoutCancel(ctx))
	}()
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return <-stopped
}

// withPeerUID records the user at the other end of a Unix domain socket, as the kernel names it.
func withPeerUID(ctx context.Context, conn net.Conn) context.Context {
	unix, ok := conn.(*net.UnixConn)
	if !ok {
		return ctx
	}
	raw, err := unix.SyscallConn()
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
	return context.WithValue(ctx, peerUID{}, peer.Uid)
}

// pathNumbers reads the named path values, each a number written the one way strconv writes it.
func pathNumbers(r *http.Request, names ...string) ([]int, error) {
	numbers := make([]int, len(names))
	for i, name := range names {
		value := r.PathValue(name)
		number, err := strconv.Atoi(value)
		if err != nil || strconv.Itoa(number) != value {
			return nil, fail(protocol.CodeInvalid, "%s: %q is not a number", name, value)
		}
		numbers[i] = number
	}
	return numbers, nil
}

func readBody(r *http.Request, into any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		return fail(protocol.CodeInvalid, "the request's body: %v", err)
	}
	return nil
}

func writeError(w http.ResponseWriter, err error) {
	var failure *protocol.Error
	if !errors.As(err, &failure) {
		failure = &protocol.Error{Code: protocol.CodeInternal, Message: err.Error()}
	}
	if recorder, ok := w.(*statusRecorder); ok {
		recorder.failure = failure.Message
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(failure.Status())
	_ = json.NewEncoder(w).Encode(protocol.ErrorBody{Error: failure})
}

type statusRecorder struct {
	http.ResponseWriter
	status  int
	failure string
}

func (s *statusRecorder) WriteHeader(status int) {
	s.status = status
	s.ResponseWriter.WriteHeader(status)
}
