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

// requestTimeout bounds one request's work on the workstation.
const requestTimeout = 2 * time.Minute

type peerUID struct{}

// NewHandler serves the six requests, and nothing else, from a Manager.
func NewHandler(m *Manager) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /v1/networks/{network}", func(w http.ResponseWriter, r *http.Request) {
		var spec protocol.NetworkSpec
		network, err := pathNumbers(r, "network")
		if err == nil {
			err = readBody(r, &spec)
		}
		if err != nil {
			writeError(w, err)
			return
		}
		answer(w)(m.CreateNetwork(r.Context(), network[0], spec))
	})
	mux.HandleFunc("DELETE /v1/networks/{network}", func(w http.ResponseWriter, r *http.Request) {
		network, err := pathNumbers(r, "network")
		if err != nil {
			writeError(w, err)
			return
		}
		answer(w)(nil, m.RemoveNetwork(r.Context(), network[0]))
	})
	mux.HandleFunc("PUT /v1/networks/{network}/uplinks/{host}", func(w http.ResponseWriter, r *http.Request) {
		ids, err := pathNumbers(r, "network", "host")
		if err != nil {
			writeError(w, err)
			return
		}
		uid, known := r.Context().Value(peerUID{}).(uint32)
		if !known {
			writeError(w, fail(protocol.CodeRefused, "the caller's user is not known"))
			return
		}
		answer(w)(m.CreateUplink(r.Context(), ids[0], ids[1], uid))
	})
	mux.HandleFunc("PUT /v1/networks/{network}/vswitches/{vlan}", func(w http.ResponseWriter, r *http.Request) {
		var spec protocol.VSwitchSpec
		ids, err := pathNumbers(r, "network", "vlan")
		if err == nil {
			err = readBody(r, &spec)
		}
		if err != nil {
			writeError(w, err)
			return
		}
		answer(w)(m.CreateVSwitch(r.Context(), ids[0], ids[1], spec))
	})
	mux.HandleFunc("PUT /v1/networks/{network}/vswitches/{vlan}/uplinks/{host}", func(w http.ResponseWriter, r *http.Request) {
		ids, err := pathNumbers(r, "network", "vlan", "host")
		if err != nil {
			writeError(w, err)
			return
		}
		answer(w)(nil, m.Attach(r.Context(), ids[0], ids[1], ids[2]))
	})
	mux.HandleFunc("DELETE /v1/networks/{network}/vswitches/{vlan}/uplinks/{host}", func(w http.ResponseWriter, r *http.Request) {
		ids, err := pathNumbers(r, "network", "vlan", "host")
		if err != nil {
			writeError(w, err)
			return
		}
		answer(w)(nil, m.Detach(r.Context(), ids[0], ids[1], ids[2]))
	})
	mux.HandleFunc("PUT /v1/networks/{network}/domains/{domain}", func(w http.ResponseWriter, r *http.Request) {
		var spec protocol.DomainRouteSpec
		network, err := pathNumbers(r, "network")
		if err == nil {
			err = readBody(r, &spec)
		}
		if err != nil {
			writeError(w, err)
			return
		}
		answer(w)(m.RouteDomain(r.Context(), network[0], r.PathValue("domain"), spec))
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
		defer cancel()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		mux.ServeHTTP(recorder, r.WithContext(ctx))
		uid, _ := ctx.Value(peerUID{}).(uint32)
		log.Printf("%s %s uid=%d: %d %s", r.Method, r.URL.Path, uid, recorder.status, recorder.failure)
	})
}

// Serve answers requests on a listener until no connection has been open for the idle time, or ctx ends.
func Serve(ctx context.Context, listener net.Listener, handler http.Handler, idle time.Duration) error {
	var (
		mu   sync.Mutex
		open int
		quit = make(chan struct{})
		once sync.Once
	)
	timer := time.AfterFunc(idle, func() { once.Do(func() { close(quit) }) })
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       idle,
		ConnContext:       withPeerUID,
		ConnState: func(_ net.Conn, state http.ConnState) {
			mu.Lock()
			defer mu.Unlock()
			switch state {
			case http.StateNew:
				open++
				timer.Stop()
			case http.StateClosed, http.StateHijacked:
				open--
				if open == 0 {
					timer.Reset(idle)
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

// answer writes a request's result: its value as JSON, no content for none, or its error.
func answer(w http.ResponseWriter) func(value any, err error) {
	return func(value any, err error) {
		if err != nil {
			writeError(w, err)
			return
		}
		if value == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(value)
	}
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
