// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"database/sql"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
)

// filledStore is a record of several namespaces, servers and vSwitches, with gateways, drives, keys and attachments.
func filledStore(t *testing.T) *Store {
	t.Helper()
	ctx := context.Background()
	store, err := OpenStore(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	server := func(id, namespace, name string, host int, address string, keys ...string) serverRecord {
		return serverRecord{ID: id, Host: host, State: protocol.ServerCreated, Spec: protocol.ServerSpec{
			Namespace: namespace, Name: name, Image: "/images/" + id + ".raw", MemoryMiB: 1024 * (host + 1), CPUs: host + 1,
			MAC: "52:54:00:00:00:0" + id[len(id)-1:], Address: netip.MustParseAddr(address), Resolver: netip.MustParseAddr("1.1.1.1"),
			Drives: []protocol.Drive{
				{Type: protocol.DriveNVMe, CapacityGiB: 20, Model: "first", Serial: id + "-0"},
				{Type: protocol.DriveHDD, CapacityGiB: 100, Model: "second", Serial: id + "-1"},
			},
			SSHKeys: keys,
		}}
	}
	vswitch := func(id, namespace, name string, vlan int, gateways ...string) vswitchRecord {
		v := vswitchRecord{ID: id, State: protocol.VSwitchCreated, Spec: protocol.ProviderVSwitchSpec{Namespace: namespace, Name: name, VLAN: vlan}}
		for _, g := range gateways {
			v.Spec.Gateways = append(v.Spec.Gateways, netip.MustParsePrefix(g))
		}
		return v
	}
	err = store.inTx(ctx, func(tx storeTx) error {
		for _, ns := range []namespaceRecord{
			{Name: "prod", Network: 2, State: protocol.NamespaceCreated, Gateways: []netip.Prefix{
				netip.MustParsePrefix("203.0.113.1/24"), netip.MustParsePrefix("198.51.100.1/25")}},
			{Name: "dev", Network: 0, State: protocol.NamespaceCreated, Gateways: []netip.Prefix{netip.MustParsePrefix("198.51.100.129/25")}},
			{Name: "empty", Network: 1, State: protocol.NamespaceCreating},
		} {
			if err := tx.insertNamespace(ctx, ns); err != nil {
				return err
			}
		}
		for _, s := range []serverRecord{
			server("srv-0003", "prod", "db", 1, "203.0.113.10", "ssh-ed25519 AAAA b", "ssh-ed25519 AAAA a"),
			server("srv-0001", "dev", "", 0, "198.51.100.130"),
			server("srv-0002", "prod", "web", 2, "203.0.113.11", "ssh-ed25519 AAAA c"),
		} {
			if err := tx.insertServer(ctx, s); err != nil {
				return err
			}
		}
		for _, v := range []vswitchRecord{
			vswitch("vsw-0002", "prod", "back", 4001, "192.0.2.129/26", "192.0.2.1/25"),
			vswitch("vsw-0001", "dev", "", 4000),
			vswitch("vsw-0003", "prod", "", 4002, "192.0.2.193/27"),
		} {
			if err := tx.insertVSwitch(ctx, v); err != nil {
				return err
			}
		}
		for _, a := range [][2]string{{"vsw-0002", "srv-0003"}, {"vsw-0002", "srv-0002"}, {"vsw-0003", "srv-0003"}} {
			if _, err := tx.attach(ctx, a[0], a[1]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// eachReader runs check on the store's reads outside a transaction and inside one.
func eachReader(t *testing.T, store *Store, check func(t *testing.T, r reader)) {
	t.Run("outside a transaction", func(t *testing.T) { check(t, store.reader) })
	t.Run("in a transaction", func(t *testing.T) {
		err := store.inTx(context.Background(), func(tx storeTx) error {
			check(t, tx.reader)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

func TestANamespaceReadByNameIsItsRowOfEveryNamespace(t *testing.T) {
	eachReader(t, filledStore(t), func(t *testing.T, r reader) {
		ctx := context.Background()
		every, err := r.namespaces(ctx)
		if err != nil || len(every) != 3 || len(every[2].Gateways) != 2 || every[2].Gateways[0] != netip.MustParsePrefix("203.0.113.1/24") {
			t.Fatalf("namespaces: %+v, %v", every, err)
		}
		for _, want := range every {
			got, found, err := r.namespace(ctx, want.Name)
			if err != nil || !found || !reflect.DeepEqual(got, want) {
				t.Fatalf("namespace %s: %+v, %v, %v; every namespace holds %+v", want.Name, got, found, err, want)
			}
		}
		if got, found, err := r.namespace(ctx, "staging"); err != nil || found || !reflect.DeepEqual(got, namespaceRecord{}) {
			t.Fatalf("a namespace not recorded: %+v, %v, %v", got, found, err)
		}
	})
}

func TestAServerReadByIDIsItsRowOfEveryServer(t *testing.T) {
	eachReader(t, filledStore(t), func(t *testing.T, r reader) {
		ctx := context.Background()
		every, err := r.servers(ctx, "")
		if err != nil || len(every) != 3 || len(every[2].Spec.Drives) != 2 || !reflect.DeepEqual(every[2].Spec.SSHKeys, []string{"ssh-ed25519 AAAA b", "ssh-ed25519 AAAA a"}) {
			t.Fatalf("servers: %+v, %v", every, err)
		}
		for _, want := range every {
			got, found, err := r.server(ctx, want.ID)
			if err != nil || !found || !reflect.DeepEqual(got, want) {
				t.Fatalf("server %s: %+v, %v, %v; every server holds %+v", want.ID, got, found, err, want)
			}
		}
		if got, found, err := r.server(ctx, "srv-0009"); err != nil || found || !reflect.DeepEqual(got, serverRecord{}) {
			t.Fatalf("a server not recorded: %+v, %v, %v", got, found, err)
		}
	})
}

func TestAVSwitchReadByIDIsItsRowOfEveryVSwitch(t *testing.T) {
	eachReader(t, filledStore(t), func(t *testing.T, r reader) {
		ctx := context.Background()
		every, err := r.vswitches(ctx, "")
		if err != nil || len(every) != 3 || len(every[1].Spec.Gateways) != 2 || !reflect.DeepEqual(every[1].Servers, []string{"srv-0002", "srv-0003"}) {
			t.Fatalf("vSwitches: %+v, %v", every, err)
		}
		for _, want := range every {
			got, found, err := r.vswitch(ctx, want.ID)
			if err != nil || !found || !reflect.DeepEqual(got, want) {
				t.Fatalf("vSwitch %s: %+v, %v, %v; every vSwitch holds %+v", want.ID, got, found, err, want)
			}
		}
		if got, found, err := r.vswitch(ctx, "vsw-0009"); err != nil || found || !reflect.DeepEqual(got, vswitchRecord{}) {
			t.Fatalf("a vSwitch not recorded: %+v, %v, %v", got, found, err)
		}
	})
}

func TestATransactionWhoseBodyPanicsLeavesTheStoreUsable(t *testing.T) {
	store := filledStore(t)
	ctx := context.Background()
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("the panic did not reach inTx's caller")
			}
		}()
		_ = store.inTx(ctx, func(tx storeTx) error {
			if err := tx.removeNamespace(ctx, "empty"); err != nil {
				return err
			}
			panic("the body failed")
		})
	}()
	read, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, found, err := store.namespace(read, "empty"); err != nil || !found {
		t.Fatalf("after the panic: found %v, %v", found, err)
	}
	err := store.inTx(read, func(tx storeTx) error { return tx.removeNamespace(read, "empty") })
	if _, found, _ := store.namespace(read, "empty"); err != nil || found {
		t.Fatalf("a transaction after the panic: %v, still found %v", err, found)
	}
}

func TestTheRecordIsTheUsersAloneWhateverTheUmask(t *testing.T) {
	old := syscall.Umask(0)
	defer syscall.Umask(old)
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "state")
	store, err := OpenStore(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.inTx(ctx, func(tx storeTx) error {
		if err := tx.insertNamespace(ctx, namespaceRecord{Name: "dev", Network: 0, Gateways: []netip.Prefix{netip.MustParsePrefix("198.51.100.1/24")}, State: protocol.NamespaceCreated}); err != nil {
			return err
		}
		return tx.insertService(ctx, serviceRecord{Namespace: "dev", Kind: protocol.ServiceDNS, Secret: "c2VjcmV0"})
	}); err != nil {
		t.Fatal(err)
	}
	for path, mode := range map[string]os.FileMode{
		dir:                                 os.ModeDir | 0o700,
		filepath.Join(dir, "engine.db"):     0o600,
		filepath.Join(dir, "engine.db-wal"): 0o600,
		filepath.Join(dir, "engine.db-shm"): 0o600,
		filepath.Join(dir, "engine.lock"):   0o600,
	} {
		info, err := os.Stat(path)
		if err != nil {
			t.Errorf("%s: %v", path, err)
		} else if info.Mode() != mode {
			t.Errorf("%s has mode %v, want %v", path, info.Mode(), mode)
		}
	}
}

func TestARecordFromBeforeTheNamesMovedKeepsItsServicesWithoutTheirZonesAndCertificates(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "engine.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	statements := append(slices.Clone(migrations[:7]),
		"PRAGMA user_version = 7",
		"INSERT INTO namespaces (name, network, state) VALUES ('dev', 0, 'created')",
		"INSERT INTO services (namespace, kind, secret) VALUES ('dev', 'dns', 'ZG5z')",
		"INSERT INTO services (namespace, kind, secret, failed) VALUES ('dev', 'git', 'Z2l0', 1)",
		"INSERT INTO services (namespace, kind, secret, ca_certificate) VALUES ('dev', 'acme', 'YWNtZQ==', x'01')",
		"INSERT INTO zones (zone, namespace, kind) VALUES ('dev.internal', 'dev', 'dns')",
		"INSERT INTO repositories (namespace, kind, name, state) VALUES ('dev', 'git', 'app', 'removing')",
		"INSERT INTO git_keys (namespace, kind, name, key, access) VALUES ('dev', 'git', 'me', 'ssh-ed25519 AAAA', 'write')",
		"INSERT INTO certificates (namespace, kind, key, chain) VALUES ('dev', 'git', x'02', x'03')")
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	want := []serviceRecord{{Namespace: "dev", Kind: protocol.ServiceACME, Secret: "YWNtZQ==", CACertificate: []byte{1}},
		{Namespace: "dev", Kind: protocol.ServiceDNS, Secret: "ZG5z"},
		{Namespace: "dev", Kind: protocol.ServiceGit, Secret: "Z2l0", Failed: true}}
	if services, err := store.services(ctx, "dev"); err != nil || !reflect.DeepEqual(services, want) {
		t.Errorf("the services after the migration: %+v, %v", services, err)
	}
	if repositories, err := store.repositories(ctx, "dev"); err != nil || !slices.Equal(repositories, []repositoryRecord{{"app", repositoryRemoving}}) {
		t.Errorf("the repositories after the migration: %v, %v", repositories, err)
	}
	if keys, err := store.gitKeys(ctx, "dev"); err != nil || !slices.Equal(keys, []gitKeyRecord{{"me", "ssh-ed25519 AAAA", protocol.GitWrite}}) {
		t.Errorf("the Git keys after the migration: %v, %v", keys, err)
	}
	if certificate, found, err := store.certificate(ctx, "dev", protocol.ServiceGit); err != nil || found {
		t.Errorf("the certificate for a name from before: %+v, %v", certificate, err)
	}
}

func TestARecordFromBeforeTheACMEServiceKeepsItsServices(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "engine.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	statements := append(slices.Clone(migrations[:6]),
		"PRAGMA user_version = 6",
		"INSERT INTO namespaces (name, network, state) VALUES ('dev', 0, 'created')",
		"INSERT INTO services (namespace, kind, secret) VALUES ('dev', 'dns', 'ZG5z')",
		"INSERT INTO services (namespace, kind, secret, failed) VALUES ('dev', 'git', 'Z2l0', 1)",
		"INSERT INTO zones (zone, namespace, kind) VALUES ('dev.internal', 'dev', 'dns')",
		"INSERT INTO repositories (namespace, kind, name, state) VALUES ('dev', 'git', 'app', 'removing')",
		"INSERT INTO git_keys (namespace, kind, name, key, access) VALUES ('dev', 'git', 'me', 'ssh-ed25519 AAAA', 'write')")
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	want := []serviceRecord{{Namespace: "dev", Kind: protocol.ServiceDNS, Secret: "ZG5z"},
		{Namespace: "dev", Kind: protocol.ServiceGit, Secret: "Z2l0", Failed: true}}
	if services, err := store.services(ctx, "dev"); err != nil || !reflect.DeepEqual(services, want) {
		t.Errorf("the services after the migration: %+v, %v", services, err)
	}
	if repositories, err := store.repositories(ctx, "dev"); err != nil || !slices.Equal(repositories, []repositoryRecord{{"app", repositoryRemoving}}) {
		t.Errorf("the repositories after the migration: %v, %v", repositories, err)
	}
	if keys, err := store.gitKeys(ctx, "dev"); err != nil || !slices.Equal(keys, []gitKeyRecord{{"me", "ssh-ed25519 AAAA", protocol.GitWrite}}) {
		t.Errorf("the Git keys after the migration: %v, %v", keys, err)
	}
}

func TestARecordFromBeforeTheGitServiceKeepsItsDNSServices(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(dir, "engine.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	statements := append(slices.Clone(migrations[:4]),
		"PRAGMA user_version = 4",
		"INSERT INTO namespaces (name, network, state) VALUES ('dev', 0, 'created')",
		"INSERT INTO services (namespace, kind, tsig_secret) VALUES ('dev', 'dns', 'c2VjcmV0')",
		"INSERT INTO zones (zone, namespace, kind) VALUES ('dev.internal', 'dev', 'dns'), ('b.internal', 'dev', 'dns')")
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	rec, found, err := store.service(ctx, "dev", protocol.ServiceDNS)
	if err != nil || !found || rec.Secret != "c2VjcmV0" || len(rec.Zones) != 0 {
		t.Fatalf("the DNS service after the migration: %+v, %t, %v", rec, found, err)
	}
	err = store.inTx(ctx, func(tx storeTx) error {
		if err := tx.insertService(ctx, serviceRecord{Namespace: "dev", Kind: protocol.ServiceGit, Secret: newAdminSeed()}); err != nil {
			return err
		}
		return tx.putRepository(ctx, "dev", "app", repositoryAdded)
	})
	if err != nil {
		t.Fatalf("a Git service in the migrated record: %v", err)
	}

}

func TestANamespaceFromBeforeTheNamesMovedComesUpUnderItsSuffix(t *testing.T) {
	w := newWorld(t)
	w.mustCreate("dev", "198.51.100.1/24")
	w.startS3("dev")
	w.startGit("dev")
	w.mustRepo("dev", "app")
	key := w.showDNS("dev").Key.Secret
	w.stop()
	db, err := sql.Open("sqlite", filepath.Join(w.dir, "state", "engine.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"DROP TABLE oidc_users",
		"ALTER TABLE services ADD COLUMN named_in TEXT",
		"UPDATE services SET named_in = 'dev.internal' WHERE kind = 's3'",
		"INSERT INTO zones (zone, namespace, kind) VALUES ('dev.internal', 'dev', 'dns')",
		fmt.Sprintf("PRAGMA user_version = %d", len(migrations)-2),
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	w.start(w.netSock)
	if _, err := w.client.AddZone(ctxTests, "dev", "lab"); code(err) != protocol.CodeConflict || !strings.Contains(err.Error(), "autark8s-dev namespace up dev") {
		t.Errorf("a zone added before the namespace is up: %v", err)
	}
	ns, err := w.client.MakeNetwork(ctxTests, "dev")
	if err != nil {
		t.Fatal(err)
	}
	w.routesToDNS(ns.Network)
	if zones, err := w.client.Zones(ctxTests, "dev"); err != nil || !slices.Equal(zones, []string{devSuffix}) {
		t.Errorf("zones %v, %v", zones, err)
	}
	if s := w.showS3("dev"); s.State != protocol.ServiceRunning || s.Endpoint != "https://s3."+devSuffix+":9000" || s.CertificateEnds == nil {
		t.Errorf("the S3 service: %+v", s)
	}
	if repositories, err := w.client.Repositories(ctxTests, "dev"); err != nil || len(repositories) != 1 || repositories[0].Name != "app" {
		t.Errorf("the repositories: %v, %v", repositories, err)
	}
	if w.showDNS("dev").Key.Secret != key {
		t.Error("the namespace lost its key")
	}
}
