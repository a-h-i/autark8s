// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package engine

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSysfsReadsWhoseNetworkABridgeIs(t *testing.T) {
	root := t.TempDir()
	links := map[string]string{
		"a8s1": "autark8s-dev network uid=1000\n",
		"a8s2": "autark8s-dev network uid=10000\n",
		"a8s3": "\n",
	}
	for name, alias := range links {
		if err := os.Mkdir(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name, "ifalias"), []byte(alias), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sysfs := Sysfs{Root: root, UID: 1000}
	for network, want := range map[int]Bridge{0: BridgeMissing, 1: BridgeMine, 2: BridgeOther, 3: BridgeOther} {
		if got, err := sysfs.Bridge(network); err != nil || got != want {
			t.Errorf("network %d: %v, %v; want %v", network, got, err, want)
		}
	}
}

func TestServeExitsWhenIdle(t *testing.T) {
	listener, err := net.Listen("unix", filepath.Join(socketDir(t), "engine.sock"))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- Serve(context.Background(), listener, http.NotFoundHandler(), Limits{Idle: 50 * time.Millisecond, Read: time.Second})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the server did not exit when idle")
	}
}
