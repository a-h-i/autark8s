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
	"os"
	"path/filepath"
	"syscall"

	"github.com/a-h-i/autark8s/dev-platform/protocol"
	_ "modernc.org/sqlite"
)

// migrations bring the record's schema from version i to i+1; the schema's version is the count applied.
var migrations = []string{
	`CREATE TABLE namespaces (
		name    TEXT PRIMARY KEY,
		network INTEGER NOT NULL UNIQUE CHECK (network BETWEEN 0 AND 99),
		state   TEXT NOT NULL CHECK (state IN ('creating', 'created'))
	) STRICT;
	CREATE TABLE gateways (
		namespace TEXT NOT NULL REFERENCES namespaces (name) ON DELETE CASCADE,
		gateway   TEXT NOT NULL,
		PRIMARY KEY (namespace, gateway)
	) STRICT;`,
	`CREATE TABLE servers (
		id         TEXT PRIMARY KEY,
		namespace  TEXT NOT NULL REFERENCES namespaces (name),
		name       TEXT,
		host       INTEGER NOT NULL CHECK (host BETWEEN 0 AND 999),
		image      TEXT NOT NULL,
		memory_mib INTEGER NOT NULL,
		cpus       INTEGER NOT NULL,
		mac        TEXT NOT NULL,
		address    TEXT NOT NULL,
		resolver   TEXT NOT NULL,
		state      TEXT NOT NULL CHECK (state IN ('creating', 'created', 'removing')),
		UNIQUE (namespace, name),
		UNIQUE (namespace, host),
		UNIQUE (namespace, address),
		UNIQUE (namespace, mac)
	) STRICT;
	CREATE TABLE drives (
		server       TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
		position     INTEGER NOT NULL,
		type         TEXT NOT NULL CHECK (type IN ('nvme', 'ssd', 'hdd')),
		capacity_gib INTEGER NOT NULL,
		model        TEXT NOT NULL,
		serial       TEXT NOT NULL,
		PRIMARY KEY (server, position)
	) STRICT;
	CREATE TABLE ssh_keys (
		server   TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
		position INTEGER NOT NULL,
		key      TEXT NOT NULL,
		PRIMARY KEY (server, position)
	) STRICT;`,
	`CREATE TABLE vswitches (
		id        TEXT PRIMARY KEY,
		namespace TEXT NOT NULL REFERENCES namespaces (name),
		name      TEXT,
		vlan      INTEGER NOT NULL CHECK (vlan BETWEEN 4000 AND 4091),
		state     TEXT NOT NULL CHECK (state IN ('creating', 'created', 'removing')),
		UNIQUE (namespace, vlan),
		UNIQUE (namespace, name)
	) STRICT;
	CREATE TABLE vswitch_gateways (
		vswitch TEXT NOT NULL REFERENCES vswitches (id) ON DELETE CASCADE,
		gateway TEXT NOT NULL,
		PRIMARY KEY (vswitch, gateway)
	) STRICT;
	CREATE TABLE attachments (
		vswitch TEXT NOT NULL REFERENCES vswitches (id) ON DELETE CASCADE,
		server  TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
		PRIMARY KEY (vswitch, server)
	) STRICT;`,
}

// Store is the engine's record, in one SQLite file, open to one engine at a time.
type Store struct {
	db   *sql.DB
	lock *os.File
}

// StateDir is the folder of the engine's record: $XDG_STATE_HOME/autark8s-dev, by default ~/.local/state/autark8s-dev.
func StateDir() (string, error) {
	if state := os.Getenv("XDG_STATE_HOME"); state != "" {
		return filepath.Join(state, "autark8s-dev"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "autark8s-dev"), nil
}

// OpenStore opens the record in a folder, making both when missing, and brings its schema to this engine's version.
// It fails while another engine holds the record.
func OpenStore(ctx context.Context, dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "engine.lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("another engine holds the record in %s: stop it first (systemctl --user stop autark8s-dev-engined.service)", dir)
		}
		return nil, err
	}
	path := filepath.Join(dir, "engine.db")
	// SQLite gives its journal files the mode of the database file.
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err == nil {
		err = file.Close()
	}
	if err != nil {
		_ = lock.Close()
		return nil, err
	}
	db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_txlock=immediate")
	if err != nil {
		_ = lock.Close()
		return nil, err
	}
	db.SetMaxOpenConns(1)
	store := &Store{db: db, lock: lock}
	if err := store.migrate(ctx); err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("the record %s: %w", path, err)
	}
	return store, nil
}

// Close closes the record, and lets another engine open it.
func (s *Store) Close() error {
	return errors.Join(s.db.Close(), s.lock.Close())
}

// migrate applies the migrations the record lacks, each in a transaction that reads the version it starts from.
func (s *Store) migrate(ctx context.Context) error {
	for {
		done := false
		err := s.inTx(ctx, func(tx *sql.Tx) error {
			var version int
			if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
				return err
			}
			if version > len(migrations) {
				return fmt.Errorf("its schema is version %d, and this engine knows up to %d: run a newer engine", version, len(migrations))
			}
			if done = version == len(migrations); done {
				return nil
			}
			if _, err := tx.ExecContext(ctx, migrations[version]); err != nil {
				return fmt.Errorf("migrating its schema to version %d: %w", version+1, err)
			}
			_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", version+1))
			return err
		})
		if err != nil || done {
			return err
		}
	}
}

// inTx runs fn in one transaction, and commits it when fn returns no error.
func (s *Store) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// record is a namespace as the store holds it.
type record struct {
	Name     string
	Network  int
	Gateways []netip.Prefix
	State    protocol.NamespaceState
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// all reads every namespace, by name.
func all(ctx context.Context, q querier) ([]record, error) {
	rows, err := q.QueryContext(ctx, `SELECT n.name, n.network, n.state, g.gateway
		FROM namespaces n LEFT JOIN gateways g ON g.namespace = n.name ORDER BY n.name, g.rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []record
	for rows.Next() {
		var r record
		var gateway sql.NullString
		if err := rows.Scan(&r.Name, &r.Network, &r.State, &gateway); err != nil {
			return nil, err
		}
		if n := len(records); n == 0 || records[n-1].Name != r.Name {
			records = append(records, r)
		}
		if !gateway.Valid {
			continue
		}
		prefix, err := netip.ParsePrefix(gateway.String)
		if err != nil {
			return nil, fmt.Errorf("namespace %s: gateway %q: %w", r.Name, gateway.String, err)
		}
		last := &records[len(records)-1]
		last.Gateways = append(last.Gateways, prefix)
	}
	return records, rows.Err()
}

// one reads a namespace by name.
func one(ctx context.Context, q querier, name string) (record, bool, error) {
	records, err := all(ctx, q)
	if err != nil {
		return record{}, false, err
	}
	for _, r := range records {
		if r.Name == name {
			return r, true, nil
		}
	}
	return record{}, false, nil
}

func insert(ctx context.Context, tx *sql.Tx, r record) error {
	if _, err := tx.ExecContext(ctx, "INSERT INTO namespaces (name, network, state) VALUES (?, ?, ?)", r.Name, r.Network, string(r.State)); err != nil {
		return err
	}
	for _, gateway := range r.Gateways {
		if _, err := tx.ExecContext(ctx, "INSERT INTO gateways (namespace, gateway) VALUES (?, ?)", r.Name, gateway.String()); err != nil {
			return err
		}
	}
	return nil
}

// errGone: the namespace a change names is no longer recorded.
var errGone = errors.New("the namespace is no longer recorded")

func update(ctx context.Context, tx *sql.Tx, name string, network int, state protocol.NamespaceState) error {
	result, err := tx.ExecContext(ctx, "UPDATE namespaces SET network = ?, state = ? WHERE name = ?", network, string(state), name)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.Join(err, errGone)
	}
	return nil
}

func remove(ctx context.Context, tx *sql.Tx, name string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM namespaces WHERE name = ?", name)
	return err
}

// serverRecord is a server as the store holds it: what was asked for, with its MAC address and serials made.
type serverRecord struct {
	ID    string
	Host  int
	Spec  protocol.ServerSpec
	State protocol.ServerState
}

// servers reads every server, or one namespace's when it is named, by ID.
func servers(ctx context.Context, q querier, namespace string) ([]serverRecord, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, namespace, coalesce(name, ''), host, image, memory_mib, cpus, mac, address, resolver, state
		FROM servers WHERE ? = '' OR namespace = ? ORDER BY id`, namespace, namespace)
	if err != nil {
		return nil, err
	}
	var records []serverRecord
	for rows.Next() {
		var r serverRecord
		var address, resolver string
		if err := rows.Scan(&r.ID, &r.Spec.Namespace, &r.Spec.Name, &r.Host, &r.Spec.Image, &r.Spec.MemoryMiB, &r.Spec.CPUs,
			&r.Spec.MAC, &address, &resolver, &r.State); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if r.Spec.Address, err = netip.ParseAddr(address); err == nil {
			r.Spec.Resolver, err = netip.ParseAddr(resolver)
		}
		if err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("server %s: %w", r.ID, err)
		}
		records = append(records, r)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	for i := range records {
		if err := serverLists(ctx, q, &records[i]); err != nil {
			return nil, err
		}
	}
	return records, nil
}

// serverLists reads a server's drives and keys.
func serverLists(ctx context.Context, q querier, r *serverRecord) error {
	rows, err := q.QueryContext(ctx, "SELECT type, capacity_gib, model, serial FROM drives WHERE server = ? ORDER BY position", r.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var d protocol.Drive
		if err := rows.Scan(&d.Type, &d.CapacityGiB, &d.Model, &d.Serial); err != nil {
			_ = rows.Close()
			return err
		}
		r.Spec.Drives = append(r.Spec.Drives, d)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	rows, err = q.QueryContext(ctx, "SELECT key FROM ssh_keys WHERE server = ? ORDER BY position", r.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return err
		}
		r.Spec.SSHKeys = append(r.Spec.SSHKeys, key)
	}
	return rows.Err()
}

// server reads a server by ID.
func server(ctx context.Context, q querier, id string) (serverRecord, bool, error) {
	records, err := servers(ctx, q, "")
	if err != nil {
		return serverRecord{}, false, err
	}
	for _, r := range records {
		if r.ID == id {
			return r, true, nil
		}
	}
	return serverRecord{}, false, nil
}

func insertServer(ctx context.Context, tx *sql.Tx, r serverRecord) error {
	var name sql.NullString
	if r.Spec.Name != "" {
		name = sql.NullString{String: r.Spec.Name, Valid: true}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO servers (id, namespace, name, host, image, memory_mib, cpus, mac, address, resolver, state)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, r.ID, r.Spec.Namespace, name, r.Host, r.Spec.Image, r.Spec.MemoryMiB, r.Spec.CPUs,
		r.Spec.MAC, r.Spec.Address.String(), r.Spec.Resolver.String(), string(r.State)); err != nil {
		return err
	}
	for i, d := range r.Spec.Drives {
		if _, err := tx.ExecContext(ctx, "INSERT INTO drives (server, position, type, capacity_gib, model, serial) VALUES (?, ?, ?, ?, ?, ?)",
			r.ID, i, string(d.Type), d.CapacityGiB, d.Model, d.Serial); err != nil {
			return err
		}
	}
	for i, key := range r.Spec.SSHKeys {
		if _, err := tx.ExecContext(ctx, "INSERT INTO ssh_keys (server, position, key) VALUES (?, ?, ?)", r.ID, i, key); err != nil {
			return err
		}
	}
	return nil
}

func setServerState(ctx context.Context, tx *sql.Tx, id string, state protocol.ServerState) error {
	_, err := tx.ExecContext(ctx, "UPDATE servers SET state = ? WHERE id = ?", string(state), id)
	return err
}

func removeServer(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM servers WHERE id = ?", id)
	return err
}

// vswitchRecord is a vSwitch as the store holds it, with the servers attached to it by ID.
type vswitchRecord struct {
	ID      string
	Spec    protocol.ProviderVSwitchSpec
	State   protocol.VSwitchState
	Servers []string
}

// vswitches reads every vSwitch, or one namespace's when it is named, by ID.
func vswitches(ctx context.Context, q querier, namespace string) ([]vswitchRecord, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, namespace, coalesce(name, ''), vlan, state FROM vswitches
		WHERE ? = '' OR namespace = ? ORDER BY id`, namespace, namespace)
	if err != nil {
		return nil, err
	}
	var records []vswitchRecord
	for rows.Next() {
		var r vswitchRecord
		if err := rows.Scan(&r.ID, &r.Spec.Namespace, &r.Spec.Name, &r.Spec.VLAN, &r.State); err != nil {
			_ = rows.Close()
			return nil, err
		}
		records = append(records, r)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	for i := range records {
		if err := vswitchLists(ctx, q, &records[i]); err != nil {
			return nil, err
		}
	}
	return records, nil
}

// vswitchLists reads a vSwitch's gateways and attached servers.
func vswitchLists(ctx context.Context, q querier, r *vswitchRecord) error {
	rows, err := q.QueryContext(ctx, "SELECT gateway FROM vswitch_gateways WHERE vswitch = ? ORDER BY rowid", r.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			_ = rows.Close()
			return err
		}
		gateway, err := netip.ParsePrefix(text)
		if err != nil {
			_ = rows.Close()
			return fmt.Errorf("vSwitch %s: gateway %q: %w", r.ID, text, err)
		}
		r.Spec.Gateways = append(r.Spec.Gateways, gateway)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	rows, err = q.QueryContext(ctx, "SELECT server FROM attachments WHERE vswitch = ? ORDER BY server", r.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		r.Servers = append(r.Servers, id)
	}
	return rows.Err()
}

// vswitch reads a vSwitch by ID.
func vswitch(ctx context.Context, q querier, id string) (vswitchRecord, bool, error) {
	records, err := vswitches(ctx, q, "")
	if err != nil {
		return vswitchRecord{}, false, err
	}
	for _, r := range records {
		if r.ID == id {
			return r, true, nil
		}
	}
	return vswitchRecord{}, false, nil
}

func insertVSwitch(ctx context.Context, tx *sql.Tx, r vswitchRecord) error {
	var name sql.NullString
	if r.Spec.Name != "" {
		name = sql.NullString{String: r.Spec.Name, Valid: true}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO vswitches (id, namespace, name, vlan, state) VALUES (?, ?, ?, ?, ?)",
		r.ID, r.Spec.Namespace, name, r.Spec.VLAN, string(r.State)); err != nil {
		return err
	}
	for _, gateway := range r.Spec.Gateways {
		if _, err := tx.ExecContext(ctx, "INSERT INTO vswitch_gateways (vswitch, gateway) VALUES (?, ?)", r.ID, gateway.String()); err != nil {
			return err
		}
	}
	return nil
}

func setVSwitchState(ctx context.Context, tx *sql.Tx, id string, state protocol.VSwitchState) error {
	result, err := tx.ExecContext(ctx, "UPDATE vswitches SET state = ? WHERE id = ?", string(state), id)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.Join(err, errVSwitchGone)
	}
	return nil
}

// errVSwitchGone: the vSwitch a change names is no longer recorded.
var errVSwitchGone = errors.New("the vSwitch is no longer recorded")

func removeVSwitch(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM vswitches WHERE id = ?", id)
	return err
}

// attach records a server's attachment to a vSwitch, and says whether it was not recorded before.
func attach(ctx context.Context, tx *sql.Tx, vswitch, server string) (bool, error) {
	result, err := tx.ExecContext(ctx, "INSERT INTO attachments (vswitch, server) VALUES (?, ?) ON CONFLICT DO NOTHING", vswitch, server)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func detach(ctx context.Context, tx *sql.Tx, vswitch, server string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM attachments WHERE vswitch = ? AND server = ?", vswitch, server)
	return err
}

// attachedTo reads the IDs of the vSwitches a server is attached to.
func attachedTo(ctx context.Context, q querier, server string) ([]string, error) {
	rows, err := q.QueryContext(ctx, "SELECT vswitch FROM attachments WHERE server = ? ORDER BY vswitch", server)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
