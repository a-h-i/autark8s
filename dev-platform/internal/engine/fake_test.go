// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

const (
	me    = uint32(1000)
	other = uint32(1001)
)

type fakeNetwork struct {
	owner    uint32
	gateways []netip.Prefix
	// leftover: a bridge the daemon began and never marked.
	leftover bool
}

// fakeNetd is the network daemon's two requests the engine sends, and the kernel's view of what it made.
type fakeNetd struct {
	mu       sync.Mutex
	networks map[int]fakeNetwork
	// takenFirst: a network another user makes just before the engine's request for it arrives.
	takenFirst map[int]bool
	// stall: a create request waits until its caller gives up.
	stall bool
	// refusal: the answer to every create request, made before anything is made.
	refusal *protocol.Error
	// failAfterMaking: a create request makes the network, then fails.
	failAfterMaking bool
	// leaveLeftover: a create request begins the bridge, then fails.
	leaveLeftover bool
	// whileCreating runs as a create request is answered, outside the daemon's lock.
	whileCreating func()
	// removeFailure: the answer to every remove request.
	removeFailure *protocol.Error
	creates       int
}

func (f *fakeNetd) Bridge(network int) (Bridge, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, ok := f.networks[network]
	switch {
	case !ok:
		return BridgeMissing, nil
	case n.leftover:
		return BridgeLeftover, nil
	case n.owner == me:
		return BridgeMine, nil
	default:
		return BridgeOther, nil
	}
}

// reboot: every network is gone, as after a restart of the workstation.
func (f *fakeNetd) reboot() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.networks = map[int]fakeNetwork{}
}

func (f *fakeNetd) set(network int, n fakeNetwork) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.networks[network] = n
}

func (f *fakeNetd) network(network int) (fakeNetwork, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, ok := f.networks[network]
	return n, ok
}

func (f *fakeNetd) mine() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []int
	for id, n := range f.networks {
		if n.owner == me {
			out = append(out, id)
		}
	}
	return out
}

func (f *fakeNetd) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	network, err := strconv.Atoi(r.PathValue("network"))
	if err != nil {
		http.Error(w, "bad network", http.StatusBadRequest)
		return
	}
	answer := func(status int, value any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(value)
	}
	refuse := func(e *protocol.Error) { answer(e.Status(), protocol.ErrorBody{Error: e}) }
	f.mu.Lock()
	if r.Method == http.MethodPut && f.stall {
		f.mu.Unlock()
		<-r.Context().Done()
		return
	}
	if hook := f.whileCreating; r.Method == http.MethodPut && hook != nil {
		f.whileCreating = nil
		defer hook()
	}
	defer f.mu.Unlock()
	if r.Method == http.MethodPut {
		f.creates++
	}
	if f.takenFirst[network] {
		delete(f.takenFirst, network)
		f.networks[network] = fakeNetwork{owner: other}
	}
	if n, ok := f.networks[network]; ok && !n.leftover && n.owner != me {
		refuse(&protocol.Error{Code: protocol.CodeRefused, Message: fmt.Sprintf("network %d belongs to another user", network)})
		return
	}
	if r.Method == http.MethodDelete {
		if f.removeFailure != nil {
			refuse(f.removeFailure)
			return
		}
		delete(f.networks, network)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var spec protocol.NetworkSpec
	if err := json.NewDecoder(r.Body).Decode(&spec); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if f.refusal != nil {
		refuse(f.refusal)
		return
	}
	for id, n := range f.networks {
		for _, held := range n.gateways {
			for _, gateway := range spec.Gateways {
				if id != network && held.Masked().Overlaps(gateway.Masked()) {
					refuse(&protocol.Error{Code: protocol.CodeConflict, Message: fmt.Sprintf("%s overlaps the route %s on a8s%d", gateway, held.Masked(), id)})
					return
				}
			}
		}
	}
	if f.leaveLeftover {
		f.leaveLeftover = false
		f.networks[network] = fakeNetwork{leftover: true}
		refuse(&protocol.Error{Code: protocol.CodeInternal, Message: "ip: failed"})
		return
	}
	f.networks[network] = fakeNetwork{owner: me, gateways: spec.Gateways}
	if f.failAfterMaking {
		refuse(&protocol.Error{Code: protocol.CodeInternal, Message: "nft: failed"})
		return
	}
	answer(http.StatusOK, protocol.Network{ID: network, Name: fmt.Sprintf("a8s%d", network), Gateways: spec.Gateways})
}

// world is an engine on a record in a folder, served on its socket, with a fake network daemon.
type world struct {
	t       *testing.T
	dir     string
	netd    *fakeNetd
	netSock string
	engine  *Engine
	client  *protocol.EngineClient
	stop    func()
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, dir: socketDir(t), netd: &fakeNetd{networks: map[int]fakeNetwork{}, takenFirst: map[int]bool{}}}
	w.netSock = filepath.Join(w.dir, "net.sock")
	listener, err := net.Listen("unix", w.netSock)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("PUT /v1/networks/{network}", w.netd)
	mux.Handle("DELETE /v1/networks/{network}", w.netd)
	netd := &http.Server{Handler: mux}
	go func() { _ = netd.Serve(listener) }()
	t.Cleanup(func() { _ = netd.Close() })
	w.start(w.netSock)
	t.Cleanup(func() { w.stop() })
	return w
}

// start opens the record and serves a new engine on it, which reaches the network daemon on netSock.
func (w *world) start(netSock string) {
	w.t.Helper()
	store, err := OpenStore(context.Background(), filepath.Join(w.dir, "state"))
	if err != nil {
		w.t.Fatal(err)
	}
	w.engine = New(store, protocol.NewNetClient(netSock), w.netd)
	engineSock := filepath.Join(w.dir, "engine.sock")
	listener, err := net.Listen("unix", engineSock)
	if err != nil {
		w.t.Fatal(err)
	}
	server := &http.Server{Handler: NewHandler(w.engine)}
	go func() { _ = server.Serve(listener) }()
	w.client = protocol.NewEngineClient(engineSock)
	w.stop = func() {
		_ = server.Close()
		_ = listener.Close() // server.Close misses a listener its Serve has not taken yet
		_ = store.Close()
	}
}

// restart stops the engine and starts a new one on the same record.
func (w *world) restart() {
	w.stop()
	w.start(w.netSock)
}

func (w *world) create(name string, gateways ...string) (protocol.Namespace, error) {
	return w.client.CreateNamespace(context.Background(), name, protocol.NamespaceSpec{Gateways: prefixes(gateways...)})
}

func (w *world) mustCreate(name string, gateways ...string) protocol.Namespace {
	w.t.Helper()
	ns, err := w.create(name, gateways...)
	if err != nil {
		w.t.Fatalf("create %s: %v", name, err)
	}
	return ns
}

func (w *world) list() []protocol.Namespace {
	w.t.Helper()
	namespaces, err := w.client.Namespaces(context.Background())
	if err != nil {
		w.t.Fatalf("list: %v", err)
	}
	return namespaces
}

// socketDir is a temporary folder with a path short enough for a Unix domain socket in it.
func socketDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "engine")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func prefixes(texts ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(texts))
	for i, text := range texts {
		out[i] = netip.MustParsePrefix(text)
	}
	return out
}

// code reads the protocol's error code of a failed request.
func code(err error) protocol.ErrorCode {
	var answer *protocol.Error
	if errors.As(err, &answer) {
		return answer.Code
	}
	return ""
}

// source reads which daemon a failed request's error comes from.
func source(err error) protocol.ErrorSource {
	var answer *protocol.Error
	if errors.As(err, &answer) {
		return answer.Source
	}
	return ""
}
