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
