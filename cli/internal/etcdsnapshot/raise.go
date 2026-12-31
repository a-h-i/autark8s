// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package etcdsnapshot

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"

	bolt "go.etcd.io/bbolt"
	"go.etcd.io/etcd/server/v3/storage/mvcc"
	"go.etcd.io/etcd/server/v3/storage/schema"
)

// Raise makes etcd start from the plain snapshot at the revision, which has to be above the snapshot's, with every earlier one
// compacted: a client that goes on from before the restore then reads everything again. It changes the file.
func Raise(ctx context.Context, plain string, revision int64) error {
	info, err := os.Stat(plain)
	if err != nil {
		return err
	}
	if err := os.Truncate(plain, info.Size()-sha256.Size); err != nil {
		return err
	}
	if err := raiseDatabase(plain, revision); err != nil {
		return err
	}
	file, err := os.OpenFile(plain, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	sum := sha256.New()
	_, err = io.Copy(sum, reader{ctx, file})
	if err == nil {
		_, err = file.Write(sum.Sum(nil))
	}
	return errors.Join(err, file.Close())
}

// raiseDatabase writes what `etcdutl snapshot restore --bump-revision --mark-compacted` does.
func raiseDatabase(path string, revision int64) error {
	database, err := bolt.Open(path, 0o600, nil)
	if err != nil {
		return err
	}
	raised := mvcc.RevToBytes(mvcc.Revision{Main: revision}, mvcc.NewRevBytes())
	err = database.Update(func(tx *bolt.Tx) error {
		revisions, meta := tx.Bucket(schema.Key.Name()), tx.Bucket(schema.Meta.Name())
		if revisions == nil || meta == nil {
			return notWhole{"it holds no keys"}
		}
		return errors.Join(revisions.Put(raised, nil), meta.Put(schema.ScheduledCompactKeyName, raised))
	})
	return errors.Join(err, database.Close())
}
