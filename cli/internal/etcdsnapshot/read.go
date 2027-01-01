// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package etcdsnapshot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	bolt "go.etcd.io/bbolt"
	"go.etcd.io/etcd/api/v3/mvccpb"
	"go.etcd.io/etcd/etcdutl/v3/snapshot"
	"go.etcd.io/etcd/server/v3/storage/mvcc"
	"go.uber.org/zap"
	"golang.org/x/crypto/nacl/secretbox"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"github.com/a-h-i/autark8s/cli/internal/printable"
)

const (
	secretKeys   = "/registry/secrets/"
	ciliumConfig = "/registry/configmaps/kube-system/cilium-config"
	// secretboxPrefix starts a value the API server encrypted with secretbox; the key's name and a colon follow.
	secretboxPrefix = "k8s:enc:secretbox:v1:"
	nonceSize       = 24
)

// Snapshot is what a whole snapshot says of itself.
type Snapshot struct {
	Revision int64
	// cluster and clusterID are those of Cilium's settings, or empty.
	cluster, clusterID string
	// secrets are the stored values of the Secrets at the last revision.
	secrets [][]byte
}

// Read reads the snapshot at path, encrypted or plain, once it is whole. It leaves the file as it is, and no copy.
func Read(ctx context.Context, path string, identities Identities) (Snapshot, error) {
	folder, err := os.MkdirTemp("", "autark8s-snapshot-*")
	if err != nil {
		return Snapshot{}, err
	}
	defer os.RemoveAll(folder)
	return ReadTo(ctx, path, filepath.Join(folder, "snapshot"), identities)
}

// ReadTo is Read that also leaves the plain snapshot in a new file at plain, for its owner alone.
func ReadTo(ctx context.Context, path, plain string, identities Identities) (Snapshot, error) {
	if err := checkPath(path); err != nil {
		return Snapshot{}, err
	}
	if err := checkName(path); err != nil {
		return Snapshot{}, err
	}
	file, err := os.OpenFile(plain, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return Snapshot{}, err
	}
	if err := errors.Join(unpack(ctx, path, file, identities), file.Close()); err != nil {
		return Snapshot{}, err
	}
	if err := checkWhole(ctx, plain); err != nil {
		return Snapshot{}, named(path, err)
	}
	found, err := readDatabase(ctx, plain)
	return found, named(path, err)
}

// readDatabase reads a plain snapshot whose checksum matches. etcd's reader panics on some databases that were damaged before it.
func readDatabase(ctx context.Context, plain string) (Snapshot, error) {
	status, err := snapshot.NewV3(zap.NewNop()).Status(plain)
	if err != nil {
		return Snapshot{}, libraryFault(err)
	}
	last, err := lastValues(ctx, plain)
	if err != nil {
		return Snapshot{}, err
	}
	found := Snapshot{Revision: status.Revision}
	for key, value := range last {
		if key == ciliumConfig {
			data := configMapData(value)
			found.cluster, found.clusterID = printable.Text(data["cluster-name"]), printable.Text(data["cluster-id"])
			continue
		}
		found.secrets = append(found.secrets, value)
	}
	return found, nil
}

// libraryFault is what etcd's library says of the database.
func libraryFault(err error) error {
	if ofTheMachine(err) {
		return fmt.Errorf("its database could not be read: %w", err)
	}
	return notWhole{"etcd's own check says: " + err.Error()}
}

// lastValues are the values at the last revision of the keys that say whose a snapshot is.
func lastValues(ctx context.Context, plain string) (map[string][]byte, error) {
	database, err := bolt.Open(plain, 0o400, &bolt.Options{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer database.Close()
	last := map[string][]byte{}
	err = database.View(func(tx *bolt.Tx) error {
		revisions := tx.Bucket([]byte("key"))
		if revisions == nil {
			return notWhole{"it holds no keys"}
		}
		// The revisions are in their order, so a later value of a key replaces an earlier one.
		return revisions.ForEach(func(revision, raw []byte) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			var stored mvccpb.KeyValue
			if err := proto.Unmarshal(raw, &stored); err != nil {
				return notWhole{err.Error()}
			}
			if !bytes.HasPrefix(stored.Key, []byte(secretKeys)) && string(stored.Key) != ciliumConfig {
				return nil
			}
			if mvcc.IsTombstone(revision) {
				delete(last, string(stored.Key))
				return nil
			}
			last[string(stored.Key)] = bytes.Clone(stored.Value)
			return nil
		})
	})
	return last, err
}

// CheckKey refuses a snapshot whose Secrets the encryption key of a cluster doesn't open: a restore from it would lose them.
func (s Snapshot) CheckKey(key *[32]byte) error {
	tried := 0
	for _, value := range s.secrets {
		named, ok := bytes.CutPrefix(value, []byte(secretboxPrefix))
		if !ok {
			continue
		}
		_, box, ok := bytes.Cut(named, []byte(":"))
		if !ok || len(box) < nonceSize {
			continue
		}
		tried++
		if _, ok := secretbox.Open(nil, box[nonceSize:], (*[nonceSize]byte)(box[:nonceSize]), key); ok {
			return nil
		}
	}
	switch {
	case len(s.secrets) == 0:
		return fmt.Errorf("it holds no Secret, so nothing shows whose it is. %s", s.whose())
	case tried == 0:
		return fmt.Errorf("it holds no Secret that is encrypted with secretbox, so nothing shows whose it is. %s", s.whose())
	}
	return fmt.Errorf("the cluster's encryption key opens none of its Secrets, so it is another cluster's, or from before the key was replaced. %s", s.whose())
}

// Elsewhere says whose the snapshot is by Cilium's settings in it, when these differ from the cluster's; otherwise it is empty.
func (s Snapshot) Elsewhere(name string, id int) string {
	if s.cluster == "" || s.cluster == name && s.clusterID == strconv.Itoa(id) {
		return ""
	}
	return s.whose()
}

func (s Snapshot) whose() string {
	if s.cluster == "" {
		return "It doesn't say which cluster it is from"
	}
	return fmt.Sprintf("By Cilium's settings in it, it is from a cluster with the name %q and the ID %q", s.cluster, s.clusterID)
}

// The fields of Kubernetes's stored messages that lead to a ConfigMap's data.
const (
	unknownRaw     = 2 // runtime.Unknown.raw
	configMapEntry = 2 // ConfigMap.data
	entryKey       = 1
	entryValue     = 2
)

// configMapData is the data of a ConfigMap as Kubernetes stores it, or empty when it is stored another way.
func configMapData(stored []byte) map[string]string {
	data := map[string]string{}
	message, ok := bytes.CutPrefix(stored, []byte("k8s\x00"))
	if !ok {
		return data
	}
	for _, object := range fields(message, unknownRaw) {
		for _, entry := range fields(object, configMapEntry) {
			key, value := fields(entry, entryKey), fields(entry, entryValue)
			if len(key) == 1 && len(value) == 1 {
				data[string(key[0])] = string(value[0])
			}
		}
	}
	return data
}

// fields are the values of the message's length-delimited fields with the number; it ends at the first fault.
func fields(message []byte, number protowire.Number) [][]byte {
	var found [][]byte
	for len(message) > 0 {
		num, kind, n := protowire.ConsumeTag(message)
		if n < 0 {
			return found
		}
		message = message[n:]
		if num == number && kind == protowire.BytesType {
			if value, n := protowire.ConsumeBytes(message); n >= 0 {
				found = append(found, value)
			}
		}
		n = protowire.ConsumeFieldValue(num, kind, message)
		if n < 0 {
			return found
		}
		message = message[n:]
	}
	return found
}
