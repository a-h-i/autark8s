// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/internal/iproute"
	"github.com/a-h-i/autark8s/dev-platform/internal/rootca"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// fakeNetd is the network daemon's links, and its part in the user's root.
type fakeNetd struct {
	routes []iproute.Route
	mu     sync.Mutex
	// links are the links made, by namespace, with what each leads to.
	links map[string]protocol.LinkSpec
	// stall: a request for a link waits until its caller gives up.
	stall bool
	// refusal: the answer to every request for a link, made before anything is made.
	refusal *protocol.Error
	// refusedGateway: when set, refusal answers only the requests that name this gateway.
	refusedGateway netip.Prefix
	// failAfterMaking: a request for a link makes it, then fails.
	failAfterMaking bool
	// whileMaking runs as a request for a link is answered, outside the daemon's lock.
	whileMaking func()
	// removeFailure: the answer to every request to remove a link.
	removeFailure *protocol.Error
	// requests counts the requests for a link.
	requests int
	// trusted is the user's root in the system trust store, in DER.
	trusted []byte
	// trustFailure and untrustFailure: the answer to the next request to make and to untrust a root.
	trustFailure, untrustFailure *protocol.Error
	// lostAnswer: the next request to make a root makes it and puts it in the store, and its answer is lost.
	lostAnswer bool
	// otherKey: the next root's intermediate is for another key than the one asked for.
	otherKey bool
	// makeRequests counts the requests to make a root.
	makeRequests int
}

// trustHTTP answers the requests to make, read and untrust the user's root, with the rule.
func (f *fakeNetd) trustHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	refuse := func(e *protocol.Error) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(e.Status())
		_ = json.NewEncoder(w).Encode(protocol.ErrorBody{Error: e})
	}
	answer := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	uid := uint32(os.Getuid())
	switch r.Method {
	case http.MethodDelete:
		if failure := f.untrustFailure; failure != nil {
			f.untrustFailure = nil
			refuse(failure)
			return
		}
		f.trusted = nil
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodGet:
		if f.trusted == nil {
			refuse(&protocol.Error{Code: protocol.CodeNotFound, Message: "no root"})
			return
		}
		answer(protocol.TrustedRoot{UID: uid, SHA256: fingerprint(f.trusted)})
		return
	}
	f.makeRequests++
	var spec protocol.TrustedRootSpec
	if err := json.NewDecoder(r.Body).Decode(&spec); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if failure := f.trustFailure; failure != nil {
		f.trustFailure = nil
		refuse(failure)
		return
	}
	key, err := rootca.PublicKey(spec.PublicKey)
	if err != nil {
		refuse(&protocol.Error{Code: protocol.CodeRefused, Message: err.Error()})
		return
	}
	if f.otherKey {
		f.otherKey = false
		other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		key = &other.PublicKey
	}
	root, intermediate, err := rootca.Issue(uid, key, time.Now())
	if err != nil {
		refuse(&protocol.Error{Code: protocol.CodeInternal, Message: err.Error()})
		return
	}
	f.trusted = root
	if f.lostAnswer {
		f.lostAnswer = false
		refuse(&protocol.Error{Code: protocol.CodeInternal, Message: "the answer was lost"})
		return
	}
	answer(protocol.TrustedRoot{UID: uid, SHA256: fingerprint(root), Root: root, Intermediate: intermediate})
}

func (f *fakeNetd) Routes(context.Context) ([]iproute.Route, error) { return f.routes, nil }

// Linked is the kernel's view of the links.
func (f *fakeNetd) Linked(namespace string) (bool, error) {
	_, ok := f.link(namespace)
	return ok, nil
}

// link reads a namespace's link.
func (f *fakeNetd) link(namespace string) (protocol.LinkSpec, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	spec, ok := f.links[namespace]
	return spec, ok
}

// drop: a namespace's link went with its network namespace.
func (f *fakeNetd) drop(namespace string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.links, namespace)
}

// refuse has the daemon refuse every link, or those that name a gateway; nil has it refuse none.
func (f *fakeNetd) refuse(e *protocol.Error, gateway ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refusal, f.refusedGateway = e, netip.Prefix{}
	if len(gateway) > 0 {
		f.refusedGateway = netip.MustParsePrefix(gateway[0])
	}
}

func (f *fakeNetd) setStall(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stall = on
}

// ServeHTTP answers the requests for a namespace's link.
func (f *fakeNetd) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	namespace := r.PathValue("namespace")
	refuse := func(e *protocol.Error) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(e.Status())
		_ = json.NewEncoder(w).Encode(protocol.ErrorBody{Error: e})
	}
	f.mu.Lock()
	if r.Method == http.MethodPut && f.stall {
		f.mu.Unlock()
		<-r.Context().Done()
		return
	}
	if hook := f.whileMaking; r.Method == http.MethodPut && hook != nil {
		f.whileMaking = nil
		defer hook()
	}
	defer f.mu.Unlock()
	if r.Method == http.MethodDelete {
		if f.removeFailure != nil {
			refuse(f.removeFailure)
			return
		}
		delete(f.links, namespace)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	f.requests++
	var spec protocol.LinkSpec
	if err := json.NewDecoder(r.Body).Decode(&spec); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if f.refusal != nil && (!f.refusedGateway.IsValid() || slices.Contains(spec.Gateways, f.refusedGateway)) {
		refuse(f.refusal)
		return
	}
	f.links[namespace] = spec
	if f.failAfterMaking {
		refuse(&protocol.Error{Code: protocol.CodeInternal, Message: "ip: failed"})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(protocol.Link{Namespace: namespace, Name: protocol.LinkName(0),
		Workstation: netip.MustParsePrefix("198.18.0.1/30"), Inside: netip.MustParsePrefix("198.18.0.2/30"), Suffix: suffixOf(namespace)})
}

// fakeInside is a namespace's network namespace.
type fakeInside struct {
	gateways []netip.Prefix
	// connected: its link and its way to the internet are up.
	connected bool
	// vswitches are the gateways of each vSwitch, by VLAN ID.
	vswitches map[int][]netip.Prefix
	// uplinks are the hosts with a tap, and attached those whose taps carry each vSwitch's VLAN.
	uplinks  map[int]bool
	attached map[int]map[int]bool
}

// fakeInsides are the namespaces' networks.
type fakeInsides struct {
	mu   sync.Mutex
	netd *fakeNetd
	held map[string]*fakeInside
	// netns stands for the path of every network namespace.
	netns string
	// failures are the answers to the next call of each method, made before it does anything.
	failures map[string]error
	// stalls are the methods whose calls wait until their caller gives up.
	stalls map[string]bool
}

var errInside = errors.New("bridge: failed")

// failNext has the next call of a method fail.
func (f *fakeInsides) failNext(method string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failures[method] = errInside
}

// stallOn sets whether the calls of a method wait until their caller gives up.
func (f *fakeInsides) stallOn(method string, on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stalls[method] = on
}

// in runs a method on a namespace's network once nothing stalls or fails it.
func (f *fakeInsides) in(ctx context.Context, method, name string, do func(*fakeInside) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stalls[method] {
		f.mu.Unlock()
		<-ctx.Done()
		f.mu.Lock()
		return ctx.Err()
	}
	if err := f.failures[method]; err != nil {
		delete(f.failures, method)
		return err
	}
	inside, ok := f.held[name]
	if !ok {
		return fmt.Errorf("namespace %s's network is not held", name)
	}
	return do(inside)
}

func (f *fakeInsides) Hold(_ context.Context, name string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.failures["Hold"]; err != nil {
		delete(f.failures, "Hold")
		return false, err
	}
	if f.held[name] != nil {
		return false, nil
	}
	f.held[name] = &fakeInside{vswitches: map[int][]netip.Prefix{}, uplinks: map[int]bool{}, attached: map[int]map[int]bool{}}
	return true, nil
}

func (f *fakeInsides) Held(_ context.Context, name string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.held[name] != nil, nil
}

func (f *fakeInsides) Release(ctx context.Context, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.failures["Release"]; err != nil {
		delete(f.failures, "Release")
		return err
	}
	delete(f.held, name)
	f.netd.drop(name)
	return nil
}

func (f *fakeInsides) Enter(ctx context.Context, name string) (Entry, error) {
	return Entry{Unit: holderUnit(name), User: f.netns, Net: f.netns}, f.in(ctx, "Enter", name, func(*fakeInside) error { return nil })
}

func (f *fakeInsides) Links(ctx context.Context, name string) (links []iproute.Link, err error) {
	return links, f.in(ctx, "Links", name, func(n *fakeInside) error {
		links = append(links, iproute.Link{Name: protocol.InsideBridge, Kind: "bridge", Addresses: n.gateways})
		for vlan, gateways := range n.vswitches {
			links = append(links, iproute.Link{Name: protocol.VLANName(vlan), Parent: protocol.InsideBridge, VLAN: vlan, Addresses: gateways})
		}
		for host := range n.uplinks {
			links = append(links, iproute.Link{Name: protocol.TapName(host), Kind: "tun", Master: protocol.InsideBridge})
		}
		return nil
	})
}

func (f *fakeInsides) SetBridge(ctx context.Context, name string, gateways []netip.Prefix) error {
	return f.in(ctx, "SetBridge", name, func(n *fakeInside) error { n.gateways = gateways; return nil })
}

func (f *fakeInsides) Connect(ctx context.Context, name string, _ protocol.Link) error {
	return f.in(ctx, "Connect", name, func(n *fakeInside) error { n.connected = true; return nil })
}

func (f *fakeInsides) SetVSwitch(ctx context.Context, name string, vlan int, gateways []netip.Prefix) error {
	return f.in(ctx, "SetVSwitch", name, func(n *fakeInside) error { n.vswitches[vlan] = gateways; return nil })
}

func (f *fakeInsides) RemoveVSwitch(ctx context.Context, name string, vlan int) error {
	return f.in(ctx, "RemoveVSwitch", name, func(n *fakeInside) error {
		delete(n.vswitches, vlan)
		delete(n.attached, vlan)
		return nil
	})
}

func (f *fakeInsides) SetUplink(ctx context.Context, name string, host int) error {
	return f.in(ctx, "SetUplink", name, func(n *fakeInside) error { n.uplinks[host] = true; return nil })
}

func (f *fakeInsides) RemoveUplink(ctx context.Context, name string, host int) error {
	return f.in(ctx, "RemoveUplink", name, func(n *fakeInside) error {
		delete(n.uplinks, host)
		for _, hosts := range n.attached {
			delete(hosts, host)
		}
		return nil
	})
}

func (f *fakeInsides) Attach(ctx context.Context, name string, vlan, host int) error {
	return f.in(ctx, "Attach", name, func(n *fakeInside) error {
		if n.vswitches[vlan] == nil || !n.uplinks[host] {
			return fmt.Errorf("no vSwitch %d or no tap of host %d", vlan, host)
		}
		if n.attached[vlan] == nil {
			n.attached[vlan] = map[int]bool{}
		}
		n.attached[vlan][host] = true
		return nil
	})
}

func (f *fakeInsides) Detach(ctx context.Context, name string, vlan, host int) error {
	return f.in(ctx, "Detach", name, func(n *fakeInside) error { delete(n.attached[vlan], host); return nil })
}

// read answers what a namespace's network holds; nothing when it is not held.
func (f *fakeInsides) read(name string) fakeInside {
	f.mu.Lock()
	defer f.mu.Unlock()
	if n := f.held[name]; n != nil {
		return *n
	}
	return fakeInside{}
}

// names are the namespaces whose networks are held.
func (f *fakeInsides) names() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Sorted(maps.Keys(f.held))
}

// uplinkCount is how many taps every network holds together.
func (f *fakeInsides) uplinkCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, inside := range f.held {
		n += len(inside.uplinks)
	}
	return n
}

// vswitchCount is how many vSwitches every network holds together.
func (f *fakeInsides) vswitchCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, inside := range f.held {
		n += len(inside.vswitches)
	}
	return n
}

// carries says whether a host's tap carries a vSwitch's VLAN.
func (f *fakeInsides) carries(name string, vlan, host int) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.held[name] != nil && f.held[name].attached[vlan][host]
}

// reboot: every network is gone with its link, as after a restart of the workstation.
func (f *fakeInsides) reboot() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for name := range f.held {
		delete(f.held, name)
		f.netd.drop(name)
	}
}

// fakeVM is a VM as the fake of systemd holds it.
type fakeVM struct {
	state  protocol.VMState
	in     Entry
	args   []string
	resets int
}

// fakeMachines is systemd and QEMU: units that run until shut down or killed.
type fakeMachines struct {
	mu  sync.Mutex
	vms map[string]*fakeVM
	// driveTypes: the drives QEMU makes, when not all.
	driveTypes []protocol.DriveType
	// ignoreShutdown: a guest that does not shut down when asked.
	ignoreShutdown bool
	// startFailure: the answer to every start.
	startFailure error
	// endsAtOnce: what QEMU says as it ends right after a start, while systemd still shows its unit running.
	endsAtOnce string
	// whenStarting runs as a VM's unit is started.
	whenStarting func(unit string)
	// shutdownFailure: the answer to every request to shut a guest down, as from a QMP socket that does not answer.
	shutdownFailure error
	// resetFailure: the answer to every request to reset a VM in place, as from a QMP socket that does not answer.
	resetFailure error
	// killFailure: the answer to a power cut of each unit it names, which leaves the unit as it is.
	killFailure              map[string]error
	starts, shutdowns, kills int
	// left is how long the last start, shutdown and kill each had before its deadline.
	left map[string]time.Duration
}

// record keeps how long a call had before its deadline; the caller holds mu.
func (m *fakeMachines) record(call string, ctx context.Context) {
	if m.left == nil {
		m.left = map[string]time.Duration{}
	}
	if deadline, ok := ctx.Deadline(); ok {
		m.left[call] = time.Until(deadline)
	}
}

func (m *fakeMachines) DriveTypes(context.Context) ([]protocol.DriveType, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.driveTypes == nil {
		return driveTypes, nil
	}
	return m.driveTypes, nil
}

func (m *fakeMachines) Start(ctx context.Context, unit string, in Entry, args []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.record("start", ctx)
	if m.whenStarting != nil {
		m.whenStarting(unit)
	}
	if m.startFailure != nil {
		return m.startFailure
	}
	if vm, ok := m.vms[unit]; ok && vm.state == protocol.VMRunning {
		return fmt.Errorf("unit %s already runs", unit)
	}
	m.starts++
	m.vms[unit] = &fakeVM{state: protocol.VMRunning, in: in, args: args}
	return nil
}

func (m *fakeMachines) Await(_ context.Context, unit, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.endsAtOnce == "" {
		return nil
	}
	m.vms[unit].state = protocol.VMFailed
	return errors.New(m.endsAtOnce)
}

func (m *fakeMachines) States(_ context.Context, units []string) (map[string]protocol.VMState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]protocol.VMState{}
	for _, u := range units {
		out[u] = protocol.VMStopped
		if vm, ok := m.vms[u]; ok {
			out[u] = vm.state
		}
	}
	return out, nil
}

func (m *fakeMachines) Shutdown(ctx context.Context, qmp string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.record("shutdown", ctx)
	m.shutdowns++
	if m.shutdownFailure != nil {
		return m.shutdownFailure
	}
	u := unit(strings.TrimSuffix(filepath.Base(qmp), ".qmp"))
	if vm, ok := m.vms[u]; ok && !m.ignoreShutdown && vm.state == protocol.VMRunning {
		delete(m.vms, u)
	}
	return nil
}

func (m *fakeMachines) Reset(_ context.Context, qmp string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.resetFailure != nil {
		return m.resetFailure
	}
	vm, ok := m.vms[unit(strings.TrimSuffix(filepath.Base(qmp), ".qmp"))]
	if !ok || vm.state != protocol.VMRunning {
		return fmt.Errorf("no VM answers on %s", qmp)
	}
	vm.resets++
	return nil
}

func (m *fakeMachines) Kill(ctx context.Context, unit string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.record("kill", ctx)
	m.kills++
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := m.killFailure[unit]; err != nil {
		return err
	}
	delete(m.vms, unit)
	return nil
}

// set puts a unit in a state, as a crash does.
func (m *fakeMachines) set(unit string, state protocol.VMState) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.vms[unit].state = state
}

// vm reads a unit.
func (m *fakeMachines) vm(unit string) (fakeVM, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	vm, ok := m.vms[unit]
	if !ok {
		return fakeVM{state: protocol.VMStopped}, false
	}
	return *vm, true
}

// holds says whether a running VM holds a tap.
func (m *fakeMachines) holds(tap string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, vm := range m.vms {
		if vm.state == protocol.VMRunning && slices.Contains(vm.args, "tap,id=uplink,ifname="+tap+",script=no,downscript=no") {
			return true
		}
	}
	return false
}

// reboot: every unit is gone, as after a restart of the workstation.
func (m *fakeMachines) reboot() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.vms = map[string]*fakeVM{}
}

// fakeImages reads an image's format from its first bytes and its size from its file's, from the one file it opens with
// openRegular, and copies its bytes.
// A stalled copy writes a few bytes, says so on stalled when it is set, then waits until its caller gives up, or until
// release is closed.
type fakeImages struct {
	stall   bool
	release chan struct{}
	stalled chan string
	// remakeFolder: a stalled copy makes its folder again once it stops waiting, as a copy that began before its
	// server's removal and made its folder after it does; a released one then writes the drive.
	remakeFolder bool
	// dataFile: the external data file every image reads as having.
	dataFile string
	// backing: the backing file every image reads as having.
	backing string
	// failRead, when set, answers each read of an image whose path it is given, with an error in place of the image when
	// it gives one.
	failRead func(path string) error
	// reading, when set, runs before each read of an image with the path read.
	reading func(path string)
	// inspected, when set, runs after each read of an image with the count of reads so far.
	inspected func(reads int)
	reads     int
	// hang: a read of the image at this path says so on hung, when it is set, and waits until its caller gives up.
	hang string
	hung chan string
}

func (f *fakeImages) Inspect(ctx context.Context, path string) (Image, error) {
	if path == f.hang {
		if f.hung != nil {
			f.hung <- path
		}
		<-ctx.Done()
		return Image{}, ctx.Err()
	}
	if f.reading != nil {
		f.reading(path)
	}
	file, err := openRegular(path)
	if err != nil {
		return Image{}, err
	}
	defer file.Close()
	if f.failRead != nil {
		if err := f.failRead(path); err != nil {
			return Image{}, err
		}
	}
	info, err := file.Stat()
	if err != nil {
		return Image{}, err
	}
	head := make([]byte, probeBytes)
	n, err := file.ReadAt(head, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return Image{}, err
	}
	image := Image{Path: path, Format: imageFormat(head[:n]), Size: info.Size(), Backing: f.backing}
	image.Specific.Data.DataFile = f.dataFile
	if f.inspected != nil {
		f.reads++
		f.inspected(f.reads)
	}
	return image, nil
}

func (f *fakeImages) CopyRaw(ctx context.Context, image Image, to string) error {
	if f.stall {
		if err := os.WriteFile(to, []byte("half"), 0o600); err != nil {
			return err
		}
		if f.stalled != nil {
			f.stalled <- to
		}
		select {
		case <-ctx.Done():
		case <-f.release:
		}
		if f.remakeFolder {
			if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
				return err
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if f.remakeFolder {
			return os.WriteFile(to, []byte("whole"), 0o600)
		}
		if err := os.Remove(to); err != nil {
			return err
		}
	}
	return copyFile(image.Path, to)
}

// world is an engine on a record in a folder, served on its socket, with fakes of the network daemon, the namespaces' networks, systemd, QEMU
// and qemu-img.
type world struct {
	t          *testing.T
	dir        string
	netd       *fakeNetd
	insides    *fakeInsides
	netSock    string
	machines   *fakeMachines
	images     *fakeImages
	containers *fakeContainers
	serverHost ServerHost
	services   ServiceHost
	engine     *Engine
	client     *protocol.EngineClient
	stop       func()
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, dir: socketDir(t), netd: &fakeNetd{links: map[string]protocol.LinkSpec{}},
		machines: &fakeMachines{vms: map[string]*fakeVM{}}, images: &fakeImages{}, containers: newFakeContainers()}
	w.insides = &fakeInsides{netd: w.netd, held: map[string]*fakeInside{}, netns: filepath.Join(w.dir, "netns"), failures: map[string]error{}, stalls: map[string]bool{}}
	if err := os.WriteFile(w.insides.netns, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	firmware := Firmware{Code: filepath.Join(w.dir, "OVMF_CODE.fd"), Vars: filepath.Join(w.dir, "OVMF_VARS.fd")}
	for path, size := range map[string]int{firmware.Code: 4096, firmware.Vars: 1024} {
		if err := os.WriteFile(path, bytes.Repeat([]byte{0xa5}, size), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w.serverHost = ServerHost{
		Machines:  w.machines,
		Images:    w.images,
		Dir:       filepath.Join(w.dir, "state", "servers"),
		Runtime:   filepath.Join(w.dir, "run"),
		Firmware:  []Firmware{{Code: filepath.Join(w.dir, "missing"), Vars: filepath.Join(w.dir, "missing")}, firmware},
		StopLimit: 300 * time.Millisecond,
		MemoryMiB: 8192,
	}
	w.services = ServiceHost{
		Containers:   w.containers,
		Dir:          filepath.Join(w.dir, "state", "services"),
		Answers:      w.containers.answers,
		RecordServer: dnsAddress,
		Git:          w.containers.git.dial,
	}
	w.services.ACME = acmeOf{w.containers}
	w.services.Points, w.services.S3 = w.containers.point, S3Client{Dial: w.containers.dialS3}
	w.services.Registry = RegistryClient{Dial: w.containers.dialRegistry, Limit: 2 * time.Second}
	t.Cleanup(w.containers.s3.stopAll)
	t.Cleanup(w.containers.zot.stopAll)
	w.services.OIDC = OIDCClient{Dial: w.containers.dialOIDC}
	t.Cleanup(w.containers.oidc.stopAll)
	w.netSock = filepath.Join(w.dir, "net.sock")
	listener, err := net.Listen("unix", w.netSock)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("PUT /v1/links/{namespace}", w.netd)
	mux.Handle("DELETE /v1/links/{namespace}", w.netd)
	mux.HandleFunc("PUT /v1/trusted-root", w.netd.trustHTTP)
	mux.HandleFunc("GET /v1/trusted-root", w.netd.trustHTTP)
	mux.HandleFunc("DELETE /v1/trusted-root", w.netd.trustHTTP)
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
	w.engine = New(store, protocol.NewNetClient(netSock), w.netd, w.insides, w.serverHost, w.services)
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

// fakeService is a service's unit as the fake of systemd and Podman holds it.
type fakeService struct {
	state     protocol.ServiceState
	in        Entry
	container Container
	reloads   int
}

// fakeContainers is Podman and systemd for services: an image store, and units that run until stopped. Each started
// DNS service answers on its address.
type fakeContainers struct {
	mu sync.Mutex
	// images are the images in the user's store.
	images map[string]bool
	// registry says whether a pull reaches the registry.
	registry bool
	// missing: Podman is not installed.
	missing bool
	units   map[string]*fakeService
	// checked are the named.conf files BIND was asked to check, in order.
	checked []string
	// refuse: the answer to every check.
	refuse error
	// silent: a started DNS service never answers.
	silent bool
	// answering are the units of the DNS services that answer, by address.
	answering map[netip.AddrPort]string
	pulls     int
	// pulling, when set, is closed as the next pull begins, which then waits for release.
	pulling, release chan struct{}
	// startFailure: the answer to every start, after which systemd keeps starting the unit again.
	startFailure error
	// failing: when set, startFailure answers only the starts of this image.
	failing string
	// whenStarted, when set, is called with each unit as its container starts.
	whenStarted func(unit string)
	// whenStopping, when set, is called with each unit as its stop begins.
	whenStopping func(unit string)
	// unstoppable is a unit whose stop fails and leaves it as it was.
	unstoppable string
	// whenAsked, when set, is called as a DNS service is asked whether it answers.
	whenAsked func()
	// unreadable, when set, is a unit whose state can't be read.
	unreadable string
	// git is every Git service's Soft Serve.
	git *fakeGit
	// acme is every ACME service's step-ca.
	acme *fakeACME
	// s3 is every S3 service's RustFS.
	s3 *fakeS3
	// zot is every registry's zot.
	zot *fakeRegistry
	// oidc is every OIDC service's mock server.
	oidc *fakeOIDC
}

func newFakeContainers() *fakeContainers {
	return &fakeContainers{images: map[string]bool{DNSImage: true}, registry: true, units: map[string]*fakeService{},
		answering: map[netip.AddrPort]string{}, git: newFakeGit(), acme: &fakeACME{}, s3: newFakeS3(), zot: &fakeRegistry{running: map[string]*fakeZot{}},
		oidc: &fakeOIDC{running: map[string]*fakeIssuer{}}}
}

var errNoPodman = &protocol.Error{Code: protocol.CodeUnsupported, Message: "Podman is not installed"}

func (c *fakeContainers) Present(_ context.Context, image string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.missing {
		return false, errNoPodman
	}
	return c.images[image], nil
}

func (c *fakeContainers) Pull(_ context.Context, image string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pulling != nil {
		pulling, release := c.pulling, c.release
		c.pulling = nil
		c.mu.Unlock()
		close(pulling)
		<-release
		c.mu.Lock()
	}
	c.pulls++
	if !c.registry {
		return &protocol.Error{Code: protocol.CodeUnavailable, Message: "the image " + image + " is not on this workstation and could not be pulled: no registry"}
	}
	c.images[image] = true
	return nil
}

func (c *fakeContainers) Check(_ context.Context, ct Container) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.images[ct.Image] {
		return fmt.Errorf("no image %s", ct.Image)
	}
	conf, err := os.ReadFile(filepath.Join(ct.Mounts[0].Host, "named.conf"))
	if err != nil {
		return err
	}
	c.checked = append(c.checked, string(conf))
	return c.refuse
}

func (c *fakeContainers) Start(ctx context.Context, unit string, in Entry, ct Container) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if c.missing {
		return errNoPodman
	}
	if u, ok := c.units[unit]; ok && u.state != protocol.ServiceFailed {
		return fmt.Errorf("Failed to start transient service unit: Unit %s was already loaded or has a fragment file.", unit)
	}
	if c.startFailure != nil && (c.failing == "" || c.failing == ct.Image) {
		c.units[unit] = &fakeService{state: protocol.ServiceStarting, in: in, container: ct}
		return c.startFailure
	}
	c.units[unit] = &fakeService{state: protocol.ServiceRunning, in: in, container: ct}
	if c.whenStarted != nil {
		c.whenStarted(unit)
	}
	if ct.Image == GitImage {
		return c.git.start(unit, ct)
	}
	if ct.Image == ACMEImage {
		return c.acme.start(ct)
	}
	if ct.Image == S3Image {
		return c.s3.start(unit, ct)
	}
	if ct.Image == RegistryImage {
		return c.zot.start(unit, ct)
	}
	if ct.Image == OIDCImage {
		return c.oidc.start(unit, ct)
	}
	return c.listen(unit)
}

// listen has a running DNS service listen where its named.conf says now, and nowhere else. Every service of these tests
// is on one network, so a loopback address answers for the unit that listened there last.
func (c *fakeContainers) listen(unit string) error {
	c.deaf(unit)
	if c.silent {
		return nil
	}
	conf, err := os.ReadFile(filepath.Join(c.units[unit].container.Mounts[0].Host, "named.conf"))
	if err != nil {
		return err
	}
	for _, at := range listensOf(string(conf)) {
		c.answering[at] = unit
	}
	return nil
}

// deaf has a unit listen nowhere.
func (c *fakeContainers) deaf(unit string) {
	for at, holder := range c.answering {
		if holder == unit {
			delete(c.answering, at)
		}
	}
}

// listensOf reads each address and port a named.conf listens on.
func listensOf(conf string) []netip.AddrPort {
	var listens []netip.AddrPort
	for line := range strings.Lines(conf) {
		port, addrs, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(line), "listen-on port "), " { ")
		number, err := strconv.ParseUint(port, 10, 16)
		if !ok || err != nil {
			continue
		}
		for addr := range strings.SplitSeq(strings.TrimSuffix(addrs, " };"), " ") {
			listens = append(listens, netip.AddrPortFrom(netip.MustParseAddr(strings.TrimSuffix(addr, ";")), uint16(number)))
		}
	}
	return listens
}

// listening says whether a DNS service answers at an address and port.
func (c *fakeContainers) listening(at netip.AddrPort) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.answering[at]
	return ok
}

func (c *fakeContainers) Stop(ctx context.Context, unit string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.whenStopping != nil {
		c.whenStopping(unit)
	}
	if unit == c.unstoppable {
		return errors.New("systemctl --user stop: exit status 1")
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	c.git.stop(unit)
	c.s3.stop(unit)
	c.zot.stop(unit)
	c.oidc.stop(unit)
	delete(c.units, unit)
	c.deaf(unit)
	return nil
}

func (c *fakeContainers) Reload(_ context.Context, unit string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	u, ok := c.units[unit]
	if !ok || u.state != protocol.ServiceRunning {
		return fmt.Errorf("no container with name or ID %q found", strings.TrimSuffix(unit, ".service"))
	}
	u.reloads++
	return c.listen(unit)
}

func (c *fakeContainers) States(ctx context.Context, units []string) (map[string]protocol.ServiceState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	states := map[string]protocol.ServiceState{}
	for _, unit := range units {
		if unit == c.unreadable {
			return nil, errors.New("systemctl --user show: exit status 1")
		}
		if u, ok := c.units[unit]; ok {
			states[unit] = u.state
		}
	}
	return states, nil
}

func (c *fakeContainers) answers(_ context.Context, at netip.AddrPort) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.whenAsked != nil {
		c.whenAsked()
	}
	unit, ok := c.answering[at]
	if !ok {
		return &protocol.Error{Code: protocol.CodeInternal, Message: fmt.Sprintf("the DNS service did not answer on %s", at)}
	}
	if u := c.units[unit]; u != nil {
		u.state = protocol.ServiceRunning // a container that answers has told systemd it runs
	}
	return nil
}

// running says whether a unit runs.
func (c *fakeContainers) running(unit string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.units[unit]
	return ok
}

// reloads counts the SIGHUPs a unit was sent.
func (c *fakeContainers) reloads(unit string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if u, ok := c.units[unit]; ok {
		return u.reloads
	}
	return 0
}

// lastChecked is the last named.conf BIND was asked to check.
func (c *fakeContainers) lastChecked() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.checked) == 0 {
		return ""
	}
	return c.checked[len(c.checked)-1]
}

// fail: a unit's container exited, as when named crashes and systemd gives up starting it again.
func (c *fakeContainers) fail(unit string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if u, ok := c.units[unit]; ok {
		u.state = protocol.ServiceFailed
	}
	c.deaf(unit)
}

// restarting: a unit's container exited and systemd is starting it again; it answers again when comesBack says so.
func (c *fakeContainers) restarting(unit string, at netip.AddrPort, comesBack bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.units[unit].state = protocol.ServiceStarting
	delete(c.answering, at)
	if comesBack {
		c.answering[at] = unit
	}
}

// reboot: no unit runs, as after a restart of the workstation.
func (c *fakeContainers) reboot() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.units = map[string]*fakeService{}
	c.answering = map[netip.AddrPort]string{}
	c.git.reboot()
	c.s3.stopAll()
	c.zot.stopAll()
	c.oidc.stopAll()
}
