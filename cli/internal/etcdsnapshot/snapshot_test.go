// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package etcdsnapshot

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"filippo.io/age"
	"go.etcd.io/etcd/server/v3/lease"
	"go.etcd.io/etcd/server/v3/storage/backend"
	"go.etcd.io/etcd/server/v3/storage/mvcc"
	"go.uber.org/zap"
	"golang.org/x/crypto/nacl/secretbox"
)

// database is etcd's own file after the changes, as its storage writes it.
func database(t *testing.T, change func(store mvcc.WatchableKV)) []byte {
	t.Helper()
	config := backend.DefaultBackendConfig(zap.NewNop())
	config.Path = filepath.Join(t.TempDir(), "db")
	b := backend.New(config)
	store := mvcc.New(zap.NewNop(), b, &lease.FakeLessor{}, mvcc.StoreConfig{})
	change(store)
	store.Commit()
	var out bytes.Buffer
	copied := b.Snapshot()
	if _, err := copied.WriteTo(&out); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(copied.Close(), store.Close(), b.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// summed is the database with its checksum, as etcd sends a snapshot, in a file.
func summed(t *testing.T, database []byte) string {
	t.Helper()
	sum := sha256.Sum256(database)
	path := filepath.Join(t.TempDir(), "a.snap")
	if err := os.WriteFile(path, append(database, sum[:]...), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func newKey(t *testing.T) *[32]byte {
	t.Helper()
	key := new([32]byte)
	if _, err := rand.Read(key[:]); err != nil {
		t.Fatal(err)
	}
	return key
}

func sealed(key *[32]byte) []byte {
	var nonce [nonceSize]byte
	return secretbox.Seal(append([]byte(secretboxPrefix+"key2:"), nonce[:]...), []byte("a Secret"), &nonce, key)
}

// encryptedSnapshot is a whole snapshot as take writes it, and the key that opens it.
func encryptedSnapshot(t *testing.T) (path string, identity age.Identity) {
	t.Helper()
	key, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	plain := summed(t, database(t, func(store mvcc.WatchableKV) { store.Put([]byte("/registry/a"), []byte("b"), lease.NoLease) }))
	path = filepath.Join(t.TempDir(), "small.snap.zst.age")
	if err := Encrypt(t.Context(), plain, path, []age.Recipient{key.Recipient()}); err != nil {
		t.Fatal(err)
	}
	return path, key
}

func noKeys() ([]age.Identity, error) { return nil, errors.New("no key was needed") }

func TestOnlyTheSecretsAtTheLastRevisionSayWhoseASnapshotIs(t *testing.T) {
	ours, other := newKey(t), newKey(t)
	a, b := []byte(secretKeys+"ns/a"), []byte(secretKeys+"ns/b")
	for name, c := range map[string]struct {
		change func(store mvcc.WatchableKV)
		refuse string
	}{
		"one opens":                             {func(s mvcc.WatchableKV) { s.Put(a, sealed(other), 0); s.Put(b, sealed(ours), 0) }, ""},
		"it was written again with another key": {func(s mvcc.WatchableKV) { s.Put(a, sealed(ours), 0); s.Put(a, sealed(other), 0) }, "opens none of its Secrets"},
		"the one that opens was deleted":        {func(s mvcc.WatchableKV) { s.Put(a, sealed(ours), 0); s.Put(b, sealed(other), 0); s.DeleteRange(a, nil) }, "opens none of its Secrets"},
		"all were deleted":                      {func(s mvcc.WatchableKV) { s.Put(a, sealed(ours), 0); s.DeleteRange(a, nil) }, "holds no Secret,"},
		"it was deleted and made again":         {func(s mvcc.WatchableKV) { s.Put(a, sealed(other), 0); s.DeleteRange(a, nil); s.Put(a, sealed(ours), 0) }, ""},
		"another kind of encryption": {func(s mvcc.WatchableKV) {
			s.Put(a, append([]byte("k8s:enc:aescbc:v1:key1:"), make([]byte, 32)...), 0)
		}, "no Secret that is encrypted with secretbox"},
		"a value cut short":            {func(s mvcc.WatchableKV) { s.Put(a, []byte(secretboxPrefix+"key2:short"), 0) }, "no Secret that is encrypted with secretbox"},
		"another object under our key": {func(s mvcc.WatchableKV) { s.Put([]byte("/registry/secretstores/ns/a"), sealed(ours), 0) }, "holds no Secret,"},
	} {
		t.Run(name, func(t *testing.T) {
			found, err := Read(t.Context(), summed(t, database(t, c.change)), noKeys)
			if err != nil {
				t.Fatal(err)
			}
			err = found.CheckKey(ours)
			if c.refuse == "" && err != nil || c.refuse != "" && (err == nil || !strings.Contains(err.Error(), c.refuse)) {
				t.Errorf("CheckKey says %v, want %q", err, c.refuse)
			}
		})
	}
}

func TestAnInterruptedReadLeavesNoCopy(t *testing.T) {
	path := summed(t, database(t, func(s mvcc.WatchableKV) { s.Put([]byte("/registry/a"), []byte("x"), 0) }))
	t.Setenv("TMPDIR", t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Read(ctx, path, noKeys); !errors.Is(err, context.Canceled) {
		t.Errorf("it ends with %v", err)
	}
	if left, err := os.ReadDir(os.TempDir()); err != nil || len(left) != 0 {
		t.Errorf("it left %v, %v", left, err)
	}
}

func TestAFileThatAppearsMeanwhileIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.snap")
	err := create(path, func(*os.File) error { return os.WriteFile(path, []byte("theirs"), 0o644) })
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("create says %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "theirs" {
		t.Errorf("the file holds %q, %v", got, err)
	}
	if left, err := os.ReadDir(filepath.Dir(path)); err != nil || len(left) != 1 {
		t.Errorf("the folder holds %v, %v", left, err)
	}
}

func TestAPackedSnapshotUnderAPlainOnesNameIsRefused(t *testing.T) {
	encrypted, identity := encryptedSnapshot(t)
	keys := func() ([]age.Identity, error) { return []age.Identity{identity}, nil }
	if _, err := Read(t.Context(), encrypted, keys); err != nil {
		t.Fatal(err)
	}
	compressed := filepath.Join(t.TempDir(), "small.snap.zst")
	if err := os.WriteFile(compressed, []byte(zstdMagic+"more"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"monday-backup", "small.snap", "small.snap.age", "small.snap.zst(1).age"} {
		renamed := filepath.Join(t.TempDir(), name)
		if err := os.Link(encrypted, renamed); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(t.Context(), renamed, noKeys); err == nil || !strings.Contains(err.Error(), "ends in .snap.zst.age") {
			t.Errorf("%s: it ends with %v", name, err)
		}
	}
	if _, err := Read(t.Context(), compressed, noKeys); err == nil || !strings.Contains(err.Error(), "ends in .snap.zst.age") {
		t.Errorf("one that is only compressed: it ends with %v", err)
	}
}

// failing is a file on a drive that can't be read.
type failing struct{}

func (failing) Read([]byte) (int, error) {
	return 0, &os.PathError{Op: "read", Path: "a.snap", Err: syscall.EIO}
}

func TestAFaultOfTheMachineIsNotDamageOfTheSnapshot(t *testing.T) {
	_, reading := io.ReadAll(packed{t.Context(), failing{}})
	for name, err := range map[string]error{
		"a drive that can't be read":    reading,
		"no memory to map the database": libraryFault(&os.SyscallError{Syscall: "mmap", Err: syscall.ENOMEM}),
	} {
		if err == nil || strings.Contains(err.Error(), "not whole") {
			t.Errorf("%s: it ends with %v", name, err)
		}
	}
	if err := libraryFault(errors.New("page 3: unreachable")); !strings.Contains(err.Error(), "not whole") {
		t.Errorf("a fault the library found: it ends with %v", err)
	}
}

func TestTheNameSaysWhenASnapshotWasTaken(t *testing.T) {
	at := time.Date(2026, 12, 30, 12, 15, 0, 0, time.UTC)
	for name, want := range map[string]time.Time{
		FileName("small", at.In(time.FixedZone("", 3600))): at,
		"small-2026-12-30T12:15:00Z.snap":                  at,
		"a/b-c-2026-12-30T13:15:00+01:00.snap.zst.age":     at,
		"small-2026-12-30T12:15:00Z.snap.bak":              {},
		"small-2026-13-30T12:15:00Z.snap":                  {},
		"2026-12-30T12:15:00Z/etcd.snap":                   {},
		"etcd.snapshot":                                    {},
	} {
		got, ok := TakenAt(name)
		if ok == want.IsZero() || ok && !got.Equal(want) {
			t.Errorf("%s: %v, %v", name, got, ok)
		}
	}
}
