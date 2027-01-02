// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifySaysWhenTheSnapshotNamesAnotherClusterOrID(t *testing.T) {
	const says = "it is from a cluster with the name "
	p := newSnapshotProject(t)
	for _, c := range []struct{ cluster, id, want string }{
		{"small", "1", ""},
		{"", "", ""},
		{"harbour", "1", says + `"harbour" and the ID "1"`},
		{"small", "42", says + `"small" and the ID "42"`},
	} {
		raw := etcdSnapshot(t, etcdState{cluster: c.cluster, id: c.id, key: p.key, revision: 500})
		said, err := p.command(t, "verify", "small", place(t, scheduled+".snap", raw))
		if err != nil {
			t.Errorf("%q, %q: it fails:\n%s", c.cluster, c.id, said)
		}
		if c.want == "" && strings.Contains(said, "it is from") || !strings.Contains(said, c.want) {
			t.Errorf("%q, %q: it says\n%s", c.cluster, c.id, said)
		}
	}
}

func TestTakeNamesTheReasonStatusFailed(t *testing.T) {
	p := newSnapshotProject(t)
	p.plane(t, "small-cp-2", "gone")
	said, err := p.command(t, "take", "small", "--node", "small-cp-2")
	if err == nil {
		t.Fatal("a snapshot was taken from a missing node")
	}
	contains(t, said, "small-cp-2", "no route to host")
}

func TestTakeLeavesNoCredentialOfTheClusterBehind(t *testing.T) {
	for name, fault := range map[string]string{"a snapshot that is taken": "", "one that talosctl fails": "etcd gave no snapshot"} {
		t.Run(name, func(t *testing.T) {
			p := newSnapshotProject(t)
			if fault != "" {
				p.saves(t, "echo '"+fault+"' >&2\nexit 1\n")
			}
			said, err := p.command(t, "take", "small")
			if (err != nil) != (fault != "") || !strings.Contains(said, fault) {
				t.Fatalf("it ends with %v:\n%s", err, said)
			}
			for path := range files(t, p.runtime) {
				if filepath.Base(path) != "project.txt" {
					t.Errorf("%s is left in the runtime folder", path)
				}
			}
		})
	}
}
