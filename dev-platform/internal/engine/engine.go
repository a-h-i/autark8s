// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package engine is the dev platform's engine: the record of the user's namespaces, and their networks.
package engine

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// Engine carries out the protocol's requests on its record and the network daemon, one at a time, apart from the copy
// of a server's image, which runs without the lock.
type Engine struct {
	mu        sync.Mutex
	store     *Store
	networks  Networks
	kernel    Kernel
	insides   Insides
	images    Images
	firmware  []Firmware
	memoryMiB int
	files     serverFiles
	vms       vms
	services  ServiceHost
	// uid is the user the engine runs as, whose root it holds.
	uid uint32
	// copying names the servers whose image a request is copying without the lock: no other request copies it, and no
	// new server takes its ID.
	copying map[string]bool
	// now is the time a certificate's remaining life is judged at.
	now func() time.Time
}

// New returns an engine on a record, the network daemon's client, the kernel's links, the namespaces' networks, and what
// runs servers and services.
func New(store *Store, client *protocol.NetClient, kernel Kernel, insides Insides, serverHost ServerHost, serviceHost ServiceHost) *Engine {
	files := serverFiles{dir: serverHost.Dir, runtime: serverHost.Runtime}
	return &Engine{
		store:     store,
		networks:  netd{client: client},
		kernel:    kernel,
		insides:   insides,
		images:    serverHost.Images,
		firmware:  serverHost.Firmware,
		memoryMiB: serverHost.MemoryMiB,
		files:     files,
		vms:       vms{machines: serverHost.Machines, files: files, firmware: serverHost.Firmware, stopLimit: serverHost.StopLimit},
		copying:   map[string]bool{},
		services:  serviceHost,
		uid:       uint32(os.Getuid()),
		now:       time.Now,
	}
}

var namespaceName = regexp.MustCompile(`^[a-z]([a-z0-9-]*[a-z0-9])?$`)

// checkName holds a namespace's name to lower-case letters, digits and hyphens, starting with a letter.
func checkName(name string) error {
	if len(name) > protocol.MaxNamespaceName || !namespaceName.MatchString(name) {
		return fail(protocol.CodeInvalid,
			"%q is not a namespace's name: 1 to %d lower-case letters, digits and hyphens, starting with a letter and not ending with a hyphen",
			name, protocol.MaxNamespaceName)
	}
	return nil
}

// checkGateways holds a request's gateways to IPv4 addresses with a prefix, apart from each other.
func checkGateways(gateways []netip.Prefix) error {
	if len(gateways) == 0 || len(gateways) > protocol.MaxGateways {
		return fail(protocol.CodeInvalid, "a request names 1 to %d gateways", protocol.MaxGateways)
	}
	for i, gateway := range gateways {
		if !gateway.IsValid() || !gateway.Addr().Is4() {
			return fail(protocol.CodeInvalid, "a gateway is an IPv4 address with a prefix length, such as 198.51.100.1/24")
		}
		if gateway.Bits() < protocol.WidestGateway {
			return fail(protocol.CodeRefused, "%s is wider than /%d: a gateway's prefix is /%d or longer, such as %s/24",
				gateway, protocol.WidestGateway, protocol.WidestGateway, gateway.Addr())
		}
		for _, other := range gateways[:i] {
			if other.Masked().Overlaps(gateway.Masked()) {
				return fail(protocol.CodeInvalid, "%s and %s overlap", other, gateway)
			}
		}
	}
	return nil
}

// Create records a namespace, makes its network and starts its DNS service. A namespace already recorded with every
// gateway named is finished instead. The service's image is pulled first, without the lock; a new namespace whose
// network is not made or whose service does not start is removed again.
func (e *Engine) Create(ctx context.Context, name string, spec protocol.NamespaceSpec) (protocol.Namespace, error) {
	if err := checkName(name); err != nil {
		return protocol.Namespace{}, err
	}
	if len(spec.Gateways) > 0 {
		if err := checkGateways(spec.Gateways); err != nil {
			return protocol.Namespace{}, err
		}
	}
	if err := e.pullImage(ctx, DNSImage); err != nil {
		return protocol.Namespace{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var after netip.Addr
	for {
		ns, inserted, err := e.recordNamespace(ctx, name, spec, after)
		if err != nil {
			return protocol.Namespace{}, err
		}
		made, err := e.makeNetwork(ctx, ns)
		var notMade *networkNotMade
		var notStarted *serviceNotStarted
		switch {
		case inserted && errors.As(err, &notMade):
			if undo := e.store.inTx(ctx, func(tx storeTx) error { return tx.removeNamespace(ctx, name) }); undo != nil {
				return protocol.Namespace{}, errors.Join(err, undo)
			}
			if len(spec.Gateways) == 0 && routeOverlap(err) {
				after = ns.Gateways[0].Addr()
				continue
			}
			return protocol.Namespace{}, err
		case !inserted || !errors.As(err, &notStarted):
			return made, err
		}
		if _, found, readErr := e.store.namespace(ctx, name); readErr != nil || !found {
			return protocol.Namespace{}, errors.Join(err, readErr)
		}
		if undoErr := e.removeNamespace(ctx, name); undoErr != nil {
			return protocol.Namespace{}, errors.Join(err, undoErr)
		}
		return protocol.Namespace{}, reworded(err, func(message string) string {
			return fmt.Sprintf("%s. Namespace %s was not created, and nothing of it is left", message, name)
		})
	}
}

// The daemon also reports conflicts for exhausted link names and link addresses.
func routeOverlap(err error) bool {
	var failure *protocol.Error
	return errors.As(err, &failure) && failure.Source == protocol.SourceNetd &&
		failure.Code == protocol.CodeConflict && strings.Contains(failure.Message, " overlaps the route ")
}

func freeGateway(records []namespaceRecord, switches []vswitchRecord, after netip.Addr) ([]netip.Prefix, error) {
	for _, block := range protocol.AllowedRanges() {
		if block.Addr().IsPrivate() {
			continue
		}
		for addr := block.Addr(); block.Contains(addr); addr = lastAddress(netip.PrefixFrom(addr, 28)).Next() {
			candidate := []netip.Prefix{netip.PrefixFrom(addr.Next(), 28)}
			if after.Less(candidate[0].Addr()) && checkOverlaps(records, switches, candidate) == nil {
				return candidate, nil
			}
		}
	}
	return nil, fail(protocol.CodeConflict, "no free /28 in the documentation ranges: give --gateway")
}

func (e *Engine) recordNamespace(ctx context.Context, name string, spec protocol.NamespaceSpec, after netip.Addr) (namespaceRecord, bool, error) {
	var ns namespaceRecord
	inserted := false
	err := e.store.inTx(ctx, func(tx storeTx) error {
		records, err := tx.namespaces(ctx)
		if err != nil {
			return err
		}
		if i := slices.IndexFunc(records, func(r namespaceRecord) bool { return r.Name == name }); i >= 0 {
			ns = records[i]
			if i := slices.IndexFunc(spec.Gateways, func(p netip.Prefix) bool { return !slices.Contains(ns.Gateways, p) }); i >= 0 {
				return fail(protocol.CodeConflict, "namespace %s exists without the gateway %s: it holds %s. Remove it first to create it with others",
					name, spec.Gateways[i], joinPrefixes(ns.Gateways))
			}
			return nil
		}
		held, err := tx.vswitches(ctx, "")
		if err != nil {
			return err
		}
		if len(spec.Gateways) == 0 {
			spec.Gateways, err = freeGateway(records, held, after)
			if err != nil {
				return err
			}
		} else if err := checkOverlaps(records, held, spec.Gateways); err != nil {
			return err
		}
		ns = namespaceRecord{Name: name, Gateways: spec.Gateways, State: protocol.NamespaceCreating}
		inserted = true
		return tx.insertNamespace(ctx, ns)
	})
	return ns, inserted, err
}

// MakeNetwork makes a recorded namespace's network, its DNS service and its created vSwitches again, as after a
// restart of the workstation; it finishes a namespace still being created. A vSwitch the network daemon refuses leaves
// the others made.
func (e *Engine) MakeNetwork(ctx context.Context, name string) (protocol.Namespace, error) {
	if err := checkName(name); err != nil {
		return protocol.Namespace{}, err
	}
	if err := e.pullImage(ctx, DNSImage); err != nil {
		return protocol.Namespace{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	ns, err := e.recorded(ctx, name)
	if err != nil {
		return protocol.Namespace{}, err
	}
	made, err := e.makeNetwork(ctx, ns)
	if err != nil {
		return protocol.Namespace{}, err
	}
	return made, e.makeVSwitches(ctx, ns)
}

// Get reads one namespace.
func (e *Engine) Get(ctx context.Context, name string) (protocol.Namespace, error) {
	ns, err := e.recorded(ctx, name)
	if err != nil {
		return protocol.Namespace{}, err
	}
	return e.view(ctx, ns)
}

// List reads every namespace, with whether its network is on the workstation now.
func (e *Engine) List(ctx context.Context) ([]protocol.Namespace, error) {
	records, err := e.store.namespaces(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]protocol.Namespace, 0, len(records))
	for _, r := range records {
		ns, err := e.view(ctx, r)
		if err != nil {
			return nil, err
		}
		out = append(out, ns)
	}
	return out, nil
}

// Remove removes a namespace's servers, its vSwitches, its network, its services, then its record. A namespace that is
// not recorded is already removed.
func (e *Engine) Remove(ctx context.Context, name string) error {
	if err := checkName(name); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.removeNamespace(ctx, name)
}

func (e *Engine) removeNamespace(ctx context.Context, name string) error {
	_, found, err := e.store.namespace(ctx, name)
	if err != nil || !found {
		return err
	}
	held, err := e.store.servers(ctx, name)
	if err != nil {
		return err
	}
	if err := e.removeServers(ctx, held); err != nil {
		return err
	}
	switches, err := e.store.vswitches(ctx, name)
	if err != nil {
		return err
	}
	for _, v := range switches {
		if err := e.removeVSwitch(ctx, v); err != nil {
			return err
		}
	}
	linked, err := e.kernel.Linked(name)
	if err != nil {
		return err
	}
	if linked {
		if err := e.networks.RemoveLink(ctx, name); err != nil {
			return reworded(err, func(message string) string {
				return fmt.Sprintf("%s. Namespace %s is kept: remove it again once the network daemon answers", message, name)
			})
		}
	}
	if err := e.insides.Release(ctx, name); err != nil {
		return err
	}
	if err := e.removeServices(ctx, name); err != nil {
		return err
	}
	return e.store.inTx(ctx, func(tx storeTx) error { return tx.removeNamespace(ctx, name) })
}

// makeNetwork makes a namespace's network, or finishes it, records it as created, and brings its services in line with
// it, restarted when it was not there before. A network made for a namespace removed meanwhile is removed.
func (e *Engine) makeNetwork(ctx context.Context, ns namespaceRecord) (protocol.Namespace, error) {
	made, err := e.networkUp(ctx, ns)
	if err != nil {
		return protocol.Namespace{}, err
	}
	ns.State = protocol.NamespaceCreated
	err = e.store.inTx(ctx, func(tx storeTx) error { return tx.setNamespaceState(ctx, ns.Name, ns.State) })
	if errors.Is(err, errNamespaceGone) {
		return protocol.Namespace{}, errors.Join(
			fail(protocol.CodeConflict, "namespace %s was removed while its network was made; its network is removed too", ns.Name),
			e.networks.RemoveLink(ctx, ns.Name), e.insides.Release(ctx, ns.Name))
	}
	if err != nil {
		return protocol.Namespace{}, err
	}
	if err := e.dnsUp(ctx, ns, made); err != nil {
		return protocol.Namespace{}, &serviceNotStarted{err}
	}
	for _, kind := range []protocol.ServiceKind{protocol.ServiceGit, protocol.ServiceACME, protocol.ServiceS3, protocol.ServiceRegistry, protocol.ServiceOIDC} {
		if err := e.upWhenRecorded(ctx, ns, kind, made); err != nil {
			return protocol.Namespace{}, err
		}
	}
	return e.view(ctx, ns)
}

// networkUp makes what a namespace's network lacks, and says whether nothing of it was there: its network namespace, its
// bridge, its link to the workstation and its way to the internet. One that cannot be finished is ended again.
func (e *Engine) networkUp(ctx context.Context, ns namespaceRecord) (made bool, err error) {
	if made, err = e.insides.Hold(ctx, ns.Name); err != nil {
		return false, &networkNotMade{insideFailed(ns.Name, err)}
	}
	err = e.fillNetwork(ctx, ns, made)
	if err == nil || !made {
		return made, insideFailed(ns.Name, err)
	}
	ending, cancel := context.WithTimeout(context.WithoutCancel(ctx), killTimeout)
	defer cancel()
	if releaseErr := e.insides.Release(ending, ns.Name); releaseErr != nil {
		return true, errors.Join(insideFailed(ns.Name, err), releaseErr)
	}
	return true, &networkNotMade{insideFailed(ns.Name, err)}
}

// fillNetwork makes what a held network namespace lacks. A VM that ran on the network before this one has its power cut:
// its tap went with that network.
func (e *Engine) fillNetwork(ctx context.Context, ns namespaceRecord, made bool) error {
	if made {
		if err := e.cutServers(ctx, ns.Name); err != nil {
			return err
		}
	}
	if err := e.insides.SetBridge(ctx, ns.Name, ns.Gateways); err != nil {
		return err
	}
	link, err := e.linkUp(ctx, ns, 0, nil)
	if err != nil {
		return err
	}
	return e.insides.Connect(ctx, ns.Name, link)
}

// linkUp has the network daemon lead the workstation to the gateways inside a namespace's network, but those of the
// vSwitch on a VLAN, which are to be the ones given.
func (e *Engine) linkUp(ctx context.Context, ns namespaceRecord, vlan int, gateways []netip.Prefix) (protocol.Link, error) {
	links, err := e.insides.Links(ctx, ns.Name)
	if err != nil {
		return protocol.Link{}, err
	}
	gateways = slices.Clone(gateways)
	for _, link := range links {
		if link.Name == protocol.InsideBridge || link.Parent == protocol.InsideBridge && link.VLAN != vlan {
			gateways = append(gateways, link.Addresses...)
		}
	}
	in, err := e.insides.Enter(ctx, ns.Name)
	if err != nil {
		return protocol.Link{}, err
	}
	netns, err := os.Open(in.Net)
	if err != nil {
		return protocol.Link{}, err
	}
	defer netns.Close()
	return e.networks.MakeLink(ctx, ns.Name, netns, protocol.LinkSpec{Gateways: gateways, Resolver: dnsAddress(ns)})
}

// networkNotMade: a namespace's network was not made, and nothing of it is left.
type networkNotMade struct{ err error }

func (n *networkNotMade) Error() string { return n.err.Error() }
func (n *networkNotMade) Unwrap() error { return n.err }

// serviceNotStarted: a namespace's network was made, and its DNS service was not brought up.
type serviceNotStarted struct{ err error }

func (s *serviceNotStarted) Error() string { return s.err.Error() }
func (s *serviceNotStarted) Unwrap() error { return s.err }

func (e *Engine) recorded(ctx context.Context, name string) (namespaceRecord, error) {
	if err := checkName(name); err != nil {
		return namespaceRecord{}, err
	}
	ns, found, err := e.store.namespace(ctx, name)
	if err != nil {
		return namespaceRecord{}, err
	}
	if !found {
		return namespaceRecord{}, fail(protocol.CodeNotFound, "there is no namespace %s", name)
	}
	return ns, nil
}

// readyNamespace reads a namespace whose creation ended; next is what the person does once it has.
func (e *Engine) readyNamespace(ctx context.Context, name, next string) (namespaceRecord, error) {
	ns, err := e.recorded(ctx, name)
	if err != nil {
		return namespaceRecord{}, err
	}
	if ns.State != protocol.NamespaceCreated {
		return namespaceRecord{}, fail(protocol.CodeConflict, "namespace %s is still being created: run autark8s-dev namespace up %s, then %s",
			ns.Name, ns.Name, next)
	}
	return ns, nil
}

// ensureNetwork makes a namespace's network again unless all of it is there.
func (e *Engine) ensureNetwork(ctx context.Context, name string) error {
	ns, found, err := e.store.namespace(ctx, name)
	if err != nil {
		return err
	}
	if !found {
		return errNamespaceGone
	}
	live, err := e.live(ctx, name)
	if err != nil || live {
		return err
	}
	_, err = e.makeNetwork(ctx, ns)
	return err
}

// live says whether a namespace's network is there now: its network namespace is held, and linked to the workstation.
func (e *Engine) live(ctx context.Context, name string) (bool, error) {
	held, err := e.insides.Held(ctx, name)
	if err != nil || !held {
		return false, err
	}
	return e.kernel.Linked(name)
}

func (e *Engine) view(ctx context.Context, r namespaceRecord) (protocol.Namespace, error) {
	live, err := e.live(ctx, r.Name)
	return protocol.Namespace{Name: r.Name, Suffix: e.suffix(r.Name), Gateways: r.Gateways, State: r.State, NetworkExists: live}, err
}

// checkOverlaps refuses gateways whose range overlaps one a namespace or a vSwitch holds: the workstation routes them
// all.
func checkOverlaps(records []namespaceRecord, switches []vswitchRecord, gateways []netip.Prefix) error {
	overlap := func(held []netip.Prefix) (netip.Prefix, netip.Prefix, bool) {
		for _, h := range held {
			for _, gateway := range gateways {
				if h.Masked().Overlaps(gateway.Masked()) {
					return gateway.Masked(), h.Masked(), true
				}
			}
		}
		return netip.Prefix{}, netip.Prefix{}, false
	}
	for _, r := range records {
		if asked, held, ok := overlap(r.Gateways); ok {
			return fail(protocol.CodeConflict, "%s overlaps %s, which namespace %s holds", asked, held, r.Name)
		}
	}
	for _, v := range switches {
		if asked, held, ok := overlap(v.Spec.Gateways); ok {
			return fail(protocol.CodeConflict, "%s overlaps %s, which vSwitch %s of namespace %s holds", asked, held, v.ID, v.Spec.Namespace)
		}
	}
	return nil
}

func joinPrefixes(prefixes []netip.Prefix) string {
	texts := make([]string, len(prefixes))
	for i, p := range prefixes {
		texts[i] = p.String()
	}
	return strings.Join(texts, ", ")
}

func fail(code protocol.ErrorCode, format string, args ...any) *protocol.Error {
	return &protocol.Error{Code: code, Message: fmt.Sprintf(format, args...), Source: protocol.SourceEngine}
}
