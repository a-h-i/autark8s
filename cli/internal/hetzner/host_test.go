// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package hetzner

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/a-h-i/autark8s/cli/internal/openssh/opensshtest"
	"github.com/a-h-i/autark8s/cli/internal/topology"
)

func TestStatusRefusesANameThatIsNotOnePathElement(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(topology.HostsDir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", ".", "..", "/"} {
		// Not YAML: reading the file fails before any call to Robot.
		if err := os.WriteFile(topology.HostFile(root, name), []byte("["), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := Status(t.Context(), root, name, true, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "is not a host's name") {
			t.Errorf("%q: got %v", name, err)
		}
	}
}

func TestSystemRecognisesRescueWithALingeringProxy(t *testing.T) {
	opensshtest.Proxy(t, "echo rescue")
	got, err := system(t.Context(), t.TempDir(), "192.0.2.7")
	if err != nil || got != "rescue" {
		t.Errorf("got %q, %v, want rescue", got, err)
	}
}

func TestSystemDoesNotIdentifyAStoppedSSHAsInstalled(t *testing.T) {
	for _, stop := range []error{context.Canceled, context.DeadlineExceeded} {
		t.Run(stop.Error(), func(t *testing.T) {
			root := t.TempDir()
			opensshtest.Proxy(t, "trap 'exit 0' TERM\n: > ready || exit 1\nwhile :; do sleep 0.05; done")
			var ctx context.Context
			var cancel context.CancelFunc
			if stop == context.Canceled {
				ctx, cancel = context.WithCancel(t.Context())
				ready := filepath.Join(root, "ready")
				go func() {
					for ctx.Err() == nil {
						if _, err := os.Stat(ready); err == nil {
							cancel()
							return
						}
						time.Sleep(10 * time.Millisecond)
					}
				}()
			} else {
				ctx, cancel = context.WithTimeout(t.Context(), 10*time.Second)
			}
			defer cancel()
			got, err := system(ctx, root, "192.0.2.7")
			if got != "" || !errors.Is(err, stop) {
				t.Errorf("got %q, %v, want no system and %v", got, err, stop)
			}
		})
	}
}
