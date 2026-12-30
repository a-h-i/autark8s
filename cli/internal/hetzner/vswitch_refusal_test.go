// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestSyncAndDeleteRefuseFromTheFilesBeforeRobot(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "topology", "vswitches")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"spare": "name: spare\nclusters: {ci: {addresses: []}}\n",
		"used":  "name: used\nprovider_id: 7\nclusters: {ci: {addresses: []}}\n",
		"twin":  "name: twin\nprovider_id: 7\nclusters: {}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name+".yaml"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		command func(context.Context, string, string, io.Writer, io.Writer, bool) error
		name    string
		want    string
	}{
		{SyncSwitch, "spare", "spare needs a vlan before creation"},
		{DeleteSwitch, "spare", "spare lacks a provider_id binding"},
		{DeleteSwitch, "used", "used still has cluster references"},
		{DeleteSwitch, "twin", "provider_id 7 already belongs to used"},
	} {
		err := c.command(context.Background(), root, c.name, io.Discard, io.Discard, false)
		if err == nil || err.Error() != c.want {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}
