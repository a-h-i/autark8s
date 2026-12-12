// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

var vswitchID = regexp.MustCompile(`^vsw-[0-9a-f]{4}$`)

// vlanName is the name the network daemon gives a vSwitch's VLAN interface.
func vlanName(network, vlan int) string { return fmt.Sprintf("a8s%d.%d", network, vlan) }

// checkVSwitchSpec holds a vSwitch's request to what the network daemon takes, without reading the record.
func checkVSwitchSpec(spec protocol.ProviderVSwitchSpec) error {
	if err := checkName(spec.Namespace); err != nil {
		return err
	}
	if spec.Name != "" && (len(spec.Name) > protocol.MaxVSwitchName || !serverName.MatchString(spec.Name)) {
		return fail(protocol.CodeInvalid, "%q is not a vSwitch's name: 1 to %d lower-case letters, digits and hyphens, not starting or ending with a hyphen",
			spec.Name, protocol.MaxVSwitchName)
	}
	if spec.VLAN < protocol.MinVLAN || spec.VLAN > protocol.MaxVLAN {
		return fail(protocol.CodeRefused, "a vSwitch's VLAN ID is %d to %d", protocol.MinVLAN, protocol.MaxVLAN)
	}
	return checkGateways(spec.Gateways)
}

// CreateVSwitch records a vSwitch and has the network daemon make it. The same request again, for the VLAN ID its
// namespace holds, answers that vSwitch and finishes a creation that was cut off.
func (e *Engine) CreateVSwitch(ctx context.Context, spec protocol.ProviderVSwitchSpec) (protocol.ProviderVSwitch, error) {
	spec.Gateways = slices.Clone(spec.Gateways)
	if err := checkVSwitchSpec(spec); err != nil {
		return protocol.ProviderVSwitch{}, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	ns, found, err := one(ctx, e.store.db, spec.Namespace)
	if err != nil {
		return protocol.ProviderVSwitch{}, err
	}
	if !found {
		return protocol.ProviderVSwitch{}, fail(protocol.CodeNotFound, "there is no namespace %s", spec.Namespace)
	}
	if ns.State != protocol.NamespaceCreated {
		return protocol.ProviderVSwitch{}, fail(protocol.CodeConflict, "namespace %s is still being created: run autark8s-dev namespace up %s, then create the vSwitch",
			ns.Name, ns.Name)
	}
	var r vswitchRecord
	err = e.store.inTx(ctx, func(tx *sql.Tx) error {
		every, err := vswitches(ctx, tx, "")
		if err != nil {
			return err
		}
		held := slices.DeleteFunc(slices.Clone(every), func(v vswitchRecord) bool { return v.Spec.Namespace != spec.Namespace })
		if i := slices.IndexFunc(held, func(v vswitchRecord) bool { return v.Spec.VLAN == spec.VLAN }); i >= 0 {
			if !sameVSwitch(spec, held[i].Spec) {
				return fail(protocol.CodeConflict, "namespace %s holds vSwitch %s on VLAN %d, made with another request: remove it first to make it again",
					spec.Namespace, held[i].ID, spec.VLAN)
			}
			r = held[i]
			return nil
		}
		if i := slices.IndexFunc(held, func(v vswitchRecord) bool { return spec.Name != "" && v.Spec.Name == spec.Name }); i >= 0 {
			return fail(protocol.CodeConflict, "namespace %s holds a vSwitch %s (%s) on VLAN %d", spec.Namespace, spec.Name, held[i].ID, held[i].Spec.VLAN)
		}
		records, err := all(ctx, tx)
		if err != nil {
			return err
		}
		if err := checkOverlaps(records, every, spec.Gateways); err != nil {
			return err
		}
		r = vswitchRecord{Spec: spec, State: protocol.VSwitchCreating}
		for r.ID == "" || slices.ContainsFunc(every, func(v vswitchRecord) bool { return v.ID == r.ID }) {
			r.ID = "vsw-" + randomHex(2)
		}
		return insertVSwitch(ctx, tx, r)
	})
	if err != nil {
		return protocol.ProviderVSwitch{}, err
	}
	if r.State == protocol.VSwitchRemoving {
		return protocol.ProviderVSwitch{}, fail(protocol.CodeConflict, "vSwitch %s is being removed: remove it again to finish", r.ID)
	}
	if err := e.makeVSwitch(ctx, ns, &r); err != nil {
		return protocol.ProviderVSwitch{}, err
	}
	return e.vswitchView(ctx, r)
}

// sameVSwitch says whether a request asks for what a vSwitch was made with, its gateways in any order.
func sameVSwitch(asked, made protocol.ProviderVSwitchSpec) bool {
	return asked.Namespace == made.Namespace && asked.Name == made.Name && asked.VLAN == made.VLAN &&
		len(asked.Gateways) == len(made.Gateways) &&
		!slices.ContainsFunc(asked.Gateways, func(p netip.Prefix) bool { return !slices.Contains(made.Gateways, p) })
}

// makeVSwitch has the network daemon make a vSwitch, making its namespace's network first when it is missing, and
// records it as created. A vSwitch never created is forgotten when the daemon refused it and its interface does not
// exist.
func (e *Engine) makeVSwitch(ctx context.Context, ns record, r *vswitchRecord) error {
	bridge, err := e.kernel.Bridge(ns.Network)
	if err != nil {
		return err
	}
	if bridge != BridgeMine {
		made, err := e.makeNetwork(ctx, ns)
		if err != nil {
			return err
		}
		ns.Network = made.Network
	}
	_, err = e.networks.CreateVSwitch(ctx, ns.Network, r.Spec.VLAN, protocol.VSwitchSpec{Gateways: r.Spec.Gateways})
	if err != nil {
		exists, linkErr := e.kernel.Link(vlanName(ns.Network, r.Spec.VLAN))
		if linkErr != nil {
			return errors.Join(fromNetworkDaemon(err), linkErr)
		}
		if r.State == protocol.VSwitchCreating && !exists && madeNothing(err) {
			if forgetErr := e.store.inTx(ctx, func(tx *sql.Tx) error { return removeVSwitch(ctx, tx, r.ID) }); forgetErr != nil {
				return errors.Join(fromNetworkDaemon(err), forgetErr)
			}
		}
		return fromNetworkDaemon(err)
	}
	if r.State == protocol.VSwitchCreating {
		r.State = protocol.VSwitchCreated
		return e.store.inTx(ctx, func(tx *sql.Tx) error { return setVSwitchState(ctx, tx, r.ID, r.State) })
	}
	return nil
}

// makeVSwitches has the network daemon make each of a namespace's created vSwitches again, as after its network was
// made again. It tries every one, and names each it did not make.
func (e *Engine) makeVSwitches(ctx context.Context, ns record) error {
	held, err := vswitches(ctx, e.store.db, ns.Name)
	if err != nil {
		return err
	}
	var first *protocol.Error
	var messages []string
	for _, v := range held {
		if v.State != protocol.VSwitchCreated {
			continue
		}
		err := e.makeAgain(ctx, ns.Network, v, fmt.Sprintf(
			"Remove it with autark8s-dev vswitch rm %s, or run autark8s-dev namespace up %s again once the network daemon makes it", v.ID, ns.Name))
		var failure *protocol.Error
		if err == nil {
			continue
		}
		if !errors.As(err, &failure) {
			return err
		}
		if first == nil {
			first = failure
		}
		messages = append(messages, failure.Message)
	}
	if first != nil {
		first.Message = strings.Join(messages, "; ")
		return first
	}
	return nil
}

// makeAgain has the network daemon make a created vSwitch on a network, which it does again safely when the vSwitch
// is there. A failure names the vSwitch and says what to do.
func (e *Engine) makeAgain(ctx context.Context, network int, v vswitchRecord, todo string) error {
	_, err := e.networks.CreateVSwitch(ctx, network, v.Spec.VLAN, protocol.VSwitchSpec{Gateways: v.Spec.Gateways})
	return aboutVSwitch(err, v, "was not made again", todo)
}

// aboutVSwitch names the vSwitch in the network daemon's failure, and says what to do.
func aboutVSwitch(err error, v vswitchRecord, what, todo string) error {
	err = fromNetworkDaemon(err)
	var failure *protocol.Error
	if !errors.As(err, &failure) {
		return err
	}
	label := v.ID
	if v.Spec.Name != "" {
		label += " (" + v.Spec.Name + ")"
	}
	failure.Message = fmt.Sprintf("vSwitch %s on VLAN %d of namespace %s %s: %s. %s", label, v.Spec.VLAN, v.Spec.Namespace, what, failure.Message, todo)
	return failure
}

// RemoveVSwitch detaches a vSwitch's servers and removes it, then its record. A vSwitch not recorded is already removed.
func (e *Engine) RemoveVSwitch(ctx context.Context, id string) error {
	if err := checkVSwitchID(id); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	v, found, err := vswitch(ctx, e.store.db, id)
	if err != nil || !found {
		return err
	}
	return e.removeVSwitch(ctx, v)
}

// removeVSwitch marks a vSwitch as being removed, has the network daemon remove it with every server's attachment to
// it, then removes its record with its attachments.
func (e *Engine) removeVSwitch(ctx context.Context, v vswitchRecord) error {
	if err := e.store.inTx(ctx, func(tx *sql.Tx) error { return setVSwitchState(ctx, tx, v.ID, protocol.VSwitchRemoving) }); err != nil {
		return err
	}
	ns, _, err := one(ctx, e.store.db, v.Spec.Namespace)
	if err != nil {
		return err
	}
	bridge, err := e.kernel.Bridge(ns.Network)
	if err != nil {
		return err
	}
	if bridge == BridgeMine {
		if err := e.networks.RemoveVSwitch(ctx, ns.Network, v.Spec.VLAN); err != nil {
			var failure *protocol.Error
			errors.As(fromNetworkDaemon(err), &failure)
			failure.Message += fmt.Sprintf(". vSwitch %s is kept: remove it again once the network daemon answers", v.ID)
			return failure
		}
	}
	return e.store.inTx(ctx, func(tx *sql.Tx) error { return removeVSwitch(ctx, tx, v.ID) })
}

// Attach attaches a server to a vSwitch of its namespace: the record first, then the server's uplink when it exists.
// An uplink made later, as by a start, is attached as it is made.
func (e *Engine) Attach(ctx context.Context, vswitchID, serverID string) (protocol.ProviderVSwitch, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	v, s, err := e.pair(ctx, vswitchID, serverID)
	if err != nil {
		return protocol.ProviderVSwitch{}, err
	}
	switch {
	case v.State == protocol.VSwitchCreating:
		return protocol.ProviderVSwitch{}, fail(protocol.CodeConflict, "vSwitch %s is still being created: run its create again to finish it", v.ID)
	case v.State == protocol.VSwitchRemoving:
		return protocol.ProviderVSwitch{}, fail(protocol.CodeConflict, "vSwitch %s is being removed: remove it again to finish", v.ID)
	case s.State == protocol.ServerRemoving:
		return protocol.ProviderVSwitch{}, fail(protocol.CodeConflict, "server %s is being removed: remove it again to finish", s.ID)
	}
	var added bool
	if err := e.store.inTx(ctx, func(tx *sql.Tx) (err error) { added, err = attach(ctx, tx, v.ID, s.ID); return err }); err != nil {
		return protocol.ProviderVSwitch{}, err
	}
	network, exists, err := e.uplinkOf(ctx, s)
	if err != nil {
		return protocol.ProviderVSwitch{}, err
	}
	if exists {
		err := e.makeAgain(ctx, network, v, fmt.Sprintf("Remove it with autark8s-dev vswitch rm %s, or attach the server again once the network daemon makes it", v.ID))
		if err == nil {
			err = e.networks.Attach(ctx, network, v.Spec.VLAN, s.Host)
		}
		if err != nil {
			if added && madeNothing(err) {
				if forgetErr := e.store.inTx(ctx, func(tx *sql.Tx) error { return detach(ctx, tx, v.ID, s.ID) }); forgetErr != nil {
					return protocol.ProviderVSwitch{}, errors.Join(fromNetworkDaemon(err), forgetErr)
				}
			}
			return protocol.ProviderVSwitch{}, fromNetworkDaemon(err)
		}
	}
	return e.recordedVSwitchView(ctx, v.ID)
}

// Detach detaches a server from a vSwitch: its uplink first, when it exists, then the record.
func (e *Engine) Detach(ctx context.Context, vswitchID, serverID string) (protocol.ProviderVSwitch, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	v, s, err := e.pair(ctx, vswitchID, serverID)
	if err != nil {
		return protocol.ProviderVSwitch{}, err
	}
	network, exists, err := e.uplinkOf(ctx, s)
	if err != nil {
		return protocol.ProviderVSwitch{}, err
	}
	if exists {
		if err := e.networks.Detach(ctx, network, v.Spec.VLAN, s.Host); err != nil && errorCode(fromNetworkDaemon(err)) != protocol.CodeNotFound {
			return protocol.ProviderVSwitch{}, fromNetworkDaemon(err)
		}
	}
	if err := e.store.inTx(ctx, func(tx *sql.Tx) error { return detach(ctx, tx, v.ID, s.ID) }); err != nil {
		return protocol.ProviderVSwitch{}, err
	}
	return e.recordedVSwitchView(ctx, v.ID)
}

// pair reads a vSwitch and a server, and holds them to one namespace.
func (e *Engine) pair(ctx context.Context, vswitchID, serverID string) (vswitchRecord, serverRecord, error) {
	v, err := e.recordedVSwitch(ctx, vswitchID)
	if err != nil {
		return vswitchRecord{}, serverRecord{}, err
	}
	s, err := e.recordedServer(ctx, serverID)
	if err != nil {
		return vswitchRecord{}, serverRecord{}, err
	}
	if v.Spec.Namespace != s.Spec.Namespace {
		return vswitchRecord{}, serverRecord{}, fail(protocol.CodeRefused,
			"server %s is in namespace %s and vSwitch %s in namespace %s: a server is attached only to a vSwitch of its own namespace",
			s.ID, s.Spec.Namespace, v.ID, v.Spec.Namespace)
	}
	return v, s, nil
}

// uplinkOf reads the network a server's uplink is on, and whether the uplink exists on the workstation now.
func (e *Engine) uplinkOf(ctx context.Context, s serverRecord) (int, bool, error) {
	ns, found, err := one(ctx, e.store.db, s.Spec.Namespace)
	if err != nil || !found {
		return 0, false, errors.Join(err, errGone)
	}
	bridge, err := e.kernel.Bridge(ns.Network)
	if err != nil || bridge != BridgeMine {
		return ns.Network, false, err
	}
	exists, err := e.kernel.Link(tapName(ns.Network, s.Host))
	return ns.Network, exists, err
}

// reattach puts a server's uplink on each created vSwitch the record attaches it to, as when the uplink is made again,
// making the vSwitch again first. A failure names the vSwitch and how to start the server without it.
func (e *Engine) reattach(ctx context.Context, network int, s serverRecord) error {
	ids, err := attachedTo(ctx, e.store.db, s.ID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		v, found, err := vswitch(ctx, e.store.db, id)
		if err != nil {
			return err
		}
		if !found || v.State != protocol.VSwitchCreated {
			continue
		}
		todo := fmt.Sprintf("Detach the server with autark8s-dev vswitch detach %s %s to start it without the vSwitch, or remove the vSwitch with autark8s-dev vswitch rm %s",
			v.ID, s.ID, v.ID)
		if err := e.makeAgain(ctx, network, v, todo); err != nil {
			return err
		}
		if err := e.networks.Attach(ctx, network, v.Spec.VLAN, s.Host); err != nil {
			return aboutVSwitch(err, v, "did not take server "+s.ID, todo)
		}
	}
	return nil
}

// VSwitches lists every vSwitch, or one namespace's.
func (e *Engine) VSwitches(ctx context.Context, namespace string) ([]protocol.ProviderVSwitch, error) {
	if namespace != "" {
		if _, err := e.recorded(ctx, namespace); err != nil {
			return nil, err
		}
	}
	records, err := vswitches(ctx, e.store.db, namespace)
	if err != nil {
		return nil, err
	}
	out := make([]protocol.ProviderVSwitch, 0, len(records))
	for _, r := range records {
		v, err := e.vswitchView(ctx, r)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// VSwitch reads one vSwitch, with the servers attached to it.
func (e *Engine) VSwitch(ctx context.Context, id string) (protocol.ProviderVSwitch, error) {
	return e.recordedVSwitchView(ctx, id)
}

func checkVSwitchID(id string) error {
	if !vswitchID.MatchString(id) {
		return fail(protocol.CodeInvalid, "%q is not a vSwitch's ID, such as vsw-91c2", id)
	}
	return nil
}

func (e *Engine) recordedVSwitch(ctx context.Context, id string) (vswitchRecord, error) {
	if err := checkVSwitchID(id); err != nil {
		return vswitchRecord{}, err
	}
	r, found, err := vswitch(ctx, e.store.db, id)
	if err != nil {
		return vswitchRecord{}, err
	}
	if !found {
		return vswitchRecord{}, fail(protocol.CodeNotFound, "there is no vSwitch %s", id)
	}
	return r, nil
}

func (e *Engine) recordedVSwitchView(ctx context.Context, id string) (protocol.ProviderVSwitch, error) {
	r, err := e.recordedVSwitch(ctx, id)
	if err != nil {
		return protocol.ProviderVSwitch{}, err
	}
	return e.vswitchView(ctx, r)
}

func (e *Engine) vswitchView(ctx context.Context, r vswitchRecord) (protocol.ProviderVSwitch, error) {
	v := protocol.ProviderVSwitch{ID: r.ID, ProviderVSwitchSpec: r.Spec, State: r.State, Servers: r.Servers}
	if v.Servers == nil {
		v.Servers = []string{}
	}
	ns, found, err := one(ctx, e.store.db, r.Spec.Namespace)
	if err != nil {
		return protocol.ProviderVSwitch{}, err
	}
	if !found {
		return v, nil
	}
	exists, err := e.kernel.Link(vlanName(ns.Network, r.Spec.VLAN))
	if err != nil {
		return protocol.ProviderVSwitch{}, err
	}
	if exists {
		v.Interface = vlanName(ns.Network, r.Spec.VLAN)
	}
	return v, nil
}
