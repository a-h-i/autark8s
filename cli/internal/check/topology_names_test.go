// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package check

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/a-h-i/autark8s/cli/internal/release"
	"github.com/a-h-i/autark8s/cli/internal/tool"
)

func TestTopologySchemaListsEveryFailureWithTheNameFirstAndOnce(t *testing.T) {
	const two = "topology/hosts/atlas.yaml: name is Atlas, but the file is atlas.yaml: correct the one that is wrong\ntopology/hosts/atlas.yaml:\n  - at '': additional properties 'regoin' not allowed\n  - at '': missing property 'region'"
	const none = "topology/hosts/atlas.yaml: it has no name, and the file is atlas.yaml: add name: atlas\ntopology/hosts/atlas.yaml:\n  - at '': additional properties 'regoin' not allowed\n  - at '': missing property 'region'"
	const rest = "regoin: fsn1.hetzner\naddress: 192.0.2.1\nlibvirt_uri: qemu:///system\nreserve_mib: 0\ncpus: {exclusive: [], shared: [0]}\nhardware: {memory_mib: 1, uplink: {mac: '02:00:00:00:00:01'}}\n"
	for raw, want := range map[string]string{"name: Atlas\n" + rest: two, rest: none} {
		root := t.TempDir()
		path := filepath.Join(root, "topology/hosts/atlas.yaml")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		results, err := Run(t.Context(), tool.Plain(root), release.GitHub{}, Options{Only: []string{"topology-schema"}})
		if err != nil || len(results) != 1 || results[0].Passed || results[0].Output != want {
			t.Errorf("got %+v, %v\nwant %q", results, err, want)
		}
	}
}
