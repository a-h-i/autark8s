// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package cmd

import (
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
