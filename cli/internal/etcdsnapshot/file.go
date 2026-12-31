// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package etcdsnapshot owns the file of an etcd snapshot: its name, its encryption, whether it is whole, and whose it is.
package etcdsnapshot

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"filippo.io/age"
	"github.com/klauspost/compress/zstd"
)

const (
	plainEnding     = ".snap"
	encryptedEnding = ".zst.age"

	ageMagic  = "age-encryption.org/"
	zstdMagic = "\x28\xb5\x2f\xfd"
	boltMagic = "\xed\xda\x0c\xed" // at boltMagicAt of a database file
	// boltMagicAt is after the header of the first page.
	boltMagicAt = 16
	// pageUnit divides the size of every database file, so that of a snapshot leaves the checksum's.
	pageUnit = 512
)

// FileName is the name of an encrypted snapshot of the cluster, as talos-backup gives it.
func FileName(cluster string, at time.Time) string {
	return cluster + "-" + at.UTC().Format(time.RFC3339) + plainEnding + encryptedEnding
}

var nameTime = regexp.MustCompile(`-(\d{4}-\d\d-\d\dT[^/]+?)\.snap(\.zst\.age)?$`)

// TakenAt is when the snapshot was taken, by the file's name; ok is false when the name doesn't say.
func TakenAt(path string) (at time.Time, ok bool) {
	match := nameTime.FindStringSubmatch(filepath.Base(path))
	if match == nil {
		return time.Time{}, false
	}
	at, err := time.Parse(time.RFC3339, match[1])
	return at, err == nil
}

// Identities gives the age keys to open a file with; it is asked only for an encrypted one.
type Identities func() ([]age.Identity, error)

// Encrypt writes the plain snapshot, once it is whole, compressed and encrypted to a new file at path.
func Encrypt(ctx context.Context, plain, path string, to []age.Recipient) error {
	if err := checkWhole(ctx, plain); err != nil {
		return err
	}
	from, err := os.Open(plain)
	if err != nil {
		return err
	}
	defer from.Close()
	return create(path, func(file *os.File) error {
		encrypting, err := age.Encrypt(file, mixed(to)...)
		if err != nil {
			return err
		}
		compressing, err := zstd.NewWriter(encrypting)
		if err != nil {
			return err
		}
		_, err = io.Copy(compressing, reader{ctx, from})
		return errors.Join(err, compressing.Close(), encrypting.Close())
	})
}

// anyRecipient hides which kind of key a recipient is: age refuses classic and post-quantum ones together.
type anyRecipient struct{ recipient age.Recipient }

func (r anyRecipient) Wrap(fileKey []byte) ([]*age.Stanza, error) { return r.recipient.Wrap(fileKey) }

func mixed(recipients []age.Recipient) []age.Recipient {
	var out []age.Recipient
	for _, r := range recipients {
		out = append(out, anyRecipient{r})
	}
	return out
}

// Decrypt writes the plain snapshot in the encrypted file beside it, as a new file under the same name without .zst.age, and
// returns its path. A snapshot that isn't whole leaves no file.
func Decrypt(ctx context.Context, path string, identities Identities) (plain string, err error) {
	if err := checkPath(path); err != nil {
		return "", err
	}
	plain, ok := strings.CutSuffix(path, encryptedEnding)
	if !ok {
		return "", fmt.Errorf("%s doesn't end in %s, as an encrypted snapshot does", path, encryptedEnding)
	}
	return plain, create(plain, func(file *os.File) error {
		if err := unpack(ctx, path, file, identities); err != nil {
			return err
		}
		return named(path, checkWhole(ctx, file.Name()))
	})
}

// checkPath refuses an empty path and one that is no file.
func checkPath(path string) error {
	if path == "" {
		return errors.New("the path of the snapshot is empty: name the file")
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a file", path)
	}
	return nil
}

// checkName refuses an encrypted or compressed snapshot under the name of a plain one: a restore would send it as it is.
func checkName(path string) error {
	if strings.HasSuffix(path, encryptedEnding) {
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	in := bufio.NewReader(file)
	if startsWith(in, ageMagic) || startsWith(in, zstdMagic) {
		return fmt.Errorf("%s is encrypted or compressed, and its name doesn't say so: rename it, so that it ends in %s", path, plainEnding+encryptedEnding)
	}
	return nil
}

// notWhole says that a snapshot is damaged, and how that shows.
type notWhole struct{ why string }

func (e notWhole) Error() string { return "the snapshot is not whole: " + e.why }

// named adds the file to a fault of the snapshot in it.
func named(path string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", path, err)
}

// unpack writes to out the snapshot in the file at path, decrypted and decompressed when its content is.
func unpack(ctx context.Context, path string, out io.Writer, identities Identities) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	in := bufio.NewReader(reader{ctx, file})
	if startsWith(in, ageMagic) {
		keys, err := identities()
		if err != nil {
			return err
		}
		opened, err := age.Decrypt(in, keys...)
		if noMatch := new(age.NoIdentityMatchError); errors.As(err, &noMatch) {
			return fmt.Errorf("none of your age keys opens %s", path)
		}
		if err != nil {
			return named(path, damaged(ctx, err))
		}
		in = bufio.NewReader(opened)
	}
	var from io.Reader = in
	if startsWith(in, zstdMagic) {
		decompressing, err := zstd.NewReader(in)
		if err != nil {
			return named(path, damaged(ctx, err))
		}
		defer decompressing.Close()
		from = decompressing
	}
	_, err = io.Copy(out, packed{ctx, from})
	return named(path, err)
}

// startsWith looks at what in starts with; a fault met here is met again by the next read.
func startsWith(in *bufio.Reader, magic string) bool {
	start, _ := in.Peek(len(magic))
	return string(start) == magic
}

// ofTheMachine says that the system refused something, so that the fault says nothing of the snapshot.
func ofTheMachine(err error) bool {
	return errors.As(err, new(syscall.Errno))
}

// damaged is the fault that decrypting or decompressing met, unless the run was interrupted or the system refused something.
func damaged(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if ofTheMachine(err) {
		return err
	}
	return notWhole{err.Error()}
}

// packed gives a fault of what it reads as damage, so that a fault of what is written stays one.
type packed struct {
	ctx  context.Context
	from io.Reader
}

func (p packed) Read(into []byte) (int, error) {
	n, err := p.from.Read(into)
	if err != nil && err != io.EOF {
		err = damaged(p.ctx, err)
	}
	return n, err
}

// reader ends with the context.
type reader struct {
	ctx  context.Context
	from io.Reader
}

func (r reader) Read(into []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.from.Read(into)
}

// checkWhole compares the SHA-256 at the end of the plain snapshot with that of the database before it.
func checkWhole(ctx context.Context, plain string) error {
	file, err := os.Open(plain)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	size := info.Size()
	if size == 0 {
		return notWhole{"it is empty"}
	}
	if size%pageUnit == 0 && isDatabase(file) {
		return errors.New("the snapshot has no checksum: it is a copy of etcd's own database file, or a snapshot that was cut short")
	}
	if size < sha256.Size || size%pageUnit != sha256.Size {
		return notWhole{"it was cut short, or it is no etcd snapshot"}
	}
	sum := sha256.New()
	if _, err := io.CopyN(sum, reader{ctx, file}, size-sha256.Size); err != nil {
		return err
	}
	want, err := io.ReadAll(file)
	if err != nil {
		return err
	}
	if !bytes.Equal(sum.Sum(nil), want) {
		return notWhole{"its SHA-256 does not match, so it was damaged or cut short"}
	}
	return nil
}

func isDatabase(file io.ReaderAt) bool {
	magic := make([]byte, len(boltMagic))
	_, err := file.ReadAt(magic, boltMagicAt)
	return err == nil && string(magic) == boltMagic
}

// create makes a new file at path with what write puts in it, for its owner alone. It replaces no file, and leaves none when it
// fails. A file there that holds the same, for its owner alone, is as good as a new one.
func create(path string, write func(*os.File) error) error {
	temporary, err := os.CreateTemp(filepath.Dir(path), ".partial-*-"+filepath.Base(path))
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	err = write(temporary)
	if err == nil {
		err = temporary.Sync()
	}
	if err := errors.Join(err, temporary.Close()); err != nil {
		return err
	}
	// An empty file takes the name, so that the rename replaces nobody else's.
	claimed, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		return asGood(path, temporary.Name())
	}
	if err != nil {
		return err
	}
	claimed.Close()
	if err := os.Rename(temporary.Name(), path); err != nil {
		os.Remove(path)
		return err
	}
	return nil
}

// asGood refuses the file at path unless it is as good as the new one: the same content, for its owner alone.
func asGood(path, made string) error {
	same, err := sameContent(made, path)
	if err != nil {
		return err
	}
	if !same {
		return fmt.Errorf("%s already exists with other content, and is kept as it is", path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%s already exists, and others than you have access to it. It is kept as it is", path)
	}
	return nil
}

// sameContent compares two files; one that is no regular file is never the same.
func sameContent(a, b string) (bool, error) {
	var sums [2][]byte
	for i, path := range []string{a, b} {
		info, err := os.Stat(path)
		if err != nil {
			return false, err
		}
		if !info.Mode().IsRegular() {
			return false, nil
		}
		sum, err := sumOf(path)
		if err != nil {
			return false, err
		}
		sums[i] = sum
	}
	return bytes.Equal(sums[0], sums[1]), nil
}

func sumOf(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return nil, err
	}
	return sum.Sum(nil), nil
}
