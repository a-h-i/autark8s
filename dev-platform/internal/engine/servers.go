// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/internal/serve"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// ServerHost is what the engine runs servers with: their machines, images, files, firmware and limits.
type ServerHost struct {
	Machines Machines
	Images   Images
	// Dir holds a folder of files for each server.
	Dir string
	// Runtime holds each running server's QMP socket.
	Runtime  string
	Firmware []Firmware
	// StopLimit is how long a stop waits for the guest to shut down before it cuts the power.
	StopLimit time.Duration
	// MemoryMiB is the workstation's; a server may not ask for more.
	MemoryMiB int
}

// NewServerHost runs servers as transient units of the user's systemd session, with their files in a folder of the
// engine's state and their QMP sockets in a folder of the user's runtime.
func NewServerHost(state, sockets string) (ServerHost, error) {
	memory, err := memTotalMiB()
	if err != nil {
		return ServerHost{}, err
	}
	return ServerHost{
		Machines:  Systemd{},
		Images:    QemuImg{},
		Dir:       filepath.Join(state, "servers"),
		Runtime:   sockets,
		Firmware:  DefaultFirmware,
		StopLimit: protocol.StopLimit,
		MemoryMiB: memory,
	}, nil
}

var (
	serverID   = regexp.MustCompile(`^srv-[0-9a-f]{4}$`)
	serverName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)
	sshKey     = regexp.MustCompile(`^(ssh-[a-z0-9-]+|ecdsa-sha2-[a-z0-9-]+|sk-[a-z0-9@.-]+) [A-Za-z0-9+/]+={0,2}( [ -~]*)?$`)
)

func gib(n int) int64 { return int64(n) << 30 }
func driveSerial(id string, position int) string {
	return fmt.Sprintf("%s-%d", strings.ToUpper(id), position)
}

// checkOrder holds what an order chooses beside its hardware to what the engine runs, without reading the record or the image.
func checkOrder(spec *protocol.ServerOrder) error {
	invalid := func(format string, args ...any) error { return fail(protocol.CodeInvalid, format, args...) }
	if err := checkName(spec.Namespace); err != nil {
		return err
	}
	if spec.Name != "" && (len(spec.Name) > protocol.MaxServerName || !serverName.MatchString(spec.Name)) {
		return invalid("%q is not a server's name: 1 to %d lower-case letters, digits and hyphens, not starting or ending with a hyphen",
			spec.Name, protocol.MaxServerName)
	}
	if !filepath.IsAbs(spec.Image) {
		return invalid("the image %q is not an absolute path", spec.Image)
	}
	if !spec.Address.IsValid() && spec.Name == "" {
		return invalid("give --name when the server has no --address")
	}
	if spec.Address.IsValid() && !spec.Address.Is4() {
		return invalid("a server's address is an IPv4 address")
	}
	if spec.Resolver.IsValid() && !spec.Resolver.Is4() {
		return invalid("a resolver is an IPv4 address")
	}
	if len(spec.SSHKeys) == 0 || len(spec.SSHKeys) > protocol.MaxSSHKeys {
		return invalid("a server has 1 to %d SSH keys for root", protocol.MaxSSHKeys)
	}
	for i, key := range spec.SSHKeys {
		spec.SSHKeys[i] = strings.TrimSpace(key)
		if len(spec.SSHKeys[i]) > 8<<10 || !sshKey.MatchString(spec.SSHKeys[i]) {
			return invalid("SSH key %d is not one public key in OpenSSH's format, such as ssh-ed25519 AAAA... comment", i)
		}
	}
	return nil
}

// CreateServer records a server, makes its files, and starts it. A server whose request names no resolver is given its
// namespace's first gateway, where the namespace's DNS service answers. The same request again, for a server its namespace
// holds by name or, without a name, by address, answers that server: it finishes a creation that was cut off, and
// starts the server when it does not run.
func (e *Engine) CreateServer(ctx context.Context, spec protocol.ServerSpec) (protocol.Server, error) {
	order := spec.ServerOrder
	order.SSHKeys = slices.Clone(order.SSHKeys)
	if err := checkOrder(&order); err != nil {
		return protocol.Server{}, err
	}
	hardware, err := readDescription(spec.Description)
	if err != nil {
		return protocol.Server{}, err
	}
	if hardware.MemoryMiB > e.memoryMiB {
		return protocol.Server{}, fail(protocol.CodeRefused, "%d GiB of memory is more than this workstation has (%d MiB)", hardware.MemoryMiB>>10, e.memoryMiB)
	}
	if err := e.refuseUnmakeable(ctx, hardware.Drives, func(why string) error {
		return fail(protocol.CodeUnsupported, "%s: order one of those", why)
	}); err != nil {
		return protocol.Server{}, err
	}
	if err := e.pullImage(ctx, DNSImage); err != nil {
		return protocol.Server{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	r, held, found, err := e.heldServer(ctx, order, hardware)
	if err != nil {
		return protocol.Server{}, err
	}
	if !found {
		imageErr := e.unlocked(func() error { return e.firstRead(ctx, order.Image, hardware.Drives[0].CapacityGiB) })
		if err := ctx.Err(); err != nil {
			return protocol.Server{}, requestEnded(order.Image, err)
		}
		if r, held, found, err = e.heldServer(ctx, order, hardware); err != nil {
			return protocol.Server{}, err
		}
		if !found && imageErr != nil {
			return protocol.Server{}, imageErr
		}
	}
	if !found {
		err = e.store.inTx(ctx, func(tx storeTx) error {
			all, err := tx.servers(ctx, "")
			if err != nil {
				return err
			}
			if !order.Resolver.IsValid() || !order.Address.IsValid() {
				ns, found, err := tx.namespace(ctx, order.Namespace)
				if err != nil || !found {
					return errors.Join(err, errNamespaceGone)
				}
				if !order.Resolver.IsValid() {
					order.Resolver = ns.Gateways[0].Addr()
				}
				if !order.Address.IsValid() {
					order.Address, err = freeServerAddress(ns, held)
					if err != nil {
						return err
					}
				}
			}
			if r, err = newServer(order, hardware, held, all, e.copying); err != nil {
				return err
			}
			return tx.insertServer(ctx, r)
		})
		if err != nil {
			return protocol.Server{}, err
		}
	}
	if r, err = e.withDrive(ctx, r); err != nil {
		return protocol.Server{}, err
	}
	if err := e.prepare(ctx, &r); err != nil {
		return protocol.Server{}, err
	}
	if err := e.start(ctx, r); err != nil {
		return protocol.Server{}, err
	}
	return e.serverView(ctx, r)
}

// refuseUnmakeable returns refuse's error for the first of the drives the workstation's QEMU cannot make, given which
// drive it is and what QEMU makes; nil when it makes them all.
func (e *Engine) refuseUnmakeable(ctx context.Context, drives []protocol.Drive, refuse func(why string) error) error {
	types, err := e.vms.machines.DriveTypes(ctx)
	if err != nil {
		return err
	}
	for i, d := range drives {
		if !slices.Contains(types, d.Type) {
			made := make([]string, len(types))
			for j, t := range types {
				made[j] = string(t)
			}
			return refuse(fmt.Sprintf("drive %d is of the type %s, which this workstation's QEMU cannot make (it makes %s)", i, d.Type, cmp.Or(strings.Join(made, ", "), "none")))
		}
	}
	return nil
}

// heldServer finds the server a request names, held as it asks, and otherwise refuses a request no new server can meet,
// with the servers of its namespace.
func (e *Engine) heldServer(ctx context.Context, order protocol.ServerOrder, hardware protocol.Hardware) (serverRecord, []serverRecord, bool, error) {
	ns, err := e.readyNamespace(ctx, order.Namespace, "create the server")
	if err != nil {
		return serverRecord{}, nil, false, err
	}
	held, err := e.store.servers(ctx, order.Namespace)
	if err != nil {
		return serverRecord{}, nil, false, err
	}
	same := func(h serverRecord) bool {
		if order.Name != "" {
			return h.Order.Name == order.Name
		}
		return h.Order.Address == order.Address
	}
	i := slices.IndexFunc(held, same)
	switch {
	case i >= 0 && sameServer(order, hardware, held[i]):
		return held[i], held, true, nil
	case i >= 0 && order.Name != "":
		return serverRecord{}, nil, false, fail(protocol.CodeConflict, "namespace %s holds a server %s (%s) made with another request: remove it first to make it again",
			order.Namespace, order.Name, held[i].ID)
	}
	if !order.Address.IsValid() {
		return serverRecord{}, held, false, nil
	}
	return serverRecord{}, held, false, checkAddress(ns, held, order.Address)
}

// firstRead reads the image a new server names, without the lock, to refuse a bad one early; only the check of the
// engine's private copy guards the drive.
func (e *Engine) firstRead(ctx context.Context, path string, capacityGiB int) error {
	image, err := e.images.Inspect(ctx, path)
	if err != nil {
		return err
	}
	return holdImage(path, image, capacityGiB)
}

// prepare refuses a server being removed, and finishes one whose creation was cut off.
func (e *Engine) prepare(ctx context.Context, r *serverRecord) error {
	switch r.State {
	case protocol.ServerRemoving:
		return fail(protocol.CodeConflict, "server %s is being removed: remove it again to finish", r.ID)
	case protocol.ServerCreating:
		return e.finish(ctx, r)
	}
	return nil
}

// withDrive copies the image onto a server's first drive when its creation still lacks it, releasing the lock during
// the copy; called with e.mu held, it returns with e.mu held and the record read again.
func (e *Engine) withDrive(ctx context.Context, r serverRecord) (serverRecord, error) {
	claimed, err := e.claimCopy(r)
	if err != nil || !claimed {
		return r, err
	}
	defer delete(e.copying, r.ID)
	copyErr := e.unlocked(func() error { return e.copyDrive(ctx, r.ID, r.Order.Image, r.Hardware.Drives[0].CapacityGiB) })
	return e.afterCopy(ctx, r.ID, copyErr)
}

// unlocked runs f without e.mu, which it is called with and returns with, even when f panics.
func (e *Engine) unlocked(f func() error) error {
	e.mu.Unlock()
	defer e.mu.Lock()
	return f()
}

// claimCopy claims the copy of the image onto a server's first drive for this request, when its creation still lacks
// that drive, and refuses a server whose copy another request holds.
func (e *Engine) claimCopy(r serverRecord) (bool, error) {
	if r.State != protocol.ServerCreating {
		return false, nil
	}
	if _, err := os.Stat(e.files.drive(r.ID, 0)); err == nil || !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if e.copying[r.ID] {
		return false, fail(protocol.CodeConflict, "server %s is still copying its image for another request: it is listed as creating until then", r.ID)
	}
	e.copying[r.ID] = true
	return true, nil
}

// afterCopy reads a server's record again after its copy, answering the copy's error when it is still
// recorded. A server removed meanwhile loses the folder its copy may have made again. It runs on when the request's
// time has ended or its caller has gone.
func (e *Engine) afterCopy(ctx context.Context, id string, copyErr error) (serverRecord, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), afterCopyTimeout)
	defer cancel()
	r, found, err := e.store.server(ctx, id)
	switch {
	case err != nil:
		return serverRecord{}, err
	case !found:
		if err := os.RemoveAll(e.files.folder(id)); err != nil {
			log.Printf("server %s: the folder its image was copied into after its removal could not be removed: %v", id, err)
		}
		return serverRecord{}, fail(protocol.CodeConflict, "server %s was removed while its image was copied", id)
	case copyErr != nil:
		return serverRecord{}, copyErr
	}
	return r, nil
}

// afterCopyTimeout bounds reading a server's record after its copy, apart from the request's own time.
const afterCopyTimeout = 30 * time.Second

// copyDrive writes a server's first drive from the image a user named, grown to the drive's capacity.
func (e *Engine) copyDrive(ctx context.Context, id, image string, capacityGiB int) error {
	if err := os.MkdirAll(e.files.folder(id), 0o700); err != nil {
		return err
	}
	return whole(e.files.drive(id, 0), func(part string) error {
		if err := e.intakeImage(ctx, image, part, capacityGiB); err != nil {
			return err
		}
		return os.Truncate(part, gib(capacityGiB))
	})
}

// sameServer says whether an order asks for what a server was made with; a resolver it leaves out is the one the server has.
func sameServer(order protocol.ServerOrder, hardware protocol.Hardware, made serverRecord) bool {
	if !order.Address.IsValid() {
		order.Address = made.Order.Address
	}
	if !order.Resolver.IsValid() {
		order.Resolver = made.Order.Resolver
	}
	return order.Namespace == made.Order.Namespace && order.Name == made.Order.Name && order.Image == made.Order.Image &&
		order.Address == made.Order.Address && order.Resolver == made.Order.Resolver && slices.Equal(order.SSHKeys, made.Order.SSHKeys) &&
		hardware.CPU == made.Hardware.CPU && hardware.MemoryMiB == made.Hardware.MemoryMiB &&
		slices.EqualFunc(hardware.Drives, made.Hardware.Drives, func(asked, has protocol.Drive) bool {
			return asked.Type == has.Type && asked.CapacityGiB == has.CapacityGiB
		})
}

// freeServerAddress searches in gateway order, including reservations for servers still being created or removed.
func freeServerAddress(ns namespaceRecord, held []serverRecord) (netip.Addr, error) {
	for _, gateway := range ns.Gateways {
		for addr := gateway.Masked().Addr(); gateway.Contains(addr); addr = addr.Next() {
			if checkAddress(ns, held, addr) == nil {
				return addr, nil
			}
		}
	}
	return netip.Addr{}, fail(protocol.CodeConflict, "namespace %s has no free server address", ns.Name)
}

// checkAddress holds a server's address to a range of its namespace, apart from the range's gateway, its network and
// broadcast addresses, and every other server's.
func checkAddress(ns namespaceRecord, held []serverRecord, address netip.Addr) error {
	gateway, ok := gatewayOf(ns.Gateways, address)
	if !ok {
		return fail(protocol.CodeRefused, "%s is in none of namespace %s's ranges: %s", address, ns.Name, joinPrefixes(maskedAll(ns.Gateways)))
	}
	network := gateway.Masked().Addr()
	if address == gateway.Addr() || (gateway.Bits() < 31 && (address == network || address == lastAddress(gateway.Masked()))) {
		return fail(protocol.CodeRefused, "%s is the gateway, network or broadcast address of %s", address, gateway.Masked())
	}
	if i := slices.IndexFunc(held, func(h serverRecord) bool { return h.Order.Address == address }); i >= 0 {
		return fail(protocol.CodeConflict, "%s is taken by server %s in namespace %s", address, held[i].ID, ns.Name)
	}
	return nil
}

func gatewayOf(gateways []netip.Prefix, address netip.Addr) (netip.Prefix, bool) {
	for _, gateway := range gateways {
		if gateway.Masked().Contains(address) {
			return gateway, true
		}
	}
	return netip.Prefix{}, false
}

func maskedAll(prefixes []netip.Prefix) []netip.Prefix {
	out := make([]netip.Prefix, len(prefixes))
	for i, p := range prefixes {
		out[i] = p.Masked()
	}
	return out
}

func lastAddress(prefix netip.Prefix) netip.Addr {
	b := prefix.Addr().As4()
	for i := prefix.Bits(); i < 32; i++ {
		b[i/8] |= 1 << (7 - i%8)
	}
	return netip.AddrFrom4(b)
}

// newServer gives an order its ID, apart from every recorded server's and every one being copied, its uplink's host
// number, a MAC address no server of its namespace has, and a serial for each drive.
func newServer(order protocol.ServerOrder, hardware protocol.Hardware, held, all []serverRecord, copying map[string]bool) (serverRecord, error) {
	r := serverRecord{Order: order, Hardware: hardware, State: protocol.ServerCreating, Host: -1}
	for host := 0; host <= protocol.MaxHostID && r.Host < 0; host++ {
		if !slices.ContainsFunc(held, func(h serverRecord) bool { return h.Host == host }) {
			r.Host = host
		}
	}
	if r.Host < 0 {
		return serverRecord{}, fail(protocol.CodeConflict, "namespace %s holds %d servers, as many as one network takes", order.Namespace, protocol.MaxHostID+1)
	}
	for r.ID == "" || copying[r.ID] || slices.ContainsFunc(all, func(h serverRecord) bool { return h.ID == r.ID }) {
		r.ID = drawServerID()
	}
	for r.Hardware.MAC == "" || slices.ContainsFunc(held, func(h serverRecord) bool { return h.Hardware.MAC == r.Hardware.MAC }) {
		r.Hardware.MAC = drawMAC()
	}
	r.Hardware.Drives = slices.Clone(hardware.Drives)
	for i := range r.Hardware.Drives {
		r.Hardware.Drives[i].Serial = driveSerial(r.ID, i)
	}
	return r, nil
}

// drawMAC draws a locally administered MAC address at random.
var drawMAC = func() string { return "02:" + strings.Join(splitHex(randomHex(5)), ":") }

// drawServerID draws a server's ID at random.
var drawServerID = func() string { return "srv-" + randomHex(2) }

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func splitHex(text string) []string {
	var out []string
	for i := 0; i < len(text); i += 2 {
		out = append(out, text[i:i+2])
	}
	return out
}

// finish makes what a server still lacks after its first drive: its other drives, its firmware variables and its seed
// drive. Each file is written beside its name and moved there once whole, so a cut-off finish is taken up by the next.
func (e *Engine) finish(ctx context.Context, r *serverRecord) error {
	dir := e.files.folder(r.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for i, d := range r.Hardware.Drives[1:] {
		i++
		path := e.files.drive(r.ID, i)
		_, err := os.Stat(path)
		switch {
		case err == nil:
			continue
		case !errors.Is(err, os.ErrNotExist):
			return err
		}
		err = whole(path, func(part string) error {
			file, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE, 0o600)
			if err != nil {
				return err
			}
			return errors.Join(file.Truncate(gib(d.CapacityGiB)), file.Close())
		})
		if err != nil {
			return err
		}
	}
	if _, err := os.Stat(e.files.vars(r.ID)); errors.Is(err, os.ErrNotExist) {
		firmware, err := firmwareFor(e.firmware, -1)
		if err != nil {
			return err
		}
		if err := whole(e.files.vars(r.ID), func(part string) error { return copyFile(firmware.Vars, part) }); err != nil {
			return err
		}
	}
	ns, _, err := e.store.namespace(ctx, r.Order.Namespace)
	if err != nil {
		return err
	}
	gateway, _ := gatewayOf(ns.Gateways, r.Order.Address)
	hostname := r.Order.Name
	if hostname == "" {
		hostname = r.ID
	}
	seed := seedImage(seedFiles(seedConfig{
		InstanceID: r.ID,
		Hostname:   hostname,
		MAC:        r.Hardware.MAC,
		Address:    netip.PrefixFrom(r.Order.Address, gateway.Bits()),
		Gateway:    gateway.Addr(),
		Resolver:   r.Order.Resolver,
		Keys:       r.Order.SSHKeys,
	}))
	if err := whole(e.files.seed(r.ID), func(part string) error { return os.WriteFile(part, seed, 0o400) }); err != nil {
		return err
	}
	r.State = protocol.ServerCreated
	return e.store.inTx(ctx, func(tx storeTx) error { return tx.setServerState(ctx, r.ID, r.State) })
}

// start makes the server's namespace's network and its uplink when missing, starts its namespace's DNS service when it
// does not run, puts the uplink on the vSwitches the server is attached to, and starts its VM when it does not run.
func (e *Engine) start(ctx context.Context, r serverRecord) error {
	name := r.Order.Namespace
	if err := e.ensureNetwork(ctx, name); err != nil {
		return err
	}
	states, err := e.vms.States(ctx, []string{r.ID})
	if err != nil {
		return err
	}
	if s := states[r.ID]; s == protocol.VMRunning || s == protocol.VMStarting {
		return nil
	}
	if err := e.ensureService(ctx, name); err != nil {
		return err
	}
	if err := e.insides.SetUplink(ctx, name, r.Host); err != nil {
		return insideFailed(name, err)
	}
	if err := e.reattach(ctx, r); err != nil {
		return err
	}
	in, err := e.insides.Enter(ctx, name)
	if err != nil {
		return err
	}
	return e.vms.Start(ctx, r.ID, r.Hardware, protocol.TapName(r.Host), in)
}

// cutServers cuts the power of a namespace's servers that run.
func (e *Engine) cutServers(ctx context.Context, name string) error {
	records, err := e.store.servers(ctx, name)
	if err != nil {
		return err
	}
	ids := make([]string, len(records))
	for i, r := range records {
		ids[i] = r.ID
	}
	return e.vms.Cut(ctx, ids)
}

// removeServers marks servers as being removed, cuts their power, then removes each one's uplink, files and
// record, in that order. Removing an uplink detaches it from every vSwitch, and removing a record removes its attachments.
func (e *Engine) removeServers(ctx context.Context, records []serverRecord) error {
	if len(records) == 0 {
		return nil
	}
	err := e.store.inTx(ctx, func(tx storeTx) error {
		for _, r := range records {
			if err := tx.setServerState(ctx, r.ID, protocol.ServerRemoving); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	ids := make([]string, len(records))
	for i, r := range records {
		ids[i] = r.ID
	}
	if err := e.vms.Cut(ctx, ids); err != nil {
		return err
	}
	for _, r := range records {
		held, err := e.insides.Held(ctx, r.Order.Namespace)
		if err != nil {
			return err
		}
		if held {
			if err := e.insides.RemoveUplink(ctx, r.Order.Namespace, r.Host); err != nil {
				return insideFailed(r.Order.Namespace, err)
			}
		}
		if err := e.files.remove(r.ID); err != nil {
			return err
		}
		if err := e.store.inTx(ctx, func(tx storeTx) error { return tx.removeServer(ctx, r.ID) }); err != nil {
			return err
		}
	}
	return nil
}

// Servers lists every server, or one namespace's, with its VM's state now.
func (e *Engine) Servers(ctx context.Context, namespace string) ([]protocol.Server, error) {
	if namespace != "" {
		if _, err := e.recorded(ctx, namespace); err != nil {
			return nil, err
		}
	}
	records, err := e.store.servers(ctx, namespace)
	if err != nil {
		return nil, err
	}
	return e.serverViews(ctx, records)
}

// Server reads one server, with its VM's state now.
func (e *Engine) Server(ctx context.Context, id string) (protocol.Server, error) {
	r, err := e.recordedServer(ctx, id)
	if err != nil {
		return protocol.Server{}, err
	}
	return e.serverView(ctx, r)
}

// StartServer starts a server's VM, finishing its creation first when that was cut off. A server that runs is
// answered as it is.
func (e *Engine) StartServer(ctx context.Context, id string) (protocol.Server, error) {
	if err := e.pullImage(ctx, DNSImage); err != nil {
		return protocol.Server{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	r, err := e.recordedServer(ctx, id)
	if err != nil {
		return protocol.Server{}, err
	}
	if err := e.refuseUnmakeable(ctx, r.Hardware.Drives, func(why string) error {
		return fail(protocol.CodeUnsupported, "server %s cannot start: %s", r.ID, why)
	}); err != nil {
		return protocol.Server{}, err
	}
	if r, err = e.withDrive(ctx, r); err != nil {
		return protocol.Server{}, err
	}
	if err := e.prepare(ctx, &r); err != nil {
		return protocol.Server{}, err
	}
	if err := e.start(ctx, r); err != nil {
		return protocol.Server{}, err
	}
	return e.serverView(ctx, r)
}

// StopServer asks a server's guest to shut down and cuts its power after the stop limit. A stopped server is
// answered as it is.
func (e *Engine) StopServer(ctx context.Context, id string) (protocol.Server, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r, err := e.recordedServer(ctx, id)
	if err != nil {
		return protocol.Server{}, err
	}
	if err := e.vms.Stop(ctx, r.ID); err != nil {
		return protocol.Server{}, err
	}
	return e.serverView(ctx, r)
}

// ResetServer resets a running server's VM without asking its guest, as a provider's hardware reset does: in place
// through its QMP socket, or when that fails, by cutting its power and starting it again. A server that does not run
// is refused.
func (e *Engine) ResetServer(ctx context.Context, id string) (protocol.Server, error) {
	if err := e.pullImage(ctx, DNSImage); err != nil {
		return protocol.Server{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	r, err := e.recordedServer(ctx, id)
	if err != nil {
		return protocol.Server{}, err
	}
	switch r.State {
	case protocol.ServerCreating:
		return protocol.Server{}, fail(protocol.CodeConflict, "server %s is still being created: run autark8s-dev server start %s to finish it", r.ID, r.ID)
	case protocol.ServerRemoving:
		return protocol.Server{}, fail(protocol.CodeConflict, "server %s is being removed: remove it again to finish", r.ID)
	}
	states, err := e.vms.States(ctx, []string{r.ID})
	if err != nil {
		return protocol.Server{}, err
	}
	switch s := states[r.ID]; s {
	case protocol.VMRunning, protocol.VMStarting:
	case protocol.VMStopping:
		return protocol.Server{}, fail(protocol.CodeConflict, "server %s is stopping, so there is nothing to reset: once it has stopped, start it with autark8s-dev server start %s", r.ID, r.ID)
	default:
		return protocol.Server{}, fail(protocol.CodeConflict, "server %s is %s, so there is nothing to reset: start it with autark8s-dev server start %s", r.ID, s, r.ID)
	}
	if err := e.vms.Reset(ctx, r.ID, func(ctx context.Context) error { return e.start(ctx, r) }); err != nil {
		return protocol.Server{}, err
	}
	return e.serverView(ctx, r)
}

// RemoveServer stops a server and removes its unit, uplink, files and record. A server not recorded is already
// removed.
func (e *Engine) RemoveServer(ctx context.Context, id string) error {
	if err := checkServerID(id); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	r, found, err := e.store.server(ctx, id)
	if err != nil || !found {
		if err == nil {
			serve.NothingRemoved(ctx)
		}
		return err
	}
	return e.removeServers(ctx, []serverRecord{r})
}

func checkServerID(id string) error {
	if !serverID.MatchString(id) {
		return fail(protocol.CodeInvalid, "%q is not a server's ID, such as srv-7f3a", id)
	}
	return nil
}

func (e *Engine) recordedServer(ctx context.Context, id string) (serverRecord, error) {
	if err := checkServerID(id); err != nil {
		return serverRecord{}, err
	}
	r, found, err := e.store.server(ctx, id)
	if err != nil {
		return serverRecord{}, err
	}
	if !found {
		return serverRecord{}, fail(protocol.CodeNotFound, "there is no server %s", id)
	}
	return r, nil
}

func (e *Engine) serverView(ctx context.Context, r serverRecord) (protocol.Server, error) {
	views, err := e.serverViews(ctx, []serverRecord{r})
	if err != nil {
		return protocol.Server{}, err
	}
	return views[0], nil
}

// serverViews are servers as the protocol shows them, with their VMs' states from systemd in one request.
func (e *Engine) serverViews(ctx context.Context, records []serverRecord) ([]protocol.Server, error) {
	ids := make([]string, len(records))
	for i, r := range records {
		ids[i] = r.ID
	}
	states, err := e.vms.States(ctx, ids)
	if err != nil {
		return nil, err
	}
	namespaces, err := e.store.namespaces(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]protocol.Server, 0, len(records))
	for _, r := range records {
		s := protocol.Server{
			ID:          r.ID,
			ServerOrder: r.Order,
			Hardware:    r.Hardware,
			State:       r.State,
			VM:          states[r.ID],
			Unit:        unit(r.ID),
			Files:       e.files.folder(r.ID),
			Uplink:      protocol.TapName(r.Host),
		}
		if i := slices.IndexFunc(namespaces, func(ns namespaceRecord) bool { return ns.Name == r.Order.Namespace }); i >= 0 {
			s.Gateway, _ = gatewayOf(namespaces[i].Gateways, r.Order.Address)
		}
		if s.VM == "" {
			s.VM = protocol.VMStopped
		}
		if s.VSwitches, err = e.store.attachedTo(ctx, r.ID); err != nil {
			return nil, err
		}
		if s.VSwitches == nil {
			s.VSwitches = []string{}
		}
		out = append(out, s)
	}
	return out, nil
}
