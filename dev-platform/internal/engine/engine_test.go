// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/internal/iproute"
	"github.com/a-h-i/autark8s/dev-platform/protocol"
	_ "modernc.org/sqlite"
)

func TestCreateListRemove(t *testing.T) {
	w := newWorld(t)
	ns := w.mustCreate("dev", "198.51.100.1/24", "203.0.113.1/28")
	if ns.State != protocol.NamespaceCreated || !ns.NetworkExists {
		t.Fatalf("created: %+v", ns)
	}
	gateways := prefixes("198.51.100.1/24", "203.0.113.1/28")
	link, _ := w.netd.link("dev")
	if inside := w.insides.read("dev"); !inside.connected || !slices.Equal(inside.gateways, gateways) || !slices.Equal(link.Gateways, gateways) {
		t.Fatalf("inside is %+v, and the workstation is led to %v", inside, link.Gateways)
	}
	listed := w.list()
	if len(listed) != 1 || listed[0].Name != "dev" || !listed[0].NetworkExists ||
		!slices.Equal(listed[0].Gateways, ns.Gateways) {
		t.Fatalf("listed: %+v", listed)
	}
	for range 2 {
		if err := w.client.RemoveNamespace(context.Background(), "dev"); err != nil {
			t.Fatalf("remove: %v", err)
		}
	}
	if len(w.list()) != 0 || len(w.insides.names()) != 0 || len(w.netd.links) != 0 {
		t.Fatalf("left after remove: %+v, networks %v, links %v", w.list(), w.insides.names(), w.netd.links)
	}
}

func TestTwoNamespacesSideBySide(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("a", "198.51.100.1/24")
	w.mustCreate("b", "203.0.113.1/24")
	if err := w.client.RemoveNamespace(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	listed := w.list()
	if len(listed) != 1 || listed[0].Name != "b" || !listed[0].NetworkExists {
		t.Fatalf("listed after removing a: %+v", listed)
	}
	if held := w.insides.names(); !slices.Equal(held, []string{"b"}) {
		t.Fatalf("networks after removing a: %v", held)
	}
}

func TestRefusesARangeAnotherNamespaceHolds(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("a", "198.51.100.1/24")
	_, err := w.create("b", "203.0.113.1/24", "198.51.100.129/25")
	if code(err) != protocol.CodeConflict || source(err) != protocol.SourceEngine || !strings.Contains(err.Error(), "namespace a holds") {
		t.Fatalf("an overlap: %v", err)
	}
	if listed := w.list(); len(listed) != 1 || w.netd.requests != 1 {
		t.Fatalf("after the refusal: %+v, %d requests sent", listed, w.netd.requests)
	}
}

func TestRepeatedCreateIsSafe(t *testing.T) {
	w := newWorld(t)
	first := w.mustCreate("dev", "198.51.100.1/24", "203.0.113.1/28")
	again := w.mustCreate("dev", "203.0.113.1/28", "198.51.100.1/24")
	if len(again.Gateways) != 2 {
		t.Fatalf("the repeat answers %+v", again)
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
			w.netd.setStall(true)
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			if _, err := w.engine.Create(ctx, "dev", protocol.NamespaceSpec{Gateways: prefixes("198.51.100.1/24")}); err == nil {
				t.Fatal("a create the network daemon never answered succeeded")
			}
			w.restart()
			w.netd.setStall(false)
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
			if err != nil || ns.State != protocol.NamespaceCreated || !ns.NetworkExists {
				t.Fatalf("finished: %+v, %v", ns, err)
			}
		})
	}
}

func TestANewEngineSeesTheRecord(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("a", "198.51.100.1/24")
	w.mustCreate("b", "203.0.113.1/24")
	w.restart()
	listed := w.list()
	if len(listed) != 2 || listed[0].Name != "a" || listed[1].Name != "b" {
		t.Fatalf("the new engine lists %+v", listed)
	}
	_, err := w.create("c", "198.51.100.1/24")
	if code(err) != protocol.CodeConflict {
		t.Fatalf("the new engine let a range a holds be taken: %v", err)
	}
}

func TestAfterARebootTheNetworkIsDownUntilMadeAgain(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.insides.reboot()
	w.restart()
	listed := w.list()
	if len(listed) != 1 || listed[0].NetworkExists || listed[0].State != protocol.NamespaceCreated {
		t.Fatalf("listed after a reboot: %+v", listed)
	}
	for range 2 {
		again, err := w.client.MakeNetwork(context.Background(), "dev")
		if err != nil || !again.NetworkExists {
			t.Fatalf("made again: %+v, %v", again, err)
		}
	}
	if _, err := w.client.MakeNetwork(context.Background(), "nope"); code(err) != protocol.CodeNotFound {
		t.Fatalf("making the network of no namespace: %v", err)
	}
}

func TestARefusedCreateLeavesNoRecord(t *testing.T) {
	w := newWorld(t)
	w.netd.refuse(&protocol.Error{Code: protocol.CodeRefused, Message: "8.8.8.1/24 is outside the private and documentation ranges"})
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
	if listed := w.list(); len(listed) != 0 || w.netd.requests != 0 {
		t.Fatalf("a /16 gateway left %+v and sent %d creates", listed, w.netd.requests)
	}
	if _, err := w.create("dev", "10.99.0.1/20"); err != nil {
		t.Fatalf("a /20 gateway: %v", err)
	}
}

func TestARefusalKeepsACreatedNamespace(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.insides.reboot()
	w.netd.refuse(&protocol.Error{Code: protocol.CodeConflict, Message: "198.51.100.1/24 overlaps the route 198.51.100.0/24 on tun0"})
	if _, err := w.client.MakeNetwork(context.Background(), "dev"); code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), "overlaps the route 198.51.100.0/24 on tun0") {
		t.Fatalf("a refused make: %v", err)
	}
	if listed := w.list(); len(listed) != 1 {
		t.Fatalf("a refused make of a created namespace forgot it: %+v", listed)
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
	for _, gateways := range [][]string{{"2001:db8::1/64"}, {"198.51.100.1/24", "198.51.100.200/25"}} {
		if _, err := w.create("gw", gateways...); code(err) != protocol.CodeInvalid {
			t.Errorf("gateways %v: %v", gateways, err)
		}
	}
	if w.netd.requests != 1 {
		t.Errorf("%d creates reached the network daemon, not 1", w.netd.requests)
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
	w.netd.whileMaking = func() {
		if _, err := w.engine.store.db.Exec("DELETE FROM namespaces WHERE name = 'dev'"); err != nil {
			t.Error(err)
		}
	}
	if _, err := w.create("dev", "198.51.100.1/24"); code(err) != protocol.CodeConflict {
		t.Fatalf("a create whose record went: %v", err)
	}
	if held := w.insides.names(); len(held) != 0 {
		t.Fatalf("networks no record names: %v", held)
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
		func() error { return client.RemoveLink(context.Background(), "dev") },
		func() error { return client.UntrustRoot(context.Background()) },
	} {
		if err := request(); code(err) != protocol.CodeNotFound || !strings.Contains(err.Error(), "the engine has no request") {
			t.Errorf("an unknown request: %v", err)
		}
	}
}

func TestACreateThatFailsLeavesNothing(t *testing.T) {
	for _, step := range []string{"Hold", "SetBridge", "link", "Connect"} {
		t.Run(step, func(t *testing.T) {
			w := newWorld(t)
			if w.netd.failAfterMaking = step == "link"; step != "link" {
				w.insides.failNext(step)
			}
			if _, err := w.create("dev", "198.51.100.1/24"); code(err) != protocol.CodeInternal {
				t.Fatalf("a failed create: %v", err)
			}
			w.assertNoNamespace("dev")
		})
	}
}

func TestANetworkThatCannotBeMadeAgainIsDownWhole(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.insides.reboot()
	w.insides.failNext("Connect")
	if _, err := w.client.MakeNetwork(context.Background(), "dev"); code(err) != protocol.CodeInternal {
		t.Fatalf("a failed make: %v", err)
	}
	if listed := w.list(); len(listed) != 1 || listed[0].NetworkExists || len(w.insides.names()) != 0 {
		t.Fatalf("after the failure: %+v, networks %v", listed, w.insides.names())
	}
	if ns, err := w.client.MakeNetwork(context.Background(), "dev"); err != nil || !ns.NetworkExists {
		t.Fatalf("made again: %+v, %v", ns, err)
	}
}

func TestANamespaceWhoseLinkWentIsDownUntilMadeAgain(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.netd.drop("dev")
	if listed := w.list(); listed[0].NetworkExists {
		t.Fatal("a namespace the workstation has no link to is up")
	}
	if ns, err := w.client.MakeNetwork(context.Background(), "dev"); err != nil || !ns.NetworkExists {
		t.Fatalf("made again: %+v, %v", ns, err)
	}
}

func TestAutomaticGatewaySkipsRecordsAndRoutes(t *testing.T) {
	w := newWorld(t)
	w.engine.uid = 0
	w.mustCreate("other", "192.0.2.1/28")
	w.mustVSwitch("other", "lan", 4000, "192.0.2.17/28")
	w.insides.reboot()
	w.netd.routes = []iproute.Route{{Dst: prefixes("192.0.2.32/28")[0], Dev: "a8s0"}}
	ns := w.mustCreate("dev")
	if !slices.Equal(ns.Gateways, prefixes("192.0.2.49/28")) {
		t.Fatalf("gateways %v", ns.Gateways)
	}
	w.netd.routes = nil
	if again := w.mustCreate("dev"); !slices.Equal(again.Gateways, ns.Gateways) {
		t.Fatalf("retry chose %v", again.Gateways)
	}
}

func TestAutomaticGatewayExhausted(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("other", "192.0.2.1/24", "198.51.100.1/24", "203.0.113.1/24")
	if _, err := w.create("dev"); code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), "--gateway") || len(w.list()) != 1 {
		t.Fatalf("exhausted pool: %v", err)
	}
}

func TestAutomaticGatewaysForConcurrentCreates(t *testing.T) {
	w := newWorld(t)
	results := make(chan error, 2)
	for _, name := range []string{"one", "two"} {
		go func() { _, err := w.create(name); results <- err }()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	if ns := w.list(); len(ns) != 2 || ns[0].Gateways[0].Overlaps(ns[1].Gateways[0]) {
		t.Fatalf("concurrent creates: %+v", ns)
	}
}

func TestAutomaticGatewayRefusedAfterSelection(t *testing.T) {
	w := newWorld(t)
	w.engine.uid = 0
	const conflict = "192.0.2.1/28 overlaps the route 192.0.2.0/28 on tun0"
	w.netd.refuse(&protocol.Error{Code: protocol.CodeConflict, Message: conflict}, "192.0.2.1/28")
	if _, err := w.create("dev"); code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), conflict) || len(w.list()) != 0 {
		t.Fatalf("route taken during create: %v", err)
	}
}

func TestAutomaticGatewaysSpreadUsersAcrossThePoolAndWrap(t *testing.T) {
	first := newWorld(t)
	first.engine.uid = 1027
	second := newWorld(t)
	second.engine.uid = 1028
	for _, name := range []string{"one", "two"} {
		first.mustCreate(name)
		second.mustCreate(name)
	}
	for _, a := range first.list() {
		for _, b := range second.list() {
			if a.Gateways[0].Overlaps(b.Gateways[0]) {
				t.Fatalf("both users got %s", a.Gateways[0])
			}
		}
	}
}

func TestOnlyRepeatedRemovalReportsNothingRemoved(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	count := 0
	client := w.client.OnNothingRemoved(func() { count++ })
	for i := 0; i < 2; i++ {
		if err := client.RemoveNamespace(t.Context(), "dev"); err != nil || count != i {
			t.Fatalf("removal %d: %v, %d notices", i, err, count)
		}
	}
}

func TestAbsentRemovalNotices(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	missing := 0
	c := w.client.OnNothingRemoved(func() { missing++ })
	w.mustCreate("dev", "198.51.100.1/24")
	w.startGit("dev")
	w.startS3("dev")
	w.startOIDC("dev")
	v := w.mustVSwitch("dev", "", 4000, "192.0.2.1/25")
	s := w.mustServer(w.spec("dev", "web", "198.51.100.10"))
	for _, tc := range []struct {
		name   string
		remove func() error
	}{
		{"namespace", func() error { return c.RemoveNamespace(ctx, "absent") }},
		{"server", func() error { return c.RemoveServer(ctx, "srv-abcd") }},
		{"vSwitch", func() error { return c.RemoveVSwitch(ctx, "vsw-abcd") }},
		{"vSwitch attachment", func() error { _, err := c.Detach(ctx, v.ID, s.ID); return err }},
		{"detached vSwitch attachment", func() error {
			w.mustAttach(v.ID, s.ID)
			if _, err := c.Detach(ctx, v.ID, s.ID); err != nil || missing != 0 {
				return fmt.Errorf("detaching an attached server: %v, %d notices", err, missing)
			}
			_, err := c.Detach(ctx, v.ID, s.ID)
			return err
		}},
		{"service", func() error { return c.RemoveService(ctx, "dev", protocol.ServiceRegistry) }},
		{"zone", func() error { _, err := c.RemoveZone(ctx, "dev", "absent"); return err }},
		{"repository", func() error { _, err := c.RemoveRepository(ctx, "dev", "absent"); return err }},
		{"Git key", func() error { _, err := c.RemoveGitKey(ctx, "dev", "absent"); return err }},
		{"user", func() error { _, err := c.RemoveUser(ctx, "dev", "absent"); return err }},
		{"bucket", func() error { _, err := c.RemoveBucket(ctx, "dev", "absent"); return err }},
		{"CA", func() error {
			if err := w.client.RemoveNamespace(ctx, "dev"); err != nil {
				return err
			}
			if err := w.client.RemoveCA(ctx); err != nil {
				return err
			}
			return c.RemoveCA(ctx)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			missing = 0
			if err := tc.remove(); err != nil || missing != 1 {
				t.Fatalf("%v, %d notices", err, missing)
			}
		})
	}
}
