// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// requestTimeout bounds one request's work; it is below the time systemd gives a unit to stop.
const requestTimeout = 75 * time.Second

// copyTimeout bounds a request that may copy a base OS image onto a server's first drive: a create, or a start that
// finishes one. Stopping the engine meanwhile cuts the copy, and the next such request copies again.
const copyTimeout = 30 * time.Minute

// timeout is how long a request may work.
func timeout(r *http.Request) time.Duration {
	if r.Method == http.MethodPost && (r.URL.Path == protocol.ServersPath || strings.HasSuffix(r.URL.Path, "/start")) {
		return copyTimeout
	}
	return requestTimeout
}

// Limits bound how long the server waits.
type Limits struct {
	// Idle is how long the server stays once no connection is open.
	Idle time.Duration
	// Read is how long a caller has to send a whole request.
	Read time.Duration
}

// DefaultLimits are the limits the daemon runs with.
var DefaultLimits = Limits{Idle: 30 * time.Second, Read: 15 * time.Second}

// NewHandler serves the engine's requests. Each runs to its end or its timeout, whether or not the caller stays.
func NewHandler(e *Engine) http.Handler {
	mux := http.NewServeMux()
	handle := func(pattern string, request func(r *http.Request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			value, err := request(r)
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
	handle("GET /v1/version", func(*http.Request) (any, error) {
		return protocol.Version{Protocol: protocol.ProtocolVersion, Engine: build()}, nil
	})
	handle("/", func(r *http.Request) (any, error) {
		return nil, fail(protocol.CodeNotFound, "the engine has no request %s %s: it may be older than this client (GET %s says its version)",
			r.Method, r.URL.Path, protocol.VersionPath)
	})
	handle("GET /v1/namespaces", func(r *http.Request) (any, error) {
		namespaces, err := e.List(r.Context())
		return protocol.NamespaceList{Namespaces: namespaces}, err
	})
	handle("GET /v1/namespaces/{name}", func(r *http.Request) (any, error) {
		return e.Get(r.Context(), r.PathValue("name"))
	})
	handle("PUT /v1/namespaces/{name}", func(r *http.Request) (any, error) {
		var spec protocol.NamespaceSpec
		if err := readBody(r, &spec); err != nil {
			return nil, err
		}
		return e.Create(r.Context(), r.PathValue("name"), spec)
	})
	handle("DELETE /v1/namespaces/{name}", func(r *http.Request) (any, error) {
		return nil, e.Remove(r.Context(), r.PathValue("name"))
	})
	handle("PUT /v1/namespaces/{name}/network", func(r *http.Request) (any, error) {
		return e.MakeNetwork(r.Context(), r.PathValue("name"))
	})
	handle("GET /v1/servers", func(r *http.Request) (any, error) {
		servers, err := e.Servers(r.Context(), r.URL.Query().Get("namespace"))
		return protocol.ServerList{Servers: servers}, err
	})
	handle("POST /v1/servers", func(r *http.Request) (any, error) {
		var spec protocol.ServerSpec
		if err := readBody(r, &spec); err != nil {
			return nil, err
		}
		return e.CreateServer(r.Context(), spec)
	})
	handle("GET /v1/servers/{id}", func(r *http.Request) (any, error) {
		return e.Server(r.Context(), r.PathValue("id"))
	})
	handle("DELETE /v1/servers/{id}", func(r *http.Request) (any, error) {
		return nil, e.RemoveServer(r.Context(), r.PathValue("id"))
	})
	handle("POST /v1/servers/{id}/start", func(r *http.Request) (any, error) {
		return e.StartServer(r.Context(), r.PathValue("id"))
	})
	handle("POST /v1/servers/{id}/stop", func(r *http.Request) (any, error) {
		return e.StopServer(r.Context(), r.PathValue("id"))
	})
	handle("POST /v1/servers/{id}/reset", func(r *http.Request) (any, error) {
		return e.ResetServer(r.Context(), r.PathValue("id"))
	})
	handle("GET /v1/vswitches", func(r *http.Request) (any, error) {
		switches, err := e.VSwitches(r.Context(), r.URL.Query().Get("namespace"))
		return protocol.ProviderVSwitchList{VSwitches: switches}, err
	})
	handle("POST /v1/vswitches", func(r *http.Request) (any, error) {
		var spec protocol.ProviderVSwitchSpec
		if err := readBody(r, &spec); err != nil {
			return nil, err
		}
		return e.CreateVSwitch(r.Context(), spec)
	})
	handle("GET /v1/vswitches/{id}", func(r *http.Request) (any, error) {
		return e.VSwitch(r.Context(), r.PathValue("id"))
	})
	handle("DELETE /v1/vswitches/{id}", func(r *http.Request) (any, error) {
		return nil, e.RemoveVSwitch(r.Context(), r.PathValue("id"))
	})
	handle("PUT /v1/vswitches/{id}/servers/{server}", func(r *http.Request) (any, error) {
		return e.Attach(r.Context(), r.PathValue("id"), r.PathValue("server"))
	})
	handle("DELETE /v1/vswitches/{id}/servers/{server}", func(r *http.Request) (any, error) {
		return e.Detach(r.Context(), r.PathValue("id"), r.PathValue("server"))
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := timeout(r)
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), limit)
		defer cancel()
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(limit + DefaultLimits.Read))
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		mux.ServeHTTP(recorder, r.WithContext(ctx))
		log.Printf("%s %q: %d %q", r.Method, r.URL.Path, recorder.status, recorder.failure)
	})
}

// build is the engine's module version, or the commit it was built from.
func build() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	revision, modified := "", ""
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.modified":
			if setting.Value == "true" {
				modified = "+modified"
			}
		}
	}
	if info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	if revision != "" {
		return revision + modified
	}
	return "unknown"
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

func readBody(r *http.Request, into any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, 256<<10))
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
