// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package model

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/a-h-i/autark8s/cli/internal/project"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

// SnapshotKeys are the age recipients a cluster's scheduled etcd snapshots are encrypted to.
type SnapshotKeys struct {
	Recipients []string
	// Admins are the names of the admins whose keys those are, sorted; none when the cluster states its recipients.
	Admins []string
}

// snapshotKeys are those of the cluster whose topology file is at rel. It refuses what can't encrypt a snapshot: no key, one that is
// not an age recipient, and keys of both kinds.
func (s *Settings) snapshotKeys(rel string, backups *topology.EtcdBackups) (SnapshotKeys, error) {
	if backups == nil {
		return SnapshotKeys{}, nil
	}
	if len(backups.Recipients) > 0 {
		return statedKeys(rel, backups.Recipients)
	}
	return s.adminKeys(rel)
}

func statedKeys(rel string, recipients []string) (SnapshotKeys, error) {
	var kinds keyKinds
	for _, recipient := range recipients {
		if err := project.CheckAdminAge(recipient); err != nil {
			return SnapshotKeys{}, fmt.Errorf("%s: etcd.backups.recipients: %s: %w", rel, recipient, err)
		}
		kinds.add(recipient, abbreviated(recipient))
	}
	if kinds.mixed() {
		return SnapshotKeys{}, fmt.Errorf("%s: etcd.backups.recipients: one snapshot can't be encrypted to both kinds of age key (%s): state recipients of one kind", rel, kinds)
	}
	return SnapshotKeys{Recipients: recipients}, nil
}

func (s *Settings) adminKeys(rel string) (SnapshotKeys, error) {
	if err := s.uses("admins"); err != nil {
		return SnapshotKeys{}, err
	}
	keys, err := project.ParseAdminKeys(s.root)
	if err != nil {
		return SnapshotKeys{}, err
	}
	var used SnapshotKeys
	var kinds keyKinds
	for _, name := range slices.Sorted(maps.Keys(keys.Admins)) {
		recipient := keys.Admins[name].AgeKey
		if recipient == "" {
			continue
		}
		if err := project.CheckAdminAge(recipient); err != nil {
			return SnapshotKeys{}, fmt.Errorf("%s: admins.%s.age_key: %w", project.File, name, err)
		}
		kinds.add(recipient, name)
		used.Recipients, used.Admins = append(used.Recipients, recipient), append(used.Admins, name)
	}
	if len(used.Recipients) == 0 {
		return SnapshotKeys{}, fmt.Errorf("%s: etcd.backups: no admin in %s has an age key, so nobody could open a snapshot: give one with `autark8s admin add <name> --age <recipient>`, or state recipients under etcd.backups", rel, project.File)
	}
	if kinds.mixed() {
		return SnapshotKeys{}, fmt.Errorf("%s: etcd.backups: one snapshot can't be encrypted to both kinds of age key, and the admins have both (%s). Either state recipients of one kind under etcd.backups, or give the admins of one kind a new age key of the other: `age-keygen` makes a post-quantum one and `age-keygen -pq=false` a classic one, and `autark8s admin remove` and `autark8s admin add` replace it", rel, kinds)
	}
	return used, nil
}

// keyKinds are whose age recipients are of each kind.
type keyKinds struct{ classic, postQuantum []string }

func (k *keyKinds) add(recipient, whose string) {
	if project.PostQuantum(recipient) {
		k.postQuantum = append(k.postQuantum, whose)
	} else {
		k.classic = append(k.classic, whose)
	}
}

func (k keyKinds) mixed() bool { return len(k.classic) > 0 && len(k.postQuantum) > 0 }

func (k keyKinds) String() string {
	return "post-quantum: " + strings.Join(k.postQuantum, ", ") + "; classic: " + strings.Join(k.classic, ", ")
}

// abbreviated is enough of a recipient to find it in its file.
func abbreviated(recipient string) string { return recipient[:16] + "..." }
