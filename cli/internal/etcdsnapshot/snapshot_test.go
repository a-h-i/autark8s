// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package etcdsnapshot

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"hash/fnv"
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

// etcd sends the checksum of what it has, so a database that was damaged before has one that matches.
func TestADatabaseThatWasDamagedBeforeItsChecksumIsRefused(t *testing.T) {
	whole := database(t, func(s mvcc.WatchableKV) {
		for range 2000 {
			s.Put([]byte("/registry/a"), bytes.Repeat([]byte("x"), 100), 0)
		}
	})
	page := os.Getpagesize()
	refused := 0
	for at := 2 * page; at < len(whole); at += page {
		damaged := bytes.Clone(whole)
		copy(damaged[at:at+page], bytes.Repeat([]byte{0xff}, page))
		if _, err := Read(t.Context(), summed(t, damaged), noKeys); err != nil {
			if whole := new(notWhole); !errors.As(err, whole) {
				t.Errorf("page %d: %v", at/page, err)
			}
			refused++
		}
	}
	if refused == 0 {
		t.Error("no damaged page was refused")
	}
}

// A page that names one outside the file makes the reader touch memory that isn't there.
func TestADatabaseThatPointsOutsideItselfIsRefusedAndLeavesNoCopy(t *testing.T) {
	whole := database(t, func(s mvcc.WatchableKV) { s.Put([]byte("/registry/a"), []byte("x"), 0) })
	page := os.Getpagesize()
	// Both of bolt's meta pages hold the root's page number, and a checksum of what is before it.
	const root, sum = 16 + 16, 16 + 56
	for meta := range 2 {
		at := whole[meta*page:]
		binary.LittleEndian.PutUint64(at[root:], 1<<40)
		h := fnv.New64a()
		h.Write(at[16:sum])
		binary.LittleEndian.PutUint64(at[sum:], h.Sum64())
	}
	path := summed(t, whole)
	t.Setenv("TMPDIR", t.TempDir())
	_, err := Read(t.Context(), path, noKeys)
	if damage := new(notWhole); !errors.As(err, damage) {
		t.Errorf("Read says %v", err)
	}
	if left, err := os.ReadDir(os.TempDir()); err != nil || len(left) != 0 {
		t.Errorf("it left %v, %v", left, err)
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

func TestDecryptEndsWellBesideThePlainSnapshotItWouldWrite(t *testing.T) {
	encrypted, identity := encryptedSnapshot(t)
	keys := func() ([]age.Identity, error) { return []age.Identity{identity}, nil }
	first, err := Decrypt(t.Context(), encrypted, keys)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Decrypt(t.Context(), encrypted, keys); err != nil || again != first {
		t.Errorf("the second time it says %q, %v", again, err)
	}
	whole, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	for name, other := range map[string][]byte{
		"cut short":          whole[:len(whole)/2],
		"of the same length": append(bytes.Clone(whole[:len(whole)-1]), whole[len(whole)-1]^1),
	} {
		if err := os.WriteFile(first, other, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Decrypt(t.Context(), encrypted, keys); err == nil || !strings.Contains(err.Error(), "already exists") {
			t.Errorf("%s: it ends with %v", name, err)
		}
		if got, err := os.ReadFile(first); err != nil || !bytes.Equal(got, other) {
			t.Errorf("%s: the file that was there changed, %v", name, err)
		}
	}
	for _, open := range []os.FileMode{0o640, 0o604, 0o620} {
		if err := errors.Join(os.WriteFile(first, whole, 0o600), os.Chmod(first, open)); err != nil {
			t.Fatal(err)
		}
		if _, err := Decrypt(t.Context(), encrypted, keys); err == nil || !strings.Contains(err.Error(), "already exists, and others than you have access to it") {
			t.Errorf("mode %o: it ends with %v", open, err)
		}
		if info, err := os.Stat(first); err != nil || info.Mode().Perm() != open {
			t.Errorf("mode %o: the file that was there is now %v, %v", open, info.Mode(), err)
		}
	}
	if left, err := os.ReadDir(filepath.Dir(first)); err != nil || len(left) != 2 {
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
		"a drive that can't be read":       reading,
		"no memory to map the database":    libraryFault(&os.SyscallError{Syscall: "mmap", Err: syscall.ENOMEM}),
		"no memory left while it was read": crashed("fatal error: runtime: cannot allocate memory", errors.New("exit status 2")),
		"no thread left to read it with":   crashed("fatal error: newosproc", errors.New("exit status 2")),
	} {
		if err == nil || strings.Contains(err.Error(), "not whole") {
			t.Errorf("%s: it ends with %v", name, err)
		}
	}
	for name, err := range map[string]error{
		"a fault the library found":   libraryFault(errors.New("page 3: unreachable")),
		"a page that made it end":     crashed("panic: page 7 already freed", errors.New("exit status 2")),
		"a page outside the database": crashed("unexpected fault address 0x7f0000000000", errors.New("exit status 2")),
	} {
		if !strings.Contains(err.Error(), "not whole") {
			t.Errorf("%s: it ends with %v", name, err)
		}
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
