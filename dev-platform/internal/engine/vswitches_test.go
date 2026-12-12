// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

func (w *world) createVSwitch(namespace, name string, vlan int, gateways ...string) (protocol.ProviderVSwitch, error) {
	return w.client.CreateVSwitch(context.Background(), protocol.ProviderVSwitchSpec{
		Namespace: namespace, Name: name, VLAN: vlan, Gateways: prefixes(gateways...),
	})
}

func (w *world) mustVSwitch(namespace, name string, vlan int, gateways ...string) protocol.ProviderVSwitch {
	w.t.Helper()
	v, err := w.createVSwitch(namespace, name, vlan, gateways...)
	if err != nil {
		w.t.Fatalf("create vSwitch %d in %s: %v", vlan, namespace, err)
	}
	return v
}

func (w *world) showVSwitch(id string) protocol.ProviderVSwitch {
	w.t.Helper()
	v, err := w.client.VSwitch(context.Background(), id)
	if err != nil {
		w.t.Fatalf("show vSwitch %s: %v", id, err)
	}
	return v
}

func (w *world) listVSwitches(namespace string) []protocol.ProviderVSwitch {
	w.t.Helper()
	switches, err := w.client.VSwitches(context.Background(), namespace)
	if err != nil {
		w.t.Fatalf("list vSwitches: %v", err)
	}
	return switches
}

func (w *world) showServer(id string) protocol.Server {
	w.t.Helper()
	s, err := w.client.Server(context.Background(), id)
	if err != nil {
		w.t.Fatalf("show server %s: %v", id, err)
	}
	return s
}

func (w *world) mustAttach(vswitch, server string) {
	w.t.Helper()
	if _, err := w.client.Attach(context.Background(), vswitch, server); err != nil {
		w.t.Fatalf("attach %s to %s: %v", server, vswitch, err)
	}
}

// networkOf is the number of a namespace's network now.
func (w *world) networkOf(namespace string) int {
	w.t.Helper()
	ns, err := w.client.Namespace(context.Background(), namespace)
	if err != nil {
		w.t.Fatal(err)
	}
	return ns.Network
}

// hostOf is the host number of a server's uplink, read from its name.
func hostOf(t *testing.T, s protocol.Server) int {
	t.Helper()
	var network, host int
	if _, err := fmt.Sscanf(s.Uplink, "a8s%d-h%d", &network, &host); err != nil {
		t.Fatalf("the uplink %q: %v", s.Uplink, err)
	}
	return host
}

// carries says whether the network daemon puts a vSwitch's VLAN on a server's uplink.
func (w *world) carries(namespace string, vlan int, s protocol.Server) bool {
	return w.netd.carries(w.networkOf(namespace), vlan, hostOf(w.t, s))
}

// cut sends a request through the engine with a deadline, so that a request the network daemon stalls is cut off.
func cut[T any](t *testing.T, request func(ctx context.Context) (T, error)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := request(ctx); err == nil {
		t.Fatal("a cut-off request succeeded")
	}
}

func TestVSwitchCreateListShowRemove(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	network := w.networkOf("dev")
	v := w.mustVSwitch("dev", "private", 4000, "192.0.2.1/25", "192.0.2.129/26")
	if !regexp.MustCompile(`^vsw-[0-9a-f]{4}$`).MatchString(v.ID) || v.State != protocol.VSwitchCreated ||
		v.Interface != fmt.Sprintf("a8s%d.4000", network) || v.Servers == nil || len(v.Servers) != 0 {
		t.Fatalf("created: %+v", v)
	}
	if made, ok := w.netd.vswitch(network, 4000); !ok || !slices.Equal(made, prefixes("192.0.2.1/25", "192.0.2.129/26")) {
		t.Fatalf("the network daemon holds %v, %v", made, ok)
	}
	again := w.mustVSwitch("dev", "private", 4000, "192.0.2.129/26", "192.0.2.1/25")
	if again.ID != v.ID {
		t.Fatalf("the same request again made %s beside %s", again.ID, v.ID)
	}
	if listed := w.listVSwitches(""); len(listed) != 1 || listed[0].ID != v.ID || listed[0].Name != "private" {
		t.Fatalf("listed: %+v", listed)
	}
	if listed := w.listVSwitches("dev"); len(listed) != 1 {
		t.Fatalf("listed in dev: %+v", listed)
	}
	if _, err := w.client.VSwitches(context.Background(), "nowhere"); code(err) != protocol.CodeNotFound {
		t.Fatalf("a list of a namespace that does not exist: %v", err)
	}
	if shown := w.showVSwitch(v.ID); shown.VLAN != 4000 || !slices.Equal(shown.Gateways, v.Gateways) {
		t.Fatalf("shown: %+v", shown)
	}
	for range 2 {
		if err := w.client.RemoveVSwitch(context.Background(), v.ID); err != nil {
			t.Fatalf("remove: %v", err)
		}
	}
	if len(w.listVSwitches("")) != 0 || w.netd.vswitchCount() != 0 {
		t.Fatalf("left after remove: %+v, %d at the network daemon", w.listVSwitches(""), w.netd.vswitchCount())
	}
	if _, err := w.client.VSwitch(context.Background(), v.ID); code(err) != protocol.CodeNotFound {
		t.Fatalf("a removed vSwitch shown: %v", err)
	}
}

func TestAVSwitchRangeMustBeFreeOfEveryNamespaceAndVSwitch(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("a", "198.51.100.1/24")
	w.mustCreate("b", "203.0.113.1/24")
	held := w.mustVSwitch("a", "", 4000, "192.0.2.1/25")
	cases := []struct {
		namespace, gateway, says string
	}{
		{"b", "198.51.100.129/25", "which namespace a holds"},
		{"a", "203.0.113.1/26", "which namespace b holds"},
		{"b", "192.0.2.65/26", "which vSwitch " + held.ID + " of namespace a holds"},
		{"a", "192.0.2.1/24", "which vSwitch " + held.ID + " of namespace a holds"},
	}
	for _, c := range cases {
		_, err := w.createVSwitch(c.namespace, "", 4001, c.gateway)
		if code(err) != protocol.CodeConflict || source(err) != protocol.SourceEngine || !strings.Contains(err.Error(), c.says) {
			t.Errorf("a vSwitch on %s in %s: %v", c.gateway, c.namespace, err)
		}
	}
	if listed := w.listVSwitches(""); len(listed) != 1 || w.netd.vswitchCreates != 1 {
		t.Fatalf("after the refusals: %+v, %d creates sent", listed, w.netd.vswitchCreates)
	}
	_, err := w.create("c", "192.0.2.129/25", "192.0.2.33/27")
	if code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), "which vSwitch "+held.ID+" of namespace a holds") {
		t.Fatalf("a namespace on a vSwitch's range: %v", err)
	}
	if len(w.list()) != 2 {
		t.Fatalf("the refused namespace is listed: %+v", w.list())
	}
}

func TestAVSwitchIsOnePerVLANAndNameInItsNamespace(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	v := w.mustVSwitch("dev", "private", 4000, "192.0.2.1/25")
	for _, c := range []struct {
		name     string
		vlan     int
		gateway  string
		conflict string
	}{
		{"private", 4000, "192.0.2.129/25", "on VLAN 4000, made with another request"},
		{"other", 4000, "192.0.2.1/25", "on VLAN 4000, made with another request"},
		{"private", 4001, "192.0.2.129/25", "a vSwitch private (" + v.ID + ")"},
	} {
		_, err := w.createVSwitch("dev", c.name, c.vlan, c.gateway)
		if code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), c.conflict) {
			t.Errorf("%s on VLAN %d with %s: %v", c.name, c.vlan, c.gateway, err)
		}
	}
	for _, vlan := range []int{protocol.MinVLAN - 1, protocol.MaxVLAN + 1} {
		if _, err := w.createVSwitch("dev", "", vlan, "192.0.2.129/25"); code(err) != protocol.CodeRefused {
			t.Errorf("VLAN %d: %v", vlan, err)
		}
	}
	if _, err := w.createVSwitch("nowhere", "", 4001, "192.0.2.129/25"); code(err) != protocol.CodeNotFound {
		t.Errorf("a vSwitch in a namespace that does not exist: %v", err)
	}
	if listed := w.listVSwitches(""); len(listed) != 1 || w.netd.vswitchCreates != 1 {
		t.Fatalf("after the refusals: %+v, %d creates sent", listed, w.netd.vswitchCreates)
	}
}

func TestAttachAndDetachWhileTheServerRunsAndWhileItIsStopped(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
	s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
	for range 2 {
		w.mustAttach(v.ID, s.ID)
	}
	if !w.carries("dev", 4000, s) {
		t.Fatal("the running server's uplink does not carry the VLAN")
	}
	if shown := w.showVSwitch(v.ID); !slices.Equal(shown.Servers, []string{s.ID}) {
		t.Fatalf("the vSwitch shows %v", shown.Servers)
	}
	if shown := w.showServer(s.ID); !slices.Equal(shown.VSwitches, []string{v.ID}) {
		t.Fatalf("the server shows %v", shown.VSwitches)
	}
	if listed := w.listServers("dev"); !slices.Equal(listed[0].VSwitches, []string{v.ID}) {
		t.Fatalf("the server is listed with %v", listed[0].VSwitches)
	}
	for range 2 {
		detached, err := w.client.Detach(context.Background(), v.ID, s.ID)
		if err != nil || len(detached.Servers) != 0 {
			t.Fatalf("detach: %+v, %v", detached, err)
		}
	}
	if w.carries("dev", 4000, s) || len(w.showServer(s.ID).VSwitches) != 0 {
		t.Fatal("the detached server still carries the VLAN, or shows the vSwitch")
	}
	if _, err := w.client.StopServer(context.Background(), s.ID); err != nil {
		t.Fatal(err)
	}
	w.mustAttach(v.ID, s.ID)
	if !w.carries("dev", 4000, s) {
		t.Fatal("the stopped server's uplink does not carry the VLAN")
	}
	if _, err := w.client.StartServer(context.Background(), s.ID); err != nil {
		t.Fatal(err)
	}
	if !w.carries("dev", 4000, s) {
		t.Fatal("after a start the uplink does not carry the VLAN")
	}
	if _, err := w.client.StopServer(context.Background(), s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.client.Detach(context.Background(), v.ID, s.ID); err != nil {
		t.Fatal(err)
	}
	if w.carries("dev", 4000, s) {
		t.Fatal("the stopped server's uplink still carries the VLAN after a detach")
	}
}

func TestAServerIsAttachedOnlyToAVSwitchOfItsNamespace(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("a", "198.51.100.1/24")
	w.mustCreate("b", "203.0.113.1/24")
	v := w.mustVSwitch("a", "", 4000, "192.0.2.1/25")
	s := w.mustServer(w.spec("b", "web", "203.0.113.10"))
	_, err := w.client.Attach(context.Background(), v.ID, s.ID)
	if code(err) != protocol.CodeRefused || source(err) != protocol.SourceEngine || !strings.Contains(err.Error(), "its own namespace") {
		t.Fatalf("an attach across namespaces: %v", err)
	}
	if len(w.showVSwitch(v.ID).Servers) != 0 || len(w.showServer(s.ID).VSwitches) != 0 {
		t.Fatal("the refused attachment is recorded")
	}
	if _, err := w.client.Attach(context.Background(), v.ID, "srv-0000"); code(err) != protocol.CodeNotFound {
		t.Fatalf("an attach of a server that does not exist: %v", err)
	}
	if _, err := w.client.Attach(context.Background(), "vsw-0000", s.ID); code(err) != protocol.CodeNotFound {
		t.Fatalf("an attach to a vSwitch that does not exist: %v", err)
	}
}

func TestAttachmentsArePutBackWhenTheUplinkIsMadeAgain(t *testing.T) {
	for _, first := range []string{"start", "namespace up"} {
		t.Run(first, func(t *testing.T) {
			w := newWorld(t)
			w.mustCreate("dev", "198.51.100.1/24")
			v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
			s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
			w.mustAttach(v.ID, s.ID)
			w.netd.reboot()
			w.machines.reboot()
			w.restart()
			if first == "namespace up" {
				ns, err := w.client.MakeNetwork(context.Background(), "dev")
				if err != nil {
					t.Fatal(err)
				}
				if made, ok := w.netd.vswitch(ns.Network, 4000); !ok || !slices.Equal(made, v.Gateways) {
					t.Fatalf("the network made again holds the vSwitch: %v, %v", made, ok)
				}
			}
			if _, err := w.client.StartServer(context.Background(), s.ID); err != nil {
				t.Fatal(err)
			}
			if !w.carries("dev", 4000, s) {
				t.Fatal("the uplink made again does not carry the VLAN")
			}
		})
	}
}

func TestAnAttachWhileTheNetworkIsDownTakesEffectOnStart(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
	s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
	w.netd.reboot()
	w.machines.reboot()
	w.mustAttach(v.ID, s.ID)
	if _, err := w.client.StartServer(context.Background(), s.ID); err != nil {
		t.Fatal(err)
	}
	if !w.carries("dev", 4000, s) {
		t.Fatal("the uplink made on start does not carry the VLAN")
	}
}

func TestRemovingAVSwitchDetachesItsServers(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
	kept := w.mustVSwitch("dev", "", 4001, "192.0.2.129/25")
	web := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
	db := w.mustServer(w.spec("dev", "db", "198.51.100.11"))
	for _, s := range []protocol.Server{web, db} {
		w.mustAttach(v.ID, s.ID)
	}
	w.mustAttach(kept.ID, web.ID)
	if err := w.client.RemoveVSwitch(context.Background(), v.ID); err != nil {
		t.Fatal(err)
	}
	if w.carries("dev", 4000, web) || w.carries("dev", 4000, db) || !w.carries("dev", 4001, web) {
		t.Fatal("the uplinks do not carry what is left")
	}
	if !slices.Equal(w.showServer(web.ID).VSwitches, []string{kept.ID}) || len(w.showServer(db.ID).VSwitches) != 0 {
		t.Fatalf("the servers show %v and %v", w.showServer(web.ID).VSwitches, w.showServer(db.ID).VSwitches)
	}
	for _, s := range w.listServers("dev") {
		if s.VM != protocol.VMRunning {
			t.Fatalf("server %s is %s", s.ID, s.VM)
		}
	}
	if _, err := w.client.StartServer(context.Background(), web.ID); err != nil {
		t.Fatal(err)
	}
}

func TestRemovingAServerDetachesIt(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
	web := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
	db := w.mustServer(w.spec("dev", "db", "198.51.100.11"))
	w.mustAttach(v.ID, web.ID)
	w.mustAttach(v.ID, db.ID)
	if err := w.client.RemoveServer(context.Background(), web.ID); err != nil {
		t.Fatal(err)
	}
	if shown := w.showVSwitch(v.ID); !slices.Equal(shown.Servers, []string{db.ID}) {
		t.Fatalf("the vSwitch shows %v", shown.Servers)
	}
	if w.carries("dev", 4000, web) || !w.carries("dev", 4000, db) {
		t.Fatal("the network daemon does not agree")
	}
}

func TestRemovingANamespaceRemovesItsVSwitchesAfterItsServers(t *testing.T) {
	w := newWorld(t)
	ns := w.mustCreate("dev", "198.51.100.1/24")
	v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
	w.mustAttach(v.ID, w.mustServer(w.spec("dev", "web", "198.51.100.10")).ID)
	w.netd.stallOn("DELETE vswitch", true)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := w.engine.Remove(ctx, "dev"); err == nil {
		t.Fatal("a remove cut off in its vSwitch succeeded")
	}
	w.netd.stallOn("DELETE vswitch", false)
	if _, ok := w.netd.network(ns.Network); !ok || len(w.list()) != 1 {
		t.Fatal("the network or the namespace went before its vSwitch")
	}
	if len(w.listServers("")) != 0 {
		t.Fatalf("the servers are listed after the remove: %+v", w.listServers(""))
	}
	if listed := w.listVSwitches(""); len(listed) != 1 || listed[0].State != protocol.VSwitchRemoving {
		t.Fatalf("the vSwitch is listed as %+v", listed)
	}
	if err := w.client.RemoveNamespace(context.Background(), "dev"); err != nil {
		t.Fatal(err)
	}
	if len(w.list()) != 0 || len(w.listVSwitches("")) != 0 || w.netd.vswitchCount() != 0 || len(w.netd.mine()) != 0 {
		t.Fatalf("left: %+v, %+v, %d vSwitches, networks %v", w.list(), w.listVSwitches(""), w.netd.vswitchCount(), w.netd.mine())
	}
}

func TestNextCreateFinishesACutOffVSwitchCreate(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
	spec := protocol.ProviderVSwitchSpec{Namespace: "dev", VLAN: 4000, Gateways: prefixes("192.0.2.1/25")}
	w.netd.stallOn("PUT vswitch", true)
	cut(t, func(ctx context.Context) (protocol.ProviderVSwitch, error) { return w.engine.CreateVSwitch(ctx, spec) })
	w.restart()
	w.netd.stallOn("PUT vswitch", false)
	listed := w.listVSwitches("dev")
	if len(listed) != 1 || listed[0].State != protocol.VSwitchCreating {
		t.Fatalf("listed after the cut: %+v", listed)
	}
	if _, err := w.client.Attach(context.Background(), listed[0].ID, s.ID); code(err) != protocol.CodeConflict {
		t.Fatalf("an attach to a vSwitch being created: %v", err)
	}
	v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
	if v.ID != listed[0].ID || v.State != protocol.VSwitchCreated {
		t.Fatalf("finished: %+v", v)
	}
	if _, ok := w.netd.vswitch(w.networkOf("dev"), 4000); !ok {
		t.Fatal("the network daemon does not hold the finished vSwitch")
	}
}

func TestARefusedVSwitchCreateLeavesNoRecord(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.netd.vswitchRefusal = &protocol.Error{Code: protocol.CodeConflict, Message: "192.0.2.0/25 overlaps the route 192.0.2.0/24 on wlan0"}
	_, err := w.createVSwitch("dev", "", 4000, "192.0.2.1/25")
	if code(err) != protocol.CodeConflict || source(err) != protocol.SourceNetd || !strings.Contains(err.Error(), "the network daemon: 192.0.2.0/25 overlaps") {
		t.Fatalf("a refused create: %v", err)
	}
	if listed := w.listVSwitches(""); len(listed) != 0 {
		t.Fatalf("the refused vSwitch is listed: %+v", listed)
	}
}

func TestNextRemoveFinishesACutOffVSwitchRemove(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
	s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
	w.mustAttach(v.ID, s.ID)
	w.netd.stallOn("DELETE vswitch", true)
	cut(t, func(ctx context.Context) (any, error) { return nil, w.engine.RemoveVSwitch(ctx, v.ID) })
	w.restart()
	w.netd.stallOn("DELETE vswitch", false)
	if shown := w.showVSwitch(v.ID); shown.State != protocol.VSwitchRemoving {
		t.Fatalf("shown after the cut: %+v", shown)
	}
	if _, err := w.client.Attach(context.Background(), v.ID, s.ID); code(err) != protocol.CodeConflict {
		t.Fatalf("an attach to a vSwitch being removed: %v", err)
	}
	if _, err := w.createVSwitch("dev", "", 4000, "192.0.2.1/25"); code(err) != protocol.CodeConflict {
		t.Fatalf("a create of a vSwitch being removed: %v", err)
	}
	if err := w.client.RemoveVSwitch(context.Background(), v.ID); err != nil {
		t.Fatal(err)
	}
	if len(w.listVSwitches("")) != 0 || w.netd.vswitchCount() != 0 || len(w.showServer(s.ID).VSwitches) != 0 {
		t.Fatalf("left: %+v, %d at the network daemon", w.listVSwitches(""), w.netd.vswitchCount())
	}
}

func TestAnAttachTheNetworkDaemonMayHaveMadeIsKeptAndFinished(t *testing.T) {
	for _, next := range []string{"attach", "start"} {
		t.Run(next, func(t *testing.T) {
			w := newWorld(t)
			w.mustCreate("dev", "198.51.100.1/24")
			v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
			s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
			w.netd.attachFailure = &protocol.Error{Code: protocol.CodeInternal, Message: "the VLAN filter of a8s0-h0 could not be set"}
			if _, err := w.client.Attach(context.Background(), v.ID, s.ID); code(err) != protocol.CodeInternal {
				t.Fatalf("an attach that failed midway: %v", err)
			}
			if shown := w.showVSwitch(v.ID); !slices.Equal(shown.Servers, []string{s.ID}) {
				t.Fatalf("after the failure the vSwitch shows %v", shown.Servers)
			}
			if next == "attach" {
				w.mustAttach(v.ID, s.ID)
			} else {
				if _, err := w.client.StopServer(context.Background(), s.ID); err != nil {
					t.Fatal(err)
				}
				if _, err := w.client.StartServer(context.Background(), s.ID); err != nil {
					t.Fatal(err)
				}
			}
			if !w.carries("dev", 4000, s) {
				t.Fatal("the uplink does not carry the VLAN")
			}
		})
	}
}

func TestAnAttachTheNetworkDaemonRefusesIsNotRecorded(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
	s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
	w.netd.attachFailure = &protocol.Error{Code: protocol.CodeConflict, Message: "an interface a8s0-h0 exists that this daemon did not make"}
	_, err := w.client.Attach(context.Background(), v.ID, s.ID)
	if source(err) != protocol.SourceNetd || code(err) != protocol.CodeConflict {
		t.Fatalf("a refused attach: %v", err)
	}
	if len(w.showVSwitch(v.ID).Servers) != 0 {
		t.Fatal("the refused attachment is recorded")
	}
	w.mustAttach(v.ID, s.ID)
	w.netd.attachFailure = &protocol.Error{Code: protocol.CodeConflict, Message: "refused"}
	if _, err := w.client.Attach(context.Background(), v.ID, s.ID); err == nil {
		t.Fatal("the attach again was not refused")
	}
	if !slices.Equal(w.showVSwitch(v.ID).Servers, []string{s.ID}) {
		t.Fatal("an attach again the daemon refuses drops the attachment made before")
	}
}

func TestACutOffDetachIsFinishedByTheNext(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
	s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
	w.mustAttach(v.ID, s.ID)
	w.netd.stallOn("DELETE attachment", true)
	cut(t, func(ctx context.Context) (protocol.ProviderVSwitch, error) { return w.engine.Detach(ctx, v.ID, s.ID) })
	w.netd.stallOn("DELETE attachment", false)
	if shown := w.showVSwitch(v.ID); !slices.Equal(shown.Servers, []string{s.ID}) || !w.carries("dev", 4000, s) {
		t.Fatalf("after the cut the vSwitch shows %v and the uplink carries it: %v", shown.Servers, w.carries("dev", 4000, s))
	}
	if _, err := w.client.Detach(context.Background(), v.ID, s.ID); err != nil {
		t.Fatal(err)
	}
	if len(w.showVSwitch(v.ID).Servers) != 0 || w.carries("dev", 4000, s) {
		t.Fatal("the next detach did not finish")
	}
}

func TestVSwitchesOfTwoNamespacesSideBySide(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("a", "198.51.100.1/24")
	w.mustCreate("b", "203.0.113.1/24")
	va := w.mustVSwitch("a", "private", 4000, "192.0.2.1/25")
	vb := w.mustVSwitch("b", "private", 4000, "192.0.2.129/25")
	sa := w.mustServer(w.spec("a", "web", "198.51.100.10"))
	sb := w.mustServer(w.spec("b", "web", "203.0.113.10"))
	w.mustAttach(va.ID, sa.ID)
	w.mustAttach(vb.ID, sb.ID)
	if va.ID == vb.ID || va.Interface == vb.Interface {
		t.Fatalf("the two vSwitches are one: %+v, %+v", va, vb)
	}
	if listed := w.listVSwitches("b"); len(listed) != 1 || listed[0].ID != vb.ID {
		t.Fatalf("b lists %+v", listed)
	}
	if err := w.client.RemoveServer(context.Background(), sa.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.client.RemoveVSwitch(context.Background(), va.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.client.RemoveNamespace(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	made, ok := w.netd.vswitch(w.networkOf("b"), 4000)
	if !ok || !slices.Equal(made, vb.Gateways) || !w.carries("b", 4000, sb) {
		t.Fatalf("b's vSwitch at the network daemon: %v, %v", made, ok)
	}
	if shown := w.showVSwitch(vb.ID); shown.State != protocol.VSwitchCreated || !slices.Equal(shown.Servers, []string{sb.ID}) {
		t.Fatalf("b's vSwitch shows %+v", shown)
	}
}

func TestSysfsReadsWhetherALinkExists(t *testing.T) {
	root := t.TempDir()
	if err := os.Symlink("../../devices/virtual/net/a8s1-h0", filepath.Join(root, "a8s1-h0")); err != nil {
		t.Fatal(err)
	}
	sysfs := Sysfs{Root: root}
	for name, want := range map[string]bool{"a8s1-h0": true, "a8s1-h1": false} {
		if got, err := sysfs.Link(name); err != nil || got != want {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}

func TestAStartMakesTheServersVSwitchesAgainWhenTheFirstMadeNone(t *testing.T) {
	for _, first := range []string{"refused", "cut off"} {
		t.Run(first, func(t *testing.T) {
			w := newWorld(t)
			w.mustCreate("dev", "198.51.100.1/24")
			v := w.mustVSwitch("dev", "", 4001, "192.0.2.1/25")
			s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
			w.mustAttach(v.ID, s.ID)
			w.netd.reboot()
			w.machines.reboot()
			w.restart()
			if first == "refused" {
				w.netd.vswitchRefusal = &protocol.Error{Code: protocol.CodeConflict, Message: "a8s0.4001 exists"}
				if _, err := w.client.StartServer(context.Background(), s.ID); err == nil {
					t.Fatal("a start the daemon refused the vSwitch for succeeded")
				}
				w.netd.vswitchRefusal = nil
			} else {
				w.netd.stallOn("PUT vswitch", true)
				cut(t, func(ctx context.Context) (protocol.Server, error) { return w.engine.StartServer(ctx, s.ID) })
				w.netd.stallOn("PUT vswitch", false)
			}
			if _, err := w.client.StartServer(context.Background(), s.ID); err != nil {
				t.Fatal(err)
			}
			if !w.carries("dev", 4001, s) {
				t.Fatal("the uplink does not carry the VLAN")
			}
		})
	}
}

func TestAVSwitchTheDaemonRefusesAfterARestartHoldsBackOnlyItsServers(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	refused := w.mustVSwitch("dev", "storage", 4000, "192.0.2.1/25")
	made := w.mustVSwitch("dev", "", 4001, "192.0.2.129/25")
	held := w.mustServer(w.spec("dev", "db", "198.51.100.10"))
	other := w.mustServer(w.spec("dev", "web", "198.51.100.11"))
	alone := w.mustServer(w.spec("dev", "cache", "198.51.100.12"))
	w.mustAttach(refused.ID, held.ID)
	w.mustAttach(made.ID, other.ID)
	w.netd.reboot()
	w.machines.reboot()
	w.restart()
	w.netd.vswitchRefusal = &protocol.Error{Code: protocol.CodeConflict, Message: "an interface a8s0.4000 exists that this daemon did not make"}
	w.netd.refusedVLAN = 4000
	for _, s := range []protocol.Server{alone, other} {
		if _, err := w.client.StartServer(context.Background(), s.ID); err != nil {
			t.Fatalf("start %s, not attached to %s: %v", s.Name, refused.ID, err)
		}
	}
	if !w.carries("dev", 4001, other) {
		t.Fatal("the uplink does not carry the VLAN of the vSwitch made")
	}
	names := func(err error, todo string) {
		t.Helper()
		message := fmt.Sprint(err)
		for _, want := range []string{refused.ID + " (storage)", "a8s0.4000 exists", todo} {
			if !strings.Contains(message, want) {
				t.Fatalf("the failure does not say %q: %v", want, err)
			}
		}
		if source(err) != protocol.SourceNetd || code(err) != protocol.CodeConflict {
			t.Fatalf("the failure: %v", err)
		}
	}
	_, err := w.client.StartServer(context.Background(), held.ID)
	names(err, "autark8s-dev vswitch detach "+refused.ID+" "+held.ID)
	_, err = w.client.MakeNetwork(context.Background(), "dev")
	names(err, "autark8s-dev vswitch rm "+refused.ID)
	if _, ok := w.netd.vswitch(w.networkOf("dev"), 4001); !ok {
		t.Fatal("namespace up did not make the vSwitch the daemon takes")
	}
	if _, err := w.client.Detach(context.Background(), refused.ID, held.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.client.StartServer(context.Background(), held.ID); err != nil {
		t.Fatalf("start after the detach: %v", err)
	}
}

func TestAnAttachMakesTheVSwitchAgain(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
	s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
	w.netd.reboot()
	w.machines.reboot()
	if _, err := w.client.StartServer(context.Background(), s.ID); err != nil {
		t.Fatal(err)
	}
	w.mustAttach(v.ID, s.ID)
	if !w.carries("dev", 4000, s) {
		t.Fatal("the uplink does not carry the VLAN")
	}
}

func TestAnAttachThatCannotMakeTheVSwitchAgainNamesTheNetworkDaemonOnce(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	v := w.mustVSwitch("dev", "storage", 4000, "192.0.2.1/25")
	s := w.mustServer(w.spec("dev", "db", "198.51.100.10"))
	w.netd.vswitchRefusal = &protocol.Error{Code: protocol.CodeConflict, Message: "an interface a8s0.4000 exists that this daemon did not make"}
	_, err := w.client.Attach(context.Background(), v.ID, s.ID)
	want := "vSwitch " + v.ID + " (storage) on VLAN 4000 of namespace dev was not made again: " +
		"the network daemon: an interface a8s0.4000 exists that this daemon did not make. " +
		"Remove it with autark8s-dev vswitch rm " + v.ID + ", or attach the server again once the network daemon makes it"
	var failure *protocol.Error
	if !errors.As(err, &failure) || failure.Message != want {
		t.Fatalf("the failure: %v\nwant the message: %s", err, want)
	}
	if failure.Source != protocol.SourceNetd || failure.Code != protocol.CodeConflict {
		t.Fatalf("the failure: %+v", failure)
	}
}

func TestAVSwitchShowsItsInterfaceOnlyWhileItIsThere(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
	w.netd.reboot()
	if shown := w.showVSwitch(v.ID); shown.Interface != "" {
		t.Fatalf("after a restart the vSwitch shows the interface %q", shown.Interface)
	}
	if _, err := w.client.MakeNetwork(context.Background(), "dev"); err != nil {
		t.Fatal(err)
	}
	if shown := w.showVSwitch(v.ID); shown.Interface != "a8s0.4000" {
		t.Fatalf("made again, the vSwitch shows the interface %q", shown.Interface)
	}
}

func TestAttachmentsFollowANetworkNumberThatChangesAfterARestart(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
	s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
	w.mustAttach(v.ID, s.ID)
	w.netd.reboot()
	w.machines.reboot()
	w.restart()
	w.netd.set(0, fakeNetwork{owner: other})
	if _, err := w.client.StartServer(context.Background(), s.ID); err != nil {
		t.Fatal(err)
	}
	network := w.networkOf("dev")
	if network == 0 || !w.netd.carries(network, 4000, hostOf(t, w.showServer(s.ID))) {
		t.Fatalf("on network %d the uplink does not carry the VLAN", network)
	}
	if shown := w.showVSwitch(v.ID); shown.Interface != fmt.Sprintf("a8s%d.4000", network) {
		t.Fatalf("the vSwitch shows the interface %q", shown.Interface)
	}
}

func TestAServerBeingRemovedIsNotAttached(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
	s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
	w.netd.uplinkRemoveFailure = &protocol.Error{Code: protocol.CodeInternal, Message: "ip: failed"}
	if err := w.client.RemoveServer(context.Background(), s.ID); err == nil {
		t.Fatal("a remove the network daemon failed succeeded")
	}
	if _, err := w.client.Attach(context.Background(), v.ID, s.ID); code(err) != protocol.CodeConflict {
		t.Fatalf("an attach of a server being removed: %v", err)
	}
	if len(w.showVSwitch(v.ID).Servers) != 0 {
		t.Fatal("the server being removed is attached")
	}
}

func TestNoVSwitchInANamespaceStillBeingCreated(t *testing.T) {
	w := newWorld(t)
	w.netd.stall = true
	cut(t, func(ctx context.Context) (protocol.Namespace, error) {
		return w.engine.Create(ctx, "dev", protocol.NamespaceSpec{Gateways: prefixes("198.51.100.1/24")})
	})
	w.netd.mu.Lock()
	w.netd.stall = false
	w.netd.mu.Unlock()
	if _, err := w.createVSwitch("dev", "", 4000, "192.0.2.1/25"); code(err) != protocol.CodeConflict {
		t.Fatalf("a vSwitch in a namespace still being created: %v", err)
	}
	if w.netd.vswitchCount() != 0 {
		t.Fatal("the network daemon made the vSwitch")
	}
}

func TestAFailedVSwitchCreateIsForgottenOnlyWhenNothingWasMade(t *testing.T) {
	for _, c := range []struct {
		name    string
		prepare func(w *world, v protocol.ProviderVSwitchSpec)
		failure protocol.ErrorCode
	}{
		{"created before", func(w *world, spec protocol.ProviderVSwitchSpec) {
			w.mustVSwitch(spec.Namespace, "", spec.VLAN, spec.Gateways[0].String())
			w.netd.reboot()
		}, protocol.CodeConflict},
		{"its interface made", func(w *world, spec protocol.ProviderVSwitchSpec) {
			w.netd.stallOn("PUT vswitch", true)
			cut(t, func(ctx context.Context) (protocol.ProviderVSwitch, error) { return w.engine.CreateVSwitch(ctx, spec) })
			w.netd.stallOn("PUT vswitch", false)
			w.netd.setVSwitch(w.networkOf("dev"), spec.VLAN, spec.Gateways)
		}, protocol.CodeConflict},
		{"the daemon failed midway", func(*world, protocol.ProviderVSwitchSpec) {}, protocol.CodeInternal},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			w.mustCreate("dev", "198.51.100.1/24")
			spec := protocol.ProviderVSwitchSpec{Namespace: "dev", VLAN: 4000, Gateways: prefixes("192.0.2.1/25")}
			c.prepare(w, spec)
			w.netd.vswitchRefusal = &protocol.Error{Code: c.failure, Message: "failed"}
			if _, err := w.client.CreateVSwitch(context.Background(), spec); code(err) != c.failure {
				t.Fatalf("a create that failed: %v", err)
			}
			w.netd.vswitchRefusal = nil
			if listed := w.listVSwitches("dev"); len(listed) != 1 {
				t.Fatalf("the vSwitch is forgotten: %+v", listed)
			}
			if v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25"); v.State != protocol.VSwitchCreated {
				t.Fatalf("the next create left %+v", v)
			}
		})
	}
}

func TestAVSwitchTheDaemonFailsToRemoveIsKept(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
	w.netd.vswitchRemoveFailure = &protocol.Error{Code: protocol.CodeInternal, Message: "ip: failed"}
	err := w.client.RemoveVSwitch(context.Background(), v.ID)
	if source(err) != protocol.SourceNetd || !strings.Contains(fmt.Sprint(err), "remove it again") {
		t.Fatalf("a remove the network daemon failed: %v", err)
	}
	if shown := w.showVSwitch(v.ID); shown.State != protocol.VSwitchRemoving {
		t.Fatalf("the vSwitch is %s", shown.State)
	}
	if err := w.client.RemoveVSwitch(context.Background(), v.ID); err != nil {
		t.Fatal(err)
	}
	if len(w.listVSwitches("")) != 0 || w.netd.vswitchCount() != 0 {
		t.Fatal("the remove again left the vSwitch")
	}
}

func TestAVSwitchBeingRemovedIsNotMadeAgain(t *testing.T) {
	for _, by := range []string{"start", "namespace up"} {
		t.Run(by, func(t *testing.T) {
			w := newWorld(t)
			w.mustCreate("dev", "198.51.100.1/24")
			v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
			s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
			w.mustAttach(v.ID, s.ID)
			w.netd.vswitchRemoveFailure = &protocol.Error{Code: protocol.CodeInternal, Message: "ip: failed"}
			if err := w.client.RemoveVSwitch(context.Background(), v.ID); err == nil {
				t.Fatal("a remove the network daemon failed succeeded")
			}
			w.netd.reboot()
			w.machines.reboot()
			w.restart()
			var err error
			if by == "start" {
				_, err = w.client.StartServer(context.Background(), s.ID)
			} else {
				_, err = w.client.MakeNetwork(context.Background(), "dev")
			}
			if err != nil {
				t.Fatal(err)
			}
			if w.netd.vswitchCount() != 0 {
				t.Fatal("the vSwitch being removed is made again")
			}
		})
	}
}

func TestNamespaceUpMakesEveryVSwitchItCan(t *testing.T) {
	for _, refused := range []int{4000, 4001} {
		t.Run(fmt.Sprint(refused), func(t *testing.T) {
			w := newWorld(t)
			w.mustCreate("dev", "198.51.100.1/24")
			w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
			w.mustVSwitch("dev", "", 4001, "192.0.2.129/25")
			w.netd.reboot()
			w.netd.vswitchRefusal = &protocol.Error{Code: protocol.CodeConflict, Message: "refused"}
			w.netd.refusedVLAN = refused
			if _, err := w.client.MakeNetwork(context.Background(), "dev"); !strings.Contains(fmt.Sprint(err), fmt.Sprintf("VLAN %d", refused)) {
				t.Fatalf("namespace up: %v", err)
			}
			if w.netd.vswitchCount() != 1 {
				t.Fatal("namespace up did not make the vSwitch the daemon takes")
			}
		})
	}
}

func TestAVSwitchsNameAndIDAreChecked(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	if _, err := w.createVSwitch("dev", "Not_A_Name", 4000, "192.0.2.1/25"); code(err) != protocol.CodeInvalid {
		t.Fatalf("a create with a wrong name: %v", err)
	}
	if _, err := w.client.VSwitch(context.Background(), "vsw-nope"); code(err) != protocol.CodeInvalid {
		t.Fatalf("a show of a wrong ID: %v", err)
	}
}
