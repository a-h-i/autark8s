// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
	_ "modernc.org/sqlite"
)

func TestCreateListRemove(t *testing.T) {
	w := newWorld(t)
	ns := w.mustCreate("dev", "198.51.100.1/24", "203.0.113.1/28")
	if ns.State != protocol.NamespaceCreated || !ns.NetworkExists {
		t.Fatalf("created: %+v", ns)
	}
	made, ok := w.netd.network(ns.Network)
	if !ok || !slices.Equal(made.gateways, prefixes("198.51.100.1/24", "203.0.113.1/28")) {
		t.Fatalf("the network daemon holds %+v", made)
	}
	listed := w.list()
	if len(listed) != 1 || listed[0].Name != "dev" || listed[0].Network != ns.Network || !listed[0].NetworkExists ||
		!slices.Equal(listed[0].Gateways, ns.Gateways) {
		t.Fatalf("listed: %+v", listed)
	}
	for range 2 {
		if err := w.client.RemoveNamespace(context.Background(), "dev"); err != nil {
			t.Fatalf("remove: %v", err)
		}
	}
	if len(w.list()) != 0 || len(w.netd.mine()) != 0 {
		t.Fatalf("left after remove: %+v, networks %v", w.list(), w.netd.mine())
	}
}

func TestTwoNamespacesSideBySide(t *testing.T) {
	w := newWorld(t)
	a := w.mustCreate("a", "198.51.100.1/24")
	b := w.mustCreate("b", "203.0.113.1/24")
	if a.Network == b.Network {
		t.Fatalf("both namespaces are on network %d", a.Network)
	}
	if err := w.client.RemoveNamespace(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	listed := w.list()
	if len(listed) != 1 || listed[0].Name != "b" || !listed[0].NetworkExists {
		t.Fatalf("listed after removing a: %+v", listed)
	}
	if mine := w.netd.mine(); !slices.Equal(mine, []int{b.Network}) {
		t.Fatalf("networks after removing a: %v", mine)
	}
}

func TestRefusesARangeAnotherNamespaceHolds(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("a", "198.51.100.1/24")
	_, err := w.create("b", "203.0.113.1/24", "198.51.100.129/25")
	if code(err) != protocol.CodeConflict || source(err) != protocol.SourceEngine || !strings.Contains(err.Error(), "namespace a holds") {
		t.Fatalf("an overlap: %v", err)
	}
	if listed := w.list(); len(listed) != 1 || w.netd.creates != 1 {
		t.Fatalf("after the refusal: %+v, %d creates sent", listed, w.netd.creates)
	}
}

func TestRepeatedCreateIsSafe(t *testing.T) {
	w := newWorld(t)
	first := w.mustCreate("dev", "198.51.100.1/24", "203.0.113.1/28")
	again := w.mustCreate("dev", "203.0.113.1/28", "198.51.100.1/24")
	if again.Network != first.Network {
		t.Fatalf("the repeat moved the namespace from network %d to %d", first.Network, again.Network)
	}
	if again, err := w.create("dev", "198.51.100.1/24"); err != nil || len(again.Gateways) != 2 {
		t.Fatalf("a create naming some of the gateways: %+v, %v", again, err)
	}
	_, err := w.create("dev", "198.51.100.1/24", "192.0.2.1/24")
	if code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), "without the gateway 192.0.2.1/24") {
		t.Fatalf("a create with other gateways: %v", err)
	}
	if listed := w.list(); len(listed) != 1 || !slices.Equal(listed[0].Gateways, first.Gateways) {
		t.Fatalf("listed: %+v", listed)
	}
}

func TestNextRequestFinishesAHalfMadeNamespace(t *testing.T) {
	for _, next := range []string{"create", "network"} {
		t.Run(next, func(t *testing.T) {
			w := newWorld(t)
			w.netd.stall = true
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			if _, err := w.engine.Create(ctx, "dev", protocol.NamespaceSpec{Gateways: prefixes("198.51.100.1/24")}); err == nil {
				t.Fatal("a create the network daemon never answered succeeded")
			}
			w.restart()
			w.netd.mu.Lock()
			w.netd.stall = false
			w.netd.mu.Unlock()
			listed := w.list()
			if len(listed) != 1 || listed[0].State != protocol.NamespaceCreating || listed[0].NetworkExists {
				t.Fatalf("listed while half made: %+v", listed)
			}
			var ns protocol.Namespace
			var err error
			if next == "create" {
				ns, err = w.create("dev", "198.51.100.1/24")
			} else {
				ns, err = w.client.MakeNetwork(context.Background(), "dev")
			}
			if err != nil || ns.State != protocol.NamespaceCreated || !ns.NetworkExists || ns.Network != listed[0].Network {
				t.Fatalf("finished: %+v, %v", ns, err)
			}
		})
	}
}

func TestANewEngineSeesTheRecord(t *testing.T) {
	w := newWorld(t)
	a := w.mustCreate("a", "198.51.100.1/24")
	w.mustCreate("b", "203.0.113.1/24")
	w.restart()
	listed := w.list()
	if len(listed) != 2 || listed[0].Name != "a" || listed[0].Network != a.Network || listed[1].Name != "b" {
		t.Fatalf("the new engine lists %+v", listed)
	}
	_, err := w.create("c", "198.51.100.1/24")
	if code(err) != protocol.CodeConflict {
		t.Fatalf("the new engine let a range a holds be taken: %v", err)
	}
}

func TestAfterARebootTheNetworkIsDownUntilMadeAgain(t *testing.T) {
	w := newWorld(t)
	ns := w.mustCreate("dev", "198.51.100.1/24")
	w.netd.reboot()
	w.restart()
	listed := w.list()
	if len(listed) != 1 || listed[0].NetworkExists || listed[0].State != protocol.NamespaceCreated {
		t.Fatalf("listed after a reboot: %+v", listed)
	}
	for range 2 {
		again, err := w.client.MakeNetwork(context.Background(), "dev")
		if err != nil || !again.NetworkExists || again.Network != ns.Network {
			t.Fatalf("made again: %+v, %v", again, err)
		}
	}
	if _, err := w.client.MakeNetwork(context.Background(), "nope"); code(err) != protocol.CodeNotFound {
		t.Fatalf("making the network of no namespace: %v", err)
	}
}

func TestSkipsNumbersTakenOnTheWorkstation(t *testing.T) {
	w := newWorld(t)
	unrecorded := fakeNetwork{owner: me, gateways: prefixes("192.0.2.1/24")}
	w.netd.set(0, unrecorded)
	w.netd.set(1, fakeNetwork{owner: other})
	w.netd.takenFirst[2] = true
	ns := w.mustCreate("dev", "198.51.100.1/24")
	if ns.Network != 3 {
		t.Fatalf("the namespace is on network %d, not 3", ns.Network)
	}
	if listed := w.list(); len(listed) != 1 || listed[0].Network != 3 {
		t.Fatalf("listed: %+v", listed)
	}
	if n, _ := w.netd.network(0); !slices.Equal(n.gateways, unrecorded.gateways) {
		t.Fatalf("a network no namespace names was changed: %+v", n)
	}
}

func TestAfterARebootAnotherUsersNetworkOnTheNumberMovesTheNamespace(t *testing.T) {
	w := newWorld(t)
	ns := w.mustCreate("dev", "198.51.100.1/24")
	w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
	w.netd.reboot()
	w.netd.set(ns.Network, fakeNetwork{owner: other})
	again, err := w.client.MakeNetwork(context.Background(), "dev")
	if err != nil || again.Network == ns.Network || !again.NetworkExists {
		t.Fatalf("made again: %+v, %v", again, err)
	}
	if _, ok := w.netd.vswitch(again.Network, 4000); !ok {
		t.Fatalf("the vSwitch was not made again on network %d", again.Network)
	}
}

func TestRemoveLeavesAnotherUsersNetworkOnTheNumber(t *testing.T) {
	w := newWorld(t)
	ns := w.mustCreate("dev", "198.51.100.1/24")
	w.netd.reboot()
	w.netd.set(ns.Network, fakeNetwork{owner: other})
	if err := w.client.RemoveNamespace(context.Background(), "dev"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if n, ok := w.netd.network(ns.Network); !ok || n.owner != other || len(w.list()) != 0 {
		t.Fatalf("after remove: the other user's network %+v %v, listed %+v", n, ok, w.list())
	}
}

func TestARefusedCreateLeavesNoRecord(t *testing.T) {
	w := newWorld(t)
	w.netd.refusal = &protocol.Error{Code: protocol.CodeRefused, Message: "8.8.8.1/24 is outside the private and documentation ranges"}
	_, err := w.create("dev", "8.8.8.1/24")
	if code(err) != protocol.CodeRefused || source(err) != protocol.SourceNetd || !strings.Contains(err.Error(), "the network daemon: 8.8.8.1/24 is outside") {
		t.Fatalf("a refused create: %v", err)
	}
	if listed := w.list(); len(listed) != 0 {
		t.Fatalf("a refused create left %+v", listed)
	}
}

func TestRefusesAGatewayWiderThanASlash20(t *testing.T) {
	w := newWorld(t)
	_, err := w.create("dev", "10.99.0.1/16")
	if code(err) != protocol.CodeRefused || !strings.Contains(err.Error(), "10.99.0.1/16 is wider than /20") {
		t.Fatalf("a /16 gateway: %v", err)
	}
	if listed := w.list(); len(listed) != 0 || w.netd.creates != 0 {
		t.Fatalf("a /16 gateway left %+v and sent %d creates", listed, w.netd.creates)
	}
	if _, err := w.create("dev", "10.99.0.1/20"); err != nil {
		t.Fatalf("a /20 gateway: %v", err)
	}
}

func TestARefusalKeepsACreatedNamespace(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.netd.reboot()
	w.netd.refusal = &protocol.Error{Code: protocol.CodeConflict, Message: "198.51.100.1/24 overlaps the route 198.51.100.0/24 on tun0"}
	if _, err := w.client.MakeNetwork(context.Background(), "dev"); code(err) != protocol.CodeConflict {
		t.Fatalf("a refused make: %v", err)
	}
	if listed := w.list(); len(listed) != 1 {
		t.Fatalf("a refused make of a created namespace forgot it: %+v", listed)
	}
}

func TestAFailureAfterMakingKeepsTheRecordToRemoveIt(t *testing.T) {
	w := newWorld(t)
	w.netd.failAfterMaking = true
	if _, err := w.create("dev", "198.51.100.1/24"); code(err) != protocol.CodeInternal {
		t.Fatalf("a failed create: %v", err)
	}
	listed := w.list()
	if len(listed) != 1 || listed[0].State != protocol.NamespaceCreating || !listed[0].NetworkExists {
		t.Fatalf("listed after a failed create: %+v", listed)
	}
	if err := w.client.RemoveNamespace(context.Background(), "dev"); err != nil {
		t.Fatal(err)
	}
	if len(w.netd.mine()) != 0 || len(w.list()) != 0 {
		t.Fatalf("left: networks %v, namespaces %+v", w.netd.mine(), w.list())
	}
}

func TestWithoutTheNetworkDaemonNothingIsRecorded(t *testing.T) {
	w := newWorld(t)
	w.stop()
	w.start(filepath.Join(w.dir, "missing.sock"))
	_, err := w.create("dev", "198.51.100.1/24")
	if code(err) != protocol.CodeUnavailable || source(err) != protocol.SourceNetd || !strings.Contains(err.Error(), "the network daemon is not installed") {
		t.Fatalf("a create without the network daemon: %v", err)
	}
	if listed := w.list(); len(listed) != 0 {
		t.Fatalf("a create without the network daemon left %+v", listed)
	}
}

func TestRefusesWhatIsNotANamespace(t *testing.T) {
	w := newWorld(t)
	for _, name := range []string{"Dev", "-dev", "dev-", "1dev", "dev_1", strings.Repeat("a", protocol.MaxNamespaceName+1)} {
		if _, err := w.create(name, "198.51.100.1/24"); code(err) != protocol.CodeInvalid {
			t.Errorf("name %q: %v", name, err)
		}
	}
	if _, err := w.create(strings.Repeat("a", protocol.MaxNamespaceName), "198.51.100.1/24"); err != nil {
		t.Errorf("the longest name: %v", err)
	}
	for _, gateways := range [][]string{{}, {"2001:db8::1/64"}, {"198.51.100.1/24", "198.51.100.200/25"}} {
		if _, err := w.create("gw", gateways...); code(err) != protocol.CodeInvalid {
			t.Errorf("gateways %v: %v", gateways, err)
		}
	}
	if w.netd.creates != 1 {
		t.Errorf("%d creates reached the network daemon, not 1", w.netd.creates)
	}
}

func TestRefusesARecordOfANewerSchema(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStore(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if _, err := OpenStore(context.Background(), dir); err == nil || !strings.Contains(err.Error(), "run a newer engine") {
		t.Fatalf("a record of a newer schema: %v", err)
	}
}

func TestOneEngineHoldsTheRecord(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	if _, err := OpenStore(context.Background(), filepath.Join(w.dir, "state")); err == nil || !strings.Contains(err.Error(), "another engine holds the record") {
		t.Fatalf("a second engine on the record: %v", err)
	}
	w.restart()
	if listed := w.list(); len(listed) != 1 {
		t.Fatalf("the next engine lists %+v", listed)
	}
}

func TestANetworkMadeForANamespaceRemovedMeanwhileIsRemoved(t *testing.T) {
	w := newWorld(t)
	w.netd.whileCreating = func() {
		if _, err := w.engine.store.db.Exec("DELETE FROM namespaces WHERE name = 'dev'"); err != nil {
			t.Error(err)
		}
	}
	if _, err := w.create("dev", "198.51.100.1/24"); code(err) != protocol.CodeConflict {
		t.Fatalf("a create whose record went: %v", err)
	}
	if mine := w.netd.mine(); len(mine) != 0 {
		t.Fatalf("networks no record names: %v", mine)
	}
}

func TestALeftoverBridgeIsFinishedOnItsNumber(t *testing.T) {
	w := newWorld(t)
	w.netd.leaveLeftover = true
	if _, err := w.create("dev", "198.51.100.1/24"); code(err) != protocol.CodeInternal {
		t.Fatalf("a create that left a bridge half made: %v", err)
	}
	ns, err := w.client.MakeNetwork(context.Background(), "dev")
	if err != nil || ns.Network != 0 || !ns.NetworkExists {
		t.Fatalf("made again: %+v, %v", ns, err)
	}
	if len(w.netd.mine()) != 1 {
		t.Fatalf("networks: %v", w.netd.mine())
	}
}

func TestRemoveKeepsTheNamespaceWhenTheNetworkDaemonFails(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.netd.removeFailure = &protocol.Error{Code: protocol.CodeInternal, Message: "nft: failed"}
	if err := w.client.RemoveNamespace(context.Background(), "dev"); code(err) != protocol.CodeInternal || !strings.Contains(err.Error(), "dev is kept") {
		t.Fatalf("a remove the network daemon failed: %v", err)
	}
	w.stop()
	w.start(filepath.Join(w.dir, "missing.sock"))
	err := w.client.RemoveNamespace(context.Background(), "dev")
	if code(err) != protocol.CodeUnavailable || source(err) != protocol.SourceNetd || !strings.Contains(err.Error(), "remove it again once the network daemon answers") {
		t.Fatalf("a remove without the network daemon: %v", err)
	}
	if listed := w.list(); len(listed) != 1 {
		t.Fatalf("a failed remove forgot the namespace: %+v", listed)
	}
}

func TestEveryNumberTaken(t *testing.T) {
	w := newWorld(t)
	for network := 0; network <= protocol.MaxNetworkID; network++ {
		w.netd.set(network, fakeNetwork{owner: other})
	}
	if _, err := w.create("dev", "198.51.100.1/24"); code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), "every network number") {
		t.Fatalf("a create with every number taken: %v", err)
	}
	if listed := w.list(); len(listed) != 0 {
		t.Fatalf("listed: %+v", listed)
	}
}

func TestTheRecordIsTheUsersAlone(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	for path, want := range map[string]os.FileMode{dir: 0o700, filepath.Join(dir, "engine.db"): 0o600} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v, %v; want %v", path, info.Mode().Perm(), err, want)
		}
	}
}

func TestANamespaceWithoutGatewaysIsListed(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	if _, err := w.engine.store.db.Exec("DELETE FROM gateways"); err != nil {
		t.Fatal(err)
	}
	if listed := w.list(); len(listed) != 1 || listed[0].Name != "dev" || len(listed[0].Gateways) != 0 {
		t.Fatalf("listed: %+v", listed)
	}
}

func TestUnknownRequestsAnswerJSON(t *testing.T) {
	w := newWorld(t)
	version, err := w.client.Version(context.Background())
	if err != nil || version.Protocol != protocol.ProtocolVersion || version.Engine == "" {
		t.Fatalf("version: %+v, %v", version, err)
	}
	client := protocol.NewNetClient(filepath.Join(w.dir, "engine.sock"))
	for _, request := range []func() error{
		func() error { _, err := client.CreateUplink(context.Background(), 1, 1); return err },
		func() error { return client.RemoveNetwork(context.Background(), 1) },
	} {
		if err := request(); code(err) != protocol.CodeNotFound || !strings.Contains(err.Error(), "the engine has no request") {
			t.Errorf("an unknown request: %v", err)
		}
	}
}
